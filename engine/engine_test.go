package engine_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/directhttp"
	"godownloader/plugins/web"
	"godownloader/reconnect"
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

	e.Flush()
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

func TestRemoveLeavesNoTracesOfAPartialDownload(t *testing.T) {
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
	if n := e.Remove([]int{l.ID}); n != 1 {
		t.Fatalf("removed %d", n)
	}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if p != dir && d.Name() != "queue.json" && d.Name() != "queue.json.tmp" {
			t.Errorf("leftover %s", p)
		}
		return nil
	})
	for _, line := range e.Log() {
		if strings.Contains(line, "big.bin") {
			t.Errorf("log still names the item: %s", line)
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

type rangeLog struct {
	mu     sync.Mutex
	starts []int64
}

func (r *rangeLog) add(s int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.starts = append(r.starts, s)
}

func (r *rangeLog) snapshot() []int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]int64(nil), r.starts...)
}

func slowRangeServer(data []byte, log *rangeLog) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start, end int64
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil {
			http.Error(w, "range required", http.StatusBadRequest)
			return
		}
		if end >= int64(len(data)) {
			end = int64(len(data)) - 1
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("ETag", `"fixed"`)
		w.WriteHeader(http.StatusPartialContent)
		if start == 0 && end == 0 {
			w.Write(data[:1])
			return
		}
		log.add(start)
		for off := start; off <= end; off += 16 << 10 {
			stop := min(off+16<<10, end+1)
			if _, err := w.Write(data[off:stop]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}))
}

func TestStopAndRestartResumesFromWhereItStopped(t *testing.T) {
	for _, chunks := range []int{1, 4} {
		t.Run(fmt.Sprintf("chunks=%d", chunks), func(t *testing.T) {
			data := randomBytes(8 << 20)
			log := &rangeLog{}
			srv := slowRangeServer(data, log)
			defer srv.Close()
			dir := t.TempDir()
			statePath := filepath.Join(dir, "queue.json")
			newEng := func() *engine.Engine {
				return engine.New(engine.Config{
					Settings:  engine.Settings{DownloadDir: dir, Chunks: chunks, MaxParallel: 1},
					Registry:  directRegistry(),
					StatePath: statePath,
				})
			}

			first := newEng()
			ctx1, cancel1 := context.WithCancel(context.Background())
			first.Start(ctx1)
			added, err := first.Add(ctx1, srv.URL+"/video.bin", engine.Options{SHA256: sha(data)})
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(15 * time.Second)
			var doneAtStop int64
			for {
				l := first.Links()[0]
				if l.Done > int64(len(data))/4 {
					doneAtStop = l.Done
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("download never reached 25%%: %+v", l)
				}
				time.Sleep(10 * time.Millisecond)
			}
			first.StopAll()
			for first.Links()[0].State == engine.Downloading {
				if time.Now().After(deadline) {
					t.Fatal("did not stop")
				}
				time.Sleep(10 * time.Millisecond)
			}
			cancel1()
			part := added.Dest + ".part"
			if _, err := os.Stat(part); err != nil {
				t.Fatalf("partial file missing after stop: %v", err)
			}
			if _, err := os.Stat(added.Dest); err == nil {
				t.Fatal("final file must not exist yet")
			}
			requestsBefore := len(log.snapshot())

			first.Flush()
			second := newEng()
			if err := second.Load(); err != nil {
				t.Fatal(err)
			}
			ctx2, cancel2 := context.WithCancel(context.Background())
			defer cancel2()
			second.Start(ctx2)
			waitIdle(t, second)

			l := second.Links()[0]
			if l.State != engine.Finished {
				t.Fatalf("%+v", l)
			}
			got, _ := os.ReadFile(l.Dest)
			if !bytes.Equal(got, data) {
				t.Fatal("resumed file differs from the original")
			}
			resumed := log.snapshot()[requestsBefore:]
			if len(resumed) == 0 {
				t.Fatal("no data requests after restart")
			}
			var served int64
			for _, s := range resumed {
				if s == 0 && chunks == 1 {
					t.Fatalf("restart re-requested the file from byte 0 (stopped at %d bytes)", doneAtStop)
				}
				served = s
			}
			_ = served
			minStart := int64(len(data))
			for _, s := range resumed {
				minStart = min(minStart, s)
			}
			if chunks == 1 && minStart < doneAtStop/2 {
				t.Fatalf("resume started at %d but %d bytes were already on disk", minStart, doneAtStop)
			}
		})
	}
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestDuplicateLinksAreIgnored(t *testing.T) {
	srv := rangeServer(randomBytes(10))
	defer srv.Close()
	e := newEngine(t, t.TempDir())
	a := e.Grab(context.Background(), []string{srv.URL + "/same.bin", srv.URL + "/same.bin", srv.URL + "/other.bin"}, engine.Options{})
	if len(a) != 2 {
		t.Fatalf("a link repeated in the same text is added once, got %d", len(a))
	}
	b := e.Grab(context.Background(), []string{srv.URL + "/same.bin"}, engine.Options{})
	if len(b) != 0 {
		t.Fatalf("a link that is already in the list is not added again: %+v", b)
	}
	e.Remove([]int{a[0].ID})
	if c := e.Grab(context.Background(), []string{srv.URL + "/same.bin"}, engine.Options{}); len(c) != 1 {
		t.Fatal("after removal the link can be added again")
	}
}

func TestManyLinksResolveWithBoundedConcurrency(t *testing.T) {
	var cur, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cur.Add(1)
		defer cur.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Range", "bytes 0-0/10")
		w.WriteHeader(http.StatusPartialContent)
		w.Write([]byte("x"))
	}))
	defer srv.Close()
	e := newEngine(t, t.TempDir())
	var urls []string
	for i := 0; i < 60; i++ {
		urls = append(urls, fmt.Sprintf("%s/f%d.bin", srv.URL, i))
	}
	if got := e.Grab(context.Background(), urls, engine.Options{}); len(got) != 60 {
		t.Fatalf("%d", len(got))
	}
	if peak.Load() > 8 {
		t.Fatalf("up to 8 links are resolved at once, saw %d", peak.Load())
	}
}

func TestPageLinksAreResolvedThroughTheirOwnPlugins(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><title>Gallery</title><video src="/media/one.mp4"></video><audio src="/media/two.mp3"></audio><video src="/media/missing.mp4"></video></html>`))
	})
	mux.HandleFunc("/media/", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "missing") {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader([]byte("12345678")))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	reg := &plugin.Registry{}
	reg.SetFallback(web.Hoster{})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	got := e.Grab(context.Background(), []string{srv.URL + "/page"}, engine.Options{})
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	online := 0
	for _, l := range got {
		if l.Package != "Gallery" {
			t.Errorf("package %q", l.Package)
		}
		if l.Online {
			online++
		}
	}
	if online != 2 || got[2].Online || !strings.Contains(got[2].Error, "404") {
		t.Fatalf("one of the three media links is dead and must show why: %+v", got)
	}
}

func TestCorruptQueueFileDoesNotPreventStartup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "queue.json")
	os.WriteFile(path, []byte(`{"links": [{"id": 1, "url": "http://x/`), 0o600)
	e := newEngine(t, dir)
	if err := e.Load(); err != nil {
		t.Fatalf("a damaged queue must not stop the app: %v", err)
	}
	if len(e.Links()) != 0 {
		t.Fatal("starts empty")
	}
	matches, _ := filepath.Glob(path + ".corrupt-*")
	if len(matches) != 1 {
		t.Fatalf("the damaged file must be kept for recovery: %v", matches)
	}
	if !strings.Contains(strings.Join(e.Log(), "\n"), "unreadable") {
		t.Fatal("the log must say what happened")
	}
}

func TestUnwritableDestinationFailsAtOnceWithAClearError(t *testing.T) {
	srv := rangeServer(randomBytes(1000))
	defer srv.Close()
	dir := t.TempDir()
	blocker := filepath.Join(dir, "notadir")
	os.WriteFile(blocker, []byte("x"), 0o644)
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: dir}, Registry: directRegistry(), RetryDelays: []time.Duration{time.Hour}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	got := e.Grab(ctx, []string{srv.URL + "/f.bin"}, engine.Options{Dir: blocker})
	e.Commit([]int{got[0].ID}, true)
	waitIdle(t, e)
	l := e.Links()[0]
	if l.State != engine.Failed || l.Error == "" {
		t.Fatalf("a destination that is not a folder must fail immediately, not wait for retries: %+v", l)
	}
}

func archiveServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		b, err := os.ReadFile(filepath.Join("..", "extract", "testdata", name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAutoExtractTriesTheConfiguredPasswords(t *testing.T) {
	srv := archiveServer(t)
	dir := t.TempDir()
	e := newEngine(t, dir)
	s := e.Settings()
	s.AutoExtract = true
	s.ExtractPasswords = "nope\n\n  secret  \n"
	e.SetSettings(s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	if _, err := e.Add(ctx, srv.URL+"/enc.7z", engine.Options{}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	deadline := time.Now().Add(10 * time.Second)
	for e.Links()[0].Extracted == "" {
		if time.Now().After(deadline) {
			t.Fatalf("not extracted: %+v", e.Links()[0])
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := e.Links()[0].Extracted; got != "2 files" {
		t.Fatalf("%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "enc", "src", "a.txt")); !strings.HasPrefix(string(b), "hello seven") {
		t.Fatalf("extracted into a folder named after the archive: %q", b)
	}
}

func TestManualExtractReportsMissingPasswordAndNonArchives(t *testing.T) {
	srv := archiveServer(t)
	e := newEngine(t, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	a, _ := e.Add(ctx, srv.URL+"/enc2.7z", engine.Options{})
	waitIdle(t, e)
	plain, _ := e.Add(ctx, srv.URL+"/a.txt", engine.Options{})
	waitIdle(t, e)
	res := e.Extract(ctx, []int{a.ID, plain.ID, 999}, "")
	if !strings.Contains(res[0].Error, "password") {
		t.Fatalf("%+v", res[0])
	}
	if res[1].Error != "not an archive" || res[2].Error != "no such link" {
		t.Fatalf("%+v", res)
	}
	res = e.Extract(ctx, []int{a.ID}, "secret")
	if res[0].Error != "" || res[0].Files != 2 {
		t.Fatalf("%+v", res[0])
	}
	if got := e.Links()[0].Extracted; got != "2 files" {
		t.Fatalf("status must be remembered: %q", got)
	}
}

type fakeReconnector struct {
	mu    sync.Mutex
	calls int
	fail  bool
}

func (f *fakeReconnector) Reconnect(ctx context.Context, cfg reconnect.Config) (reconnect.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail {
		return reconnect.Result{}, errors.New("router said no")
	}
	return reconnect.Result{OldIP: "1.1.1.1", NewIP: "2.2.2.2"}, nil
}

func (f *fakeReconnector) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type blockedOnce struct{ hits *atomic.Int32 }

func (blockedOnce) Name() string            { return "blockedonce" }
func (blockedOnce) Matches(u *url.URL) bool { return u.Host == "blocked.invalid" }
func (blockedOnce) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return &plugin.Resolved{Name: "wait.bin", Size: 5, URL: "http://x.invalid/"}, nil
}
func (b blockedOnce) Link(ctx context.Context, c *http.Client, src *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	if b.hits.Add(1) == 1 {
		return nil, plugin.ErrIPBlocked
	}
	out := *r
	out.URL = realURL.Load().(string)
	return &out, nil
}

var realURL atomic.Value

func TestIPBlockTriggersAReconnectAndTheDownloadThenSucceeds(t *testing.T) {
	data := randomBytes(5)
	srv := rangeServer(data)
	defer srv.Close()
	realURL.Store(srv.URL + "/f")
	var hits atomic.Int32
	reg := &plugin.Registry{}
	reg.Register(blockedOnce{&hits})
	fr := &fakeReconnector{}
	dir := t.TempDir()
	e := engine.New(engine.Config{
		Settings:    engine.Settings{DownloadDir: dir, AutoReconnect: true, ReconnectMode: reconnect.ModeUPnP},
		Registry:    reg,
		Reconnector: fr,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	if _, err := e.Add(ctx, "http://blocked.invalid/file", engine.Options{}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e)
	l := e.Links()[0]
	if l.State != engine.Finished || fr.count() != 1 {
		t.Fatalf("%+v reconnects=%d", l, fr.count())
	}
	if !strings.Contains(strings.Join(e.Log(), "\n"), "reconnected: 1.1.1.1 -> 2.2.2.2") {
		t.Fatal(e.Log())
	}
}

func TestNoReconnectWhenTheModeIsOffAndCooldownIsHonoured(t *testing.T) {
	var hits atomic.Int32
	reg := &plugin.Registry{}
	reg.Register(blockedOnce{&hits})
	fr := &fakeReconnector{}
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir(), AutoReconnect: true}, Registry: reg, Reconnector: fr, RetryDelays: []time.Duration{time.Millisecond}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	e.Add(ctx, "http://blocked.invalid/file", engine.Options{})
	time.Sleep(300 * time.Millisecond)
	if fr.count() != 0 {
		t.Fatal("mode off must never reconnect")
	}
	res, err := e.ReconnectNow(ctx)
	if err != nil || res.NewIP != "2.2.2.2" {
		t.Fatalf("%+v %v", res, err)
	}
	fr.fail = true
	if _, err := e.ReconnectNow(ctx); err == nil {
		t.Fatal("errors are reported")
	}
}

func TestOptionalLinksKeepOnlyWhatResolves(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<html><title>Embed page</title><iframe src="http://%s/media/ok.mp4"></iframe><iframe src="http://%s/ads/banner.html"></iframe></html>`, "embed.invalid", "embed.invalid")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	real := rangeServer(randomBytes(20))
	defer real.Close()
	// the embeds live on another host, so route them through a tiny plugin that maps to the real server
	reg := &plugin.Registry{}
	reg.Register(embedHost{real.URL})
	reg.SetFallback(web.Hoster{})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	got := e.Grab(context.Background(), []string{srv.URL + "/page"}, engine.Options{})
	if len(got) != 1 || !got[0].Online || got[0].Name != "ok.mp4" {
		t.Fatalf("failing embeds (ads) must be dropped silently: %+v", got)
	}
}

type embedHost struct{ real string }

func (embedHost) Name() string            { return "embedhost" }
func (embedHost) Matches(u *url.URL) bool { return u.Host == "embed.invalid" }
func (h embedHost) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	if strings.Contains(u.Path, "ads") {
		return nil, errors.New("not a media file")
	}
	return &plugin.Resolved{Name: "ok.mp4", Size: 20, URL: h.real + "/f"}, nil
}

func TestPagesYieldLinksOfKnownHostersOnly(t *testing.T) {
	data := randomBytes(30)
	real := rangeServer(data)
	defer real.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><title>Release post</title><a href="http://embed.invalid/media/one.zip">one</a> and plain text http://embed.invalid/media/two.zip ... <a href="http://random-blog.invalid/about">about</a><a href="http://ads.invalid/x">ad</a></html>`)
	}))
	defer srv.Close()
	reg := &plugin.Registry{}
	reg.Register(embedHost{real.URL})
	reg.SetFallback(web.Hoster{})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	got := e.Grab(context.Background(), []string{srv.URL + "/post"}, engine.Options{})
	if len(got) != 2 || !strings.HasSuffix(got[0].URL, "one.zip") || !strings.HasSuffix(got[1].URL, "two.zip") {
		t.Fatalf("only links that a specific plugin handles are followed (anchor and plain text): %+v", got)
	}
	for _, l := range got {
		if strings.Contains(l.URL, "random-blog") || strings.Contains(l.URL, "ads.invalid") {
			t.Fatalf("unknown sites must not be followed: %s", l.URL)
		}
	}
}
