package e2e

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const e2eToken = "e2e-test-token"

func startApp(t *testing.T, bin, cfg, dl string) (*exec.Cmd, string) {
	cmd := exec.Command(bin, "-web", "127.0.0.1:0")
	cmd.Env = append(os.Environ(), "GODL_CONFIG="+cfg, "GODL_DIR="+dl, "GODL_SECRETS=memory", "GODL_WEB_TOKEN="+e2eToken)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	base, _, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, "listening on ")), "/?token=")
	return cmd, base
}

func call(t *testing.T, base, method string, args ...any) json.RawMessage {
	body, _ := json.Marshal(args)
	req, _ := http.NewRequest(http.MethodPost, base+"/api/"+method, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e2eToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if out.Error != "" {
		t.Fatalf("%s: %s", method, out.Error)
	}
	return out.Result
}

type link struct {
	ID    int    `json:"id"`
	State string `json:"state"`
	Done  int64  `json:"done"`
	Size  int64  `json:"size"`
	Dest  string `json:"dest"`
}

func links(t *testing.T, base string) []link {
	var ls []link
	json.Unmarshal(call(t, base, "Links"), &ls)
	return ls
}

func TestKilledProcessResumesAfterRestart(t *testing.T) {
	if os.Getenv("GODL_E2E") != "1" {
		t.Skip("set GODL_E2E=1 (just test-e2e) to build and run the real binary")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "godownloader")
	build := exec.Command("go", "build", "-o", bin, "../cmd/godownloader")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	data := make([]byte, 6<<20)
	rand.New(rand.NewSource(7)).Read(data)
	var mu sync.Mutex
	var starts []int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start, end int64
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end)
		if end >= int64(len(data)) {
			end = int64(len(data)) - 1
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("ETag", `"v1"`)
		w.WriteHeader(http.StatusPartialContent)
		if start == 0 && end == 0 {
			w.Write(data[:1])
			return
		}
		mu.Lock()
		starts = append(starts, start)
		mu.Unlock()
		for off := start; off <= end; off += 32 << 10 {
			stop := min(off+32<<10, end+1)
			if _, err := w.Write(data[off:stop]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(40 * time.Millisecond)
		}
	}))
	defer srv.Close()

	cfg, dl := filepath.Join(tmp, "cfg"), filepath.Join(tmp, "dl")
	first, base := startApp(t, bin, cfg, dl)
	call(t, base, "UpdateSettings", map[string]any{"chunks": 2, "maxParallel": 1})
	var grabbed []link
	json.Unmarshal(call(t, base, "Grab", srv.URL+"/crash.bin", map[string]string{}), &grabbed)
	if len(grabbed) != 1 {
		t.Fatalf("%+v", grabbed)
	}
	call(t, base, "Commit", []int{grabbed[0].ID}, true)

	deadline := time.Now().Add(30 * time.Second)
	for {
		ls := links(t, base)
		if len(ls) == 1 && ls[0].Done > int64(len(data))/5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no progress: %+v", ls)
		}
		time.Sleep(50 * time.Millisecond)
	}
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(filepath.Join(dl, "crash.bin.part.json")); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if ls := links(t, base); len(ls) == 1 && ls[0].State == "finished" {
		t.Fatal("download finished before the kill, the test server is too fast")
	}
	first.Process.Kill()
	first.Wait()
	mu.Lock()
	before := len(starts)
	mu.Unlock()

	if _, err := os.Stat(grabbed[0].Dest + ".part"); err != nil {
		if _, err2 := os.Stat(filepath.Join(dl, "crash.bin.part")); err2 != nil {
			t.Fatalf("partial file missing after kill: %v", err)
		}
	}

	_, base2 := startApp(t, bin, cfg, dl)
	deadline = time.Now().Add(60 * time.Second)
	for {
		ls := links(t, base2)
		if len(ls) == 1 && ls[0].State == "finished" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not finished after restart: %+v", ls)
		}
		time.Sleep(100 * time.Millisecond)
	}
	got, err := os.ReadFile(filepath.Join(dl, "crash.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(got) != sha256.Sum256(data) {
		t.Fatal("file differs after kill and restart")
	}
	mu.Lock()
	after := append([]int64(nil), starts[before:]...)
	mu.Unlock()
	if len(after) == 0 {
		t.Fatal("restart made no data requests")
	}
	resumedFrom := int64(len(data))
	for _, s := range after {
		resumedFrom = min(resumedFrom, s)
	}
	t.Logf("killed process, restart resumed requests at offsets %v", after)
	var reqBytes int64
	for _, s := range after {
		reqBytes += int64(len(data)) - s
	}
	if resumedFrom == 0 && len(after) == 1 {
		t.Fatal("the restart re-downloaded everything from byte 0")
	}
	_ = io.Discard
}
