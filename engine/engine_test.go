package engine_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

func newEngine(t *testing.T, dir string) *engine.Engine {
	reg := &plugin.Registry{}
	reg.SetFallback(directhttp.Hoster{})
	return engine.New(engine.Config{Dir: dir, Registry: reg, Chunks: 3, MaxParallel: 2, StatePath: filepath.Join(dir, "queue.json")})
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
