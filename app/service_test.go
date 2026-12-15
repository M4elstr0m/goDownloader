package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"godownloader/accounts"
	"godownloader/engine"
)

type api struct {
	t   *testing.T
	url string
}

func (a api) call(method string, args ...any) (json.RawMessage, int) {
	a.t.Helper()
	body, _ := json.Marshal(args)
	resp, err := http.Post(a.url+"/api/"+method, "application/json", bytes.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if out.Error != "" {
		return json.RawMessage(strings.TrimSpace(`"` + out.Error + `"`)), resp.StatusCode
	}
	return out.Result, resp.StatusCode
}

func newAPI(t *testing.T) (api, *Service) {
	t.Helper()
	svc, err := NewService("test", Paths{Config: t.TempDir(), Downloads: t.TempDir(), Secrets: &accounts.MemoryStore{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	svc.Run(ctx, nil)
	h, err := svc.Handler()
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return api{t, ts.URL}, svc
}

func fileServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "f", time.Time{}, strings.NewReader(strings.Repeat("x", 4000)))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestWebAPIFlow(t *testing.T) {
	a, _ := newAPI(t)
	fs := fileServer(t)

	raw, code := a.call("Grab", "look: "+fs.URL+"/one.bin and "+fs.URL+"/two.bin", GrabOptions{Package: "Pkg"})
	if code != 200 {
		t.Fatalf("grab: %d %s", code, raw)
	}
	var links []engine.Link
	json.Unmarshal(raw, &links)
	if len(links) != 2 || links[0].Package != "Pkg" || links[0].State != engine.Grabbed {
		t.Fatalf("links: %+v", links)
	}
	if _, code := a.call("Commit", []int{links[0].ID, links[1].ID}, true); code != 200 {
		t.Fatal("commit failed")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		raw, _ := a.call("Links")
		var cur []engine.Link
		json.Unmarshal(raw, &cur)
		done := 0
		for _, l := range cur {
			if l.State == engine.Finished {
				done++
			}
		}
		if done == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not finished: %s", raw)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if raw, _ := a.call("ClearFinished"); string(raw) != "2" {
		t.Fatalf("cleared %s", raw)
	}
}

func TestWebAPISettingsPersist(t *testing.T) {
	dir := t.TempDir()
	svc, _ := NewService("t", Paths{Config: dir, Downloads: t.TempDir()})
	got := svc.SetSettings(engine.Settings{DownloadDir: "/x", MaxParallel: 5, Chunks: 2, SpeedLimitOn: true, SpeedLimit: 1000})
	if got.MaxParallel != 5 {
		t.Fatal(got)
	}
	again, _ := NewService("t", Paths{Config: dir, Downloads: t.TempDir()})
	if s := again.Settings(); s.DownloadDir != "/x" || s.MaxParallel != 5 || !s.SpeedLimitOn || s.SpeedLimit != 1000 {
		t.Fatalf("not persisted: %+v", s)
	}
}

func TestWebAPIErrors(t *testing.T) {
	a, _ := newAPI(t)
	if _, code := a.call("Nope"); code != 404 {
		t.Fatal("unknown method must 404")
	}
	if _, code := a.call("Run"); code != 404 {
		t.Fatal("internal method must be hidden")
	}
	if _, code := a.call("Pause", 12345); code != 500 {
		t.Fatal("service error must be reported")
	}
	if _, code := a.call("Pause", "nan"); code != 400 {
		t.Fatal("bad argument must 400")
	}
	if _, code := a.call("Pause"); code != 400 {
		t.Fatal("missing argument must 400")
	}
}

func TestWebEvents(t *testing.T) {
	a, _ := newAPI(t)
	fs := fileServer(t)
	resp, err := http.Get(a.url + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Scan()
	a.call("Grab", fs.URL+"/e.bin", GrabOptions{})
	got := make(chan string, 1)
	go func() {
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "data: ") {
				got <- sc.Text()
				return
			}
		}
	}()
	select {
	case line := <-got:
		if !strings.Contains(line, `"Kind":"added"`) || !strings.Contains(line, "e.bin") {
			t.Fatal(line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
}

func TestIndexServed(t *testing.T) {
	a, _ := newAPI(t)
	resp, err := http.Get(a.url + "/")
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(err)
	}
	if resp2, _ := http.Get(a.url + "/wails/runtime.js"); resp2.StatusCode != 404 {
		t.Fatal("web mode must not pretend to have the Wails runtime")
	}
}

func TestUpdateSettingsMergesPatchAndBumpsRev(t *testing.T) {
	svc, _ := NewService("t", Paths{Config: t.TempDir(), Downloads: t.TempDir()})
	a, err := svc.UpdateSettings(map[string]any{"speedLimitOn": true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.UpdateSettings(map[string]any{"speedLimit": 2048})
	if err != nil {
		t.Fatal(err)
	}
	if !b.SpeedLimitOn || b.SpeedLimit != 2048 {
		t.Fatalf("second patch lost the first: %+v", b)
	}
	if b.Rev <= a.Rev {
		t.Fatalf("rev must increase: %d then %d", a.Rev, b.Rev)
	}
	if _, err := svc.UpdateSettings(map[string]any{"maxParallel": "many"}); err == nil {
		t.Fatal("bad type must be rejected")
	}
}

func TestAccountsAPIAndBasicAuthDownload(t *testing.T) {
	a, _ := newAPI(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "carol" || p != "hunter2" {
			w.Header().Set("WWW-Authenticate", `Basic realm="private"`)
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		http.ServeContent(w, r, "f", time.Time{}, strings.NewReader(strings.Repeat("s", 3000)))
	}))
	defer srv.Close()

	raw, _ := a.call("Grab", srv.URL+"/private.bin", GrabOptions{})
	var links []engine.Link
	json.Unmarshal(raw, &links)
	if len(links) != 1 || links[0].Online {
		t.Fatalf("without an account the link is offline: %+v", links)
	}
	a.call("Remove", []int{links[0].ID})

	host := strings.Split(strings.TrimPrefix(srv.URL, "http://"), ":")[0]
	raw, code := a.call("AddAccount", host, "carol", "hunter2")
	if code != 200 || strings.Contains(string(raw), "hunter2") {
		t.Fatalf("add: %d %s", code, raw)
	}
	raw, _ = a.call("Accounts")
	if strings.Contains(string(raw), "hunter2") || !strings.Contains(string(raw), "carol") {
		t.Fatalf("listing must not contain secrets: %s", raw)
	}
	var accs []accounts.Account
	json.Unmarshal(raw, &accs)

	raw, _ = a.call("Grab", srv.URL+"/private.bin", GrabOptions{})
	json.Unmarshal(raw, &links)
	if len(links) != 1 || !links[0].Online || links[0].Size != 3000 {
		t.Fatalf("with an account the link resolves: %+v", links)
	}
	a.call("Commit", []int{links[0].ID}, true)
	deadline := time.Now().Add(10 * time.Second)
	for {
		raw, _ := a.call("Links")
		var cur []engine.Link
		json.Unmarshal(raw, &cur)
		if len(cur) == 1 && cur[0].State == engine.Finished {
			break
		}
		if len(cur) == 1 && cur[0].State == engine.Failed {
			t.Fatalf("download failed: %s", cur[0].Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("not finished: %s", raw)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if _, code := a.call("RemoveAccount", accs[0].ID); code != 200 {
		t.Fatal("remove account")
	}
	if raw, _ := a.call("Accounts"); strings.Contains(string(raw), "carol") {
		t.Fatalf("account not removed: %s", raw)
	}
}

func TestAutostartPolicies(t *testing.T) {
	srv := fileServer(t)
	for _, tc := range []struct {
		policy string
		want   bool
	}{{engine.AutostartLastSession, true}, {engine.AutostartNever, false}, {engine.AutostartAlways, true}} {
		cfg, dl := t.TempDir(), t.TempDir()
		paths := Paths{Config: cfg, Downloads: dl, Secrets: &accounts.MemoryStore{}}
		first, err := NewService("t", paths)
		if err != nil {
			t.Fatal(err)
		}
		first.UpdateSettings(map[string]any{"autostart": tc.policy})
		links := first.Grab(context.Background(), srv.URL+"/a.bin", GrabOptions{})
		first.Commit([]int{links[0].ID}, tc.policy == engine.AutostartLastSession)
		first.eng.StopAll()
		if tc.policy == engine.AutostartLastSession {
			first.Start()
			first.Stop()
			first.Start()
		}

		first.Flush()
		second, err := NewService("t", paths)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		second.Run(ctx, nil)
		if got := second.Running(); got != tc.want {
			t.Errorf("%s: running=%v want %v", tc.policy, got, tc.want)
		}
		second.Stop()
		cancel()
		for i := 0; i < 100; i++ {
			busy := false
			for _, l := range second.Links() {
				if l.State == engine.Downloading {
					busy = true
				}
			}
			if !busy {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func TestWebAPIRejectsForeignHostsOriginsAndContentTypes(t *testing.T) {
	a, _ := newAPI(t)
	do := func(mut func(*http.Request)) int {
		req, _ := http.NewRequest("POST", a.url+"/api/Links", strings.NewReader("[]"))
		req.Header.Set("Content-Type", "application/json")
		mut(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := do(func(*http.Request) {}); got != 200 {
		t.Fatalf("plain request: %d", got)
	}
	if got := do(func(r *http.Request) { r.Host = "evil.example" }); got != 403 {
		t.Fatalf("DNS rebinding host must be refused, got %d", got)
	}
	if got := do(func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }); got != 403 {
		t.Fatalf("foreign origin must be refused, got %d", got)
	}
	if got := do(func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }); got != 415 {
		t.Fatalf("simple cross-site request shape must be refused, got %d", got)
	}
	if got := do(func(r *http.Request) { r.Header.Set("Origin", "http://"+r.Host) }); got != 200 {
		t.Fatalf("same origin must work, got %d", got)
	}
}

func TestListenAddressMustBeLoopback(t *testing.T) {
	for addr, ok := range map[string]bool{"127.0.0.1:8080": true, "localhost:8080": true, "[::1]:8080": true, "0.0.0.0:8080": false, ":8080": false, "192.168.1.5:8080": false, "example.org:80": false} {
		if err := CheckListenAddr(addr); (err == nil) != ok {
			t.Errorf("%s: %v", addr, err)
		}
	}
	t.Setenv("GODL_ALLOW_REMOTE", "1")
	if err := CheckListenAddr("0.0.0.0:8080"); err != nil {
		t.Fatal("explicit opt-in must be honored")
	}
}

type notes struct {
	mu   sync.Mutex
	list []string
}

func (n *notes) add(title, body string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, title+": "+body)
}

func (n *notes) get() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.list...)
}

func waitNotes(t *testing.T, n *notes, count int) []string {
	for i := 0; i < 300; i++ {
		if got := n.get(); len(got) >= count {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected %d notifications, got %v", count, n.get())
	return nil
}

func TestNotificationsAreSummarizedWhenTheQueueGoesIdle(t *testing.T) {
	a, svc := newAPI(t)
	n := &notes{}
	svc.SetNotifier(n.add)
	fs := fileServer(t)

	raw, _ := a.call("Grab", fs.URL+"/one.bin", GrabOptions{})
	var links []engine.Link
	json.Unmarshal(raw, &links)
	a.call("Commit", []int{links[0].ID}, true)
	if got := waitNotes(t, n, 1); got[0] != "Download finished: one.bin" {
		t.Fatalf("%v", got)
	}

	raw, _ = a.call("Grab", fs.URL+"/a.bin\n"+fs.URL+"/b.bin\n"+fs.URL+"/c.bin", GrabOptions{})
	json.Unmarshal(raw, &links)
	ids := []int{}
	for _, l := range links {
		ids = append(ids, l.ID)
	}
	a.call("Commit", ids, true)
	got := waitNotes(t, n, 2)
	time.Sleep(200 * time.Millisecond)
	got = n.get()
	if len(got) != 2 || got[1] != "Downloads finished: 3 downloads finished" {
		t.Fatalf("a batch must produce one summary: %v", got)
	}

	a.call("UpdateSettings", map[string]any{"notifyOff": true})
	raw, _ = a.call("Grab", fs.URL+"/quiet.bin", GrabOptions{})
	json.Unmarshal(raw, &links)
	a.call("Commit", []int{links[0].ID}, true)
	deadline := time.Now().Add(5 * time.Second)
	for {
		raw, _ := a.call("Links")
		var cur []engine.Link
		json.Unmarshal(raw, &cur)
		done := 0
		for _, l := range cur {
			if l.State == engine.Finished {
				done++
			}
		}
		if done == 5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not finished")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if len(n.get()) != 2 {
		t.Fatalf("notifications are switched off: %v", n.get())
	}
}
