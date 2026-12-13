package engine_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

func newEngine(t *testing.T, dir string) *engine.Engine {
	reg := &plugin.Registry{}
	reg.SetFallback(directhttp.Hoster{})
	return engine.New(engine.Config{Settings: engine.Settings{DownloadDir: dir, Chunks: 3, MaxParallel: 2}, Registry: reg, StatePath: filepath.Join(dir, "queue.json")})
}

func directRegistry() *plugin.Registry {
	reg := &plugin.Registry{}
	reg.SetFallback(directhttp.Hoster{})
	return reg
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func waitIdle(t *testing.T, e *engine.Engine) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := e.WaitIdle(ctx); err != nil {
		t.Fatal("not idle:", err)
	}
}

func TestEndToEnd(t *testing.T) {
	data := randomBytes(3<<20 + 7)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="report.bin"`)
		http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()

	dir := t.TempDir()
	e := newEngine(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)

	l1, err := e.Add(ctx, srv.URL+"/a", engine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	l2, err := e.Add(ctx, srv.URL+"/b", engine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l1.Name != "report.bin" || l1.Size != int64(len(data)) {
		t.Fatalf("bad resolve: %+v", l1)
	}
	if l1.Dest == l2.Dest {
		t.Fatal("duplicate names must get distinct destinations")
	}
	waitIdle(t, e)
	for _, l := range e.Links() {
		if l.State != engine.Finished {
			t.Fatalf("link %d: %s %s", l.ID, l.State, l.Error)
		}
		got, err := os.ReadFile(l.Dest)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("link %d content wrong: %v", l.ID, err)
		}
	}
}

func TestPauseResume(t *testing.T) {
	data := randomBytes(3 << 20)
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-0" {
			select {
			case <-gate:
			case <-r.Context().Done():
				return
			}
		}
		http.ServeContent(w, r, "f.bin", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()

	e := newEngine(t, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	l, err := e.Add(ctx, srv.URL+"/f.bin", engine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for e.Links()[0].State != engine.Downloading {
		if time.Now().After(deadline) {
			t.Fatal("never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := e.Pause(l.ID); err != nil {
		t.Fatal(err)
	}
	for e.Links()[0].State != engine.Paused {
		if time.Now().After(deadline) {
			t.Fatalf("not paused: %s", e.Links()[0].State)
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(gate)
	if err := e.Resume(l.ID); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	got := e.Links()[0]
	if got.State != engine.Finished {
		t.Fatalf("state %s %s", got.State, got.Error)
	}
}

func TestFailureIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-0" {
			http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(make([]byte, 100)))
			return
		}
		http.Error(w, "nope", http.StatusForbidden)
	}))
	defer srv.Close()
	e := newEngine(t, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	if _, err := e.Add(ctx, srv.URL+"/f", engine.Options{}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	l := e.Links()[0]
	if l.State != engine.Failed || l.Error == "" {
		t.Fatalf("want failed with error, got %s %q", l.State, l.Error)
	}
}

func TestPersistenceAndUnknownScheme(t *testing.T) {
	dir := t.TempDir()
	e := newEngine(t, dir)
	if _, err := e.Add(context.Background(), "ftp://example.org/x", engine.Options{}); err == nil {
		t.Fatal("ftp must have no plugin yet")
	}
	data := randomBytes(1000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "p.bin", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()
	if _, err := e.Add(context.Background(), srv.URL+"/p.bin", engine.Options{}); err != nil {
		t.Fatal(err)
	}

	e2 := newEngine(t, dir)
	if err := e2.Load(); err != nil {
		t.Fatal(err)
	}
	links := e2.Links()
	if len(links) != 1 || links[0].Name != "p.bin" || links[0].State != engine.Queued {
		t.Fatalf("restored wrong: %+v", links)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e2.Start(ctx)
	waitIdle(t, e2)
	if got, _ := os.ReadFile(links[0].Dest); !bytes.Equal(got, data) {
		t.Fatal("restored download content wrong")
	}
}

func rangeServer(data []byte) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(data))
	}))
}

func TestGrabDoesNotDownloadUntilCommit(t *testing.T) {
	srv := rangeServer(randomBytes(5000))
	defer srv.Close()
	dir := t.TempDir()
	e := newEngine(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)

	got := e.Grab(ctx, []string{srv.URL + "/a.bin", srv.URL + "/missing", "  "}, engine.Options{Comment: "hi"})
	if len(got) != 2 {
		t.Fatalf("blank input must be ignored, got %d links", len(got))
	}
	if !got[0].Online || got[0].State != engine.Grabbed || got[0].Package != "Various Package" || got[0].Comment != "hi" {
		t.Fatalf("grabbed link wrong: %+v", got[0])
	}
	if got[1].Online || got[1].Error == "" {
		t.Fatalf("missing file must be offline with a reason: %+v", got[1])
	}
	time.Sleep(150 * time.Millisecond)
	if _, err := os.Stat(got[0].Dest); err == nil {
		t.Fatal("downloaded before commit")
	}
	if err := e.Commit([]int{got[0].ID, got[1].ID}, true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	byID := map[int]engine.Link{}
	for _, l := range e.Links() {
		byID[l.ID] = l
	}
	if byID[got[0].ID].State != engine.Finished {
		t.Fatalf("online link: %+v", byID[got[0].ID])
	}
	if byID[got[1].ID].State != engine.Grabbed {
		t.Fatal("offline link must stay in the grabber")
	}
}

func TestSinglePackageNameFromFile(t *testing.T) {
	srv := rangeServer(randomBytes(10))
	defer srv.Close()
	e := newEngine(t, t.TempDir())
	got := e.Grab(context.Background(), []string{srv.URL + "/movie.mkv"}, engine.Options{})
	if got[0].Package != "movie" {
		t.Fatalf("package %q", got[0].Package)
	}
}

func TestStopAllAndStartAll(t *testing.T) {
	data := randomBytes(2 << 20)
	srv := rangeServer(data)
	defer srv.Close()
	e := newEngine(t, t.TempDir())
	e.SetSettings(engine.Settings{DownloadDir: e.Settings().DownloadDir, MaxParallel: 2, Chunks: 1, SpeedLimitOn: true, SpeedLimit: 300 << 10})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Spawn(ctx)
	got := e.Grab(ctx, []string{srv.URL + "/a"}, engine.Options{})
	e.Commit([]int{got[0].ID}, false)
	time.Sleep(200 * time.Millisecond)
	if e.Links()[0].State != engine.Queued {
		t.Fatal("must wait for start")
	}
	e.StartAll()
	deadline := time.Now().Add(5 * time.Second)
	for e.Links()[0].State != engine.Downloading {
		if time.Now().After(deadline) {
			t.Fatal("never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.StopAll()
	for e.Links()[0].State != engine.Queued {
		if time.Now().After(deadline) {
			t.Fatalf("stop did not requeue: %s", e.Links()[0].State)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if e.Running() {
		t.Fatal("still running")
	}
	e.SetSettings(engine.Settings{DownloadDir: e.Settings().DownloadDir})
	e.StartAll()
	waitIdle(t, e)
	if e.Links()[0].State != engine.Finished {
		t.Fatal(e.Links()[0])
	}
}

func TestMoveClearAndRemoveFinished(t *testing.T) {
	srv := rangeServer(randomBytes(100))
	defer srv.Close()
	e := newEngine(t, t.TempDir())
	var ids []int
	for _, n := range []string{"a", "b", "c", "d"} {
		ids = append(ids, e.Grab(context.Background(), []string{srv.URL + "/" + n}, engine.Options{})[0].ID)
	}
	names := func() string {
		s := ""
		for _, l := range e.Links() {
			s += l.Name
		}
		return s
	}
	e.Move([]int{ids[3]}, "top")
	if names() != "dabc" {
		t.Fatal(names())
	}
	e.Move([]int{ids[0]}, "bottom")
	if names() != "dbca" {
		t.Fatal(names())
	}
	e.Move([]int{ids[1], ids[2]}, "up")
	if names() != "bcda" {
		t.Fatal(names())
	}
	e.Move([]int{ids[1]}, "down")
	if names() != "cbda" {
		t.Fatal(names())
	}

	s := e.Settings()
	s.RemoveFinished = engine.RemoveImmediately
	e.SetSettings(s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	e.Commit(ids[:1], true)
	waitIdle(t, e)
	for _, l := range e.Links() {
		if l.ID == ids[0] {
			t.Fatal("finished link must be removed immediately")
		}
	}
	s.RemoveFinished = engine.RemoveNever
	e.SetSettings(s)
	e.Commit(ids[1:2], true)
	waitIdle(t, e)
	if n := e.ClearFinished(); n != 1 {
		t.Fatalf("cleared %d", n)
	}
}

func TestSettingsAreNormalized(t *testing.T) {
	e := newEngine(t, t.TempDir())
	got := e.SetSettings(engine.Settings{MaxParallel: 0, Chunks: 999, IfExists: "weird", RemoveFinished: "x"})
	if got.MaxParallel != 3 || got.Chunks != 20 || got.IfExists != engine.IfExistsRename || got.RemoveFinished != engine.RemoveNever {
		t.Fatalf("%+v", got)
	}
}

func TestOverwriteReplacesExisting(t *testing.T) {
	data := randomBytes(3000)
	srv := rangeServer(data)
	defer srv.Close()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x.bin"), []byte("old"), 0o644)
	e := newEngine(t, dir)
	s := e.Settings()
	s.IfExists = engine.IfExistsOverwrite
	e.SetSettings(s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	if _, err := e.Add(ctx, srv.URL+"/x.bin", engine.Options{}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	if got, _ := os.ReadFile(filepath.Join(dir, "x.bin")); !bytes.Equal(got, data) {
		t.Fatal("not overwritten")
	}
}

func TestGrabExpandsDirectoryIndex(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pub/" {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<h1>Index of /pub/</h1><a href="one.bin">one</a><a href="two.bin">two</a>`))
			return
		}
		http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader([]byte("12345")))
	}))
	defer srv.Close()
	e := newEngine(t, t.TempDir())
	got := e.Grab(context.Background(), []string{srv.URL + "/pub/", srv.URL + "/solo.bin"}, engine.Options{})
	if len(got) != 3 {
		t.Fatalf("want 3 links, got %d: %+v", len(got), got)
	}
	if got[0].Package != "pub" || got[1].Package != "pub" || got[2].Package != "Various Package" {
		t.Fatalf("packages: %q %q %q", got[0].Package, got[1].Package, got[2].Package)
	}
	if got[0].Name != "one.bin" || got[0].Size != 5 || !got[0].Online {
		t.Fatalf("%+v", got[0])
	}
}

type linkerPlugin struct {
	real string
	fail bool
}

func (linkerPlugin) Name() string { return "linker" }
func (linkerPlugin) Matches(u *url.URL) bool {
	return u.Host == "files.invalid"
}
func (p linkerPlugin) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return &plugin.Resolved{Name: "late.bin", Size: 3000, URL: "http://never.invalid/page"}, nil
}
func (p linkerPlugin) Link(ctx context.Context, c *http.Client, src *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	if p.fail {
		return nil, errors.New("captcha required")
	}
	out := *r
	out.URL = p.real
	return &out, nil
}

func TestLinkerSuppliesDownloadURLAtStart(t *testing.T) {
	data := randomBytes(3000)
	srv := rangeServer(data)
	defer srv.Close()
	reg := &plugin.Registry{}
	reg.Register(linkerPlugin{real: srv.URL + "/real"})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	if _, err := e.Add(ctx, "http://files.invalid/x", engine.Options{}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	l := e.Links()[0]
	if l.State != engine.Finished {
		t.Fatalf("%+v", l)
	}
	if got, _ := os.ReadFile(l.Dest); !bytes.Equal(got, data) {
		t.Fatal("content")
	}
}

func TestLinkerFailureFailsTheLink(t *testing.T) {
	reg := &plugin.Registry{}
	reg.Register(linkerPlugin{fail: true})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	if _, err := e.Add(ctx, "http://files.invalid/x", engine.Options{}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	l := e.Links()[0]
	if l.State != engine.Failed || !strings.Contains(l.Error, "captcha required") {
		t.Fatalf("%+v", l)
	}
	e.StopAll()
}

func TestTemporaryErrorsAreRetried(t *testing.T) {
	data := randomBytes(5000)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-0" && hits.Add(1) <= 8 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()
	e := engine.New(engine.Config{
		Settings:    engine.Settings{DownloadDir: t.TempDir(), Chunks: 1},
		Registry:    directRegistry(),
		RetryDelays: []time.Duration{20 * time.Millisecond, 20 * time.Millisecond, 20 * time.Millisecond},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	if _, err := e.Add(ctx, srv.URL+"/r.bin", engine.Options{}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	if l := e.Links()[0]; l.State != engine.Finished {
		t.Fatalf("%+v", l)
	}
}

func TestPermanentErrorsAreNotRetried(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-0" {
			http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(make([]byte, 100)))
			return
		}
		hits.Add(1)
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()
	e := engine.New(engine.Config{
		Settings:    engine.Settings{DownloadDir: t.TempDir(), Chunks: 1},
		Registry:    directRegistry(),
		RetryDelays: []time.Duration{10 * time.Millisecond, 10 * time.Millisecond},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	if _, err := e.Add(ctx, srv.URL+"/p.bin", engine.Options{}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	l := e.Links()[0]
	if l.State != engine.Failed || !strings.Contains(l.Error, "403") {
		t.Fatalf("%+v", l)
	}
	if hits.Load() > 5 {
		t.Fatalf("a 403 must not be retried by the engine, saw %d hits", hits.Load())
	}
}

func TestPerHostLimit(t *testing.T) {
	var cur, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-0" {
			w.Header().Set("Content-Range", "bytes 0-0/10")
			w.WriteHeader(http.StatusPartialContent)
			w.Write([]byte("x"))
			return
		}
		n := cur.Add(1)
		defer cur.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
		w.Header().Set("Content-Range", "bytes 0-9/10")
		w.WriteHeader(http.StatusPartialContent)
		w.Write([]byte("0123456789"))
	}))
	defer srv.Close()
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir(), MaxParallel: 4, Chunks: 1, MaxPerHostOn: true, MaxPerHost: 1}, Registry: directRegistry()})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	for _, n := range []string{"a", "b", "c"} {
		if _, err := e.Add(ctx, srv.URL+"/"+n, engine.Options{}); err != nil {
			t.Fatal(err)
		}
	}
	waitIdle(t, e)
	if peak.Load() != 1 {
		t.Fatalf("per host limit 1 but %d downloads ran at once", peak.Load())
	}
	for _, l := range e.Links() {
		if l.State != engine.Finished {
			t.Fatalf("%+v", l)
		}
	}
}

func TestSkipExistingFile(t *testing.T) {
	srv := rangeServer(randomBytes(100))
	defer srv.Close()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "same.bin"), []byte("mine"), 0o644)
	e := newEngine(t, dir)
	s := e.Settings()
	s.IfExists = engine.IfExistsSkip
	e.SetSettings(s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	if _, err := e.Add(ctx, srv.URL+"/same.bin", engine.Options{}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	l := e.Links()[0]
	if l.State != engine.Finished || !strings.Contains(l.Error, "skipped") {
		t.Fatalf("%+v", l)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "same.bin")); string(b) != "mine" {
		t.Fatal("existing file must be left alone")
	}
}

func TestLinkFilters(t *testing.T) {
	srv := rangeServer(randomBytes(10))
	defer srv.Close()
	e := newEngine(t, t.TempDir())
	s := e.Settings()
	s.Filters = []engine.FilterRule{
		{Enabled: true, Field: "name", Pattern: `\.(txt|nfo)$`},
		{Enabled: false, Field: "name", Pattern: `\.mkv$`},
		{Enabled: true, Field: "url", Pattern: `/ads/`},
		{Enabled: true, Field: "name", Pattern: `(unclosed`},
	}
	e.SetSettings(s)
	got := e.Grab(context.Background(), []string{srv.URL + "/a.mkv", srv.URL + "/readme.TXT", srv.URL + "/ads/b.zip", srv.URL + "/c.zip"}, engine.Options{})
	var names []string
	for _, l := range got {
		names = append(names, l.Name)
	}
	if strings.Join(names, ",") != "a.mkv,c.zip" {
		t.Fatalf("kept %v", names)
	}
	if err := engine.ValidateFilters(s.Filters); err == nil {
		t.Fatal("invalid regex must be reported")
	}
	if err := engine.ValidateFilters([]engine.FilterRule{{Enabled: true, Field: "bogus", Pattern: "x"}}); err == nil {
		t.Fatal("unknown field must be reported")
	}
}

func TestRemoveWithFilesDeletesPartialDownload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-0" {
			w.Header().Set("Content-Range", "bytes 0-0/4000000")
			w.WriteHeader(http.StatusPartialContent)
			w.Write([]byte("x"))
			return
		}
		w.Header().Set("Content-Range", "bytes 0-3999999/4000000")
		w.WriteHeader(http.StatusPartialContent)
		for i := 0; i < 100; i++ {
			if _, err := w.Write(make([]byte, 40000)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	e := newEngine(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	l, err := e.Add(ctx, srv.URL+"/big.bin", engine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		links := e.Links()
		if len(links) == 1 && links[0].Done > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("download never progressed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := e.RemoveWithFiles([]int{l.ID}); n != 1 {
		t.Fatalf("removed %d", n)
	}
	entries, _ := os.ReadDir(dir)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), "big.bin") {
			t.Fatalf("leftover file %s", en.Name())
		}
	}
	if len(e.Links()) != 0 {
		t.Fatal("link must be gone")
	}
}

func TestPackagizerRules(t *testing.T) {
	srv := rangeServer(randomBytes(10))
	defer srv.Close()
	dir := t.TempDir()
	e := newEngine(t, dir)
	s := e.Settings()
	s.Packagizer = []engine.PackagizerRule{
		{Enabled: true, Field: "name", Pattern: `\.(mkv|mp4)$`, Package: "Movies", Folder: "video"},
		{Enabled: false, Field: "name", Pattern: `\.zip$`, Package: "Disabled"},
		{Enabled: true, Field: "name", Pattern: `\.zip$`, Folder: "archives/new"},
		{Enabled: true, Field: "name", Pattern: `.*`, Package: "Everything"},
	}
	e.SetSettings(s)
	got := e.Grab(context.Background(), []string{srv.URL + "/a.mkv", srv.URL + "/b.zip", srv.URL + "/c.txt"}, engine.Options{Package: ""})
	want := map[string][2]string{
		"a.mkv": {"Movies", filepath.Join(dir, "video", "a.mkv")},
		"b.zip": {"Various Package", filepath.Join(dir, "archives/new", "b.zip")},
		"c.txt": {"Everything", filepath.Join(dir, "c.txt")},
	}
	for _, l := range got {
		w := want[l.Name]
		if l.Package != w[0] || l.Dest != w[1] {
			t.Errorf("%s: package %q dest %q, want %q %q", l.Name, l.Package, l.Dest, w[0], w[1])
		}
	}
	for _, bad := range [][]engine.PackagizerRule{
		{{Enabled: true, Field: "name", Pattern: "x", Folder: "../escape"}},
		{{Enabled: true, Field: "name", Pattern: "x"}},
		{{Enabled: true, Field: "name", Pattern: "(", Package: "p"}},
	} {
		if engine.ValidatePackagizer(bad) == nil {
			t.Errorf("must reject %+v", bad)
		}
	}
}
