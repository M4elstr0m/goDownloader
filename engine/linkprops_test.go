package engine_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"godownloader/engine"
)

func TestPriorityDecidesStartOrderAndDisabledLinksAreSkipped(t *testing.T) {
	var mu sync.Mutex
	var order []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		order = append(order, r.URL.Path)
		mu.Unlock()
		w.Write([]byte("data"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	e := newEngine(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Spawn(ctx)
	e.SetSettings(engine.Settings{DownloadDir: dir, Chunks: 1, MaxParallel: 1})
	links := e.Grab(context.Background(), []string{srv.URL + "/a.bin", srv.URL + "/b.bin", srv.URL + "/c.bin", srv.URL + "/d.bin"}, engine.Options{})
	var ids []int
	for _, l := range links {
		ids = append(ids, l.ID)
	}
	if err := e.Commit(ids, false); err != nil {
		t.Fatal(err)
	}
	e.SetPriority([]int{ids[2]}, 3)
	e.SetPriority([]int{ids[1]}, 99)
	e.SetEnabled([]int{ids[3]}, false)
	mu.Lock()
	order = nil
	mu.Unlock()
	e.StartAll()
	waitIdleOrSettle(t, e, 3)
	mu.Lock()
	defer mu.Unlock()
	var firsts []string
	seen := map[string]bool{}
	for _, p := range order {
		if !seen[p] {
			seen[p] = true
			firsts = append(firsts, p)
		}
	}
	if len(firsts) != 3 || firsts[2] != "/a.bin" || seen["/d.bin"] {
		t.Fatalf("order %v", order)
	}
	for _, l := range e.Links() {
		if l.Name == "d.bin" && l.State == engine.Finished {
			t.Fatal("disabled link was downloaded")
		}
		if l.ID == ids[1] && l.Priority != 3 {
			t.Fatalf("priority not clamped: %d", l.Priority)
		}
	}
}

func TestRenameMovesTheFileAndRefusesClashes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("data")) }))
	defer srv.Close()
	dir := t.TempDir()
	e := newEngine(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Spawn(ctx)
	links := e.Grab(context.Background(), []string{srv.URL + "/one.bin", srv.URL + "/two.bin"}, engine.Options{})
	var ids []int
	for _, l := range links {
		ids = append(ids, l.ID)
	}
	e.Commit(ids, true)
	waitIdle(t, e)
	if err := e.Rename(ids[0], "two.bin"); err == nil {
		t.Fatal("renamed over an existing file")
	}
	if err := e.Rename(ids[0], ""); err == nil {
		t.Fatal("empty name accepted")
	}
	if err := e.Rename(ids[0], "../../evil.bin"); err != nil {
		t.Fatal(err)
	}
	for _, l := range e.Links() {
		if l.ID == ids[0] && (l.Name == "../../evil.bin" || l.Dest == "" || l.Dest[:len(dir)] != dir) {
			t.Fatalf("name escaped the folder: %+v", l)
		}
	}
}

func waitIdleOrSettle(t *testing.T, e *engine.Engine, finished int) {
	t.Helper()
	deadlineCtx, cancel := context.WithTimeout(context.Background(), 10e9)
	defer cancel()
	for deadlineCtx.Err() == nil {
		n := 0
		for _, l := range e.Links() {
			if l.State == engine.Finished {
				n++
			}
		}
		if n >= finished {
			return
		}
		<-timeAfter(20)
	}
	t.Fatal("downloads did not finish")
}

func timeAfter(ms int) <-chan time.Time { return time.After(time.Duration(ms) * time.Millisecond) }

func TestMoveToPackageAndFolderOnWaitingLinks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("data")) }))
	defer srv.Close()
	dir := t.TempDir()
	e := newEngine(t, dir)
	links := e.Grab(context.Background(), []string{srv.URL + "/a.bin", srv.URL + "/b.bin"}, engine.Options{Package: "Old"})
	ids := []int{links[0].ID, links[1].ID}
	if err := e.SetPackage(ids, "  "); err == nil {
		t.Fatal("empty package accepted")
	}
	if err := e.SetPackage(ids, "New"); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := e.SetFolder(ids, other); err != nil {
		t.Fatal(err)
	}
	for _, l := range e.Links() {
		if l.Package != "New" || filepath.Dir(l.Dest) != other {
			t.Fatalf("%+v", l)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Spawn(ctx)
	e.Commit(ids, true)
	waitIdle(t, e)
	if _, err := os.Stat(filepath.Join(other, "a.bin")); err != nil {
		t.Fatal("download did not land in the new folder:", err)
	}
	if err := e.SetFolder(ids[:1], dir); err == nil {
		t.Fatal("finished link changed folder")
	}
}

func TestRecheckUpdatesOnlineStatus(t *testing.T) {
	var gone atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gone.Load() {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("some data"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	e := newEngine(t, dir)
	links := e.Grab(context.Background(), []string{srv.URL + "/a.bin"}, engine.Options{})
	if len(links) != 1 || !links[0].Online {
		t.Fatalf("%+v", links)
	}
	id := links[0].ID
	gone.Store(true)
	if n := e.Recheck(context.Background(), []int{id}); n != 0 {
		t.Fatalf("online %d", n)
	}
	if l := e.Links()[0]; l.Online || l.Error == "" {
		t.Fatalf("%+v", l)
	}
	gone.Store(false)
	if n := e.Recheck(context.Background(), []int{id}); n != 1 {
		t.Fatalf("online %d", n)
	}
	if l := e.Links()[0]; !l.Online || l.Error != "" {
		t.Fatalf("%+v", l)
	}
}

func TestLinkThatWasOfflineKeepsItsFolderWhenItComesOnline(t *testing.T) {
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(randomBytes(500)))
	}))
	defer srv.Close()
	dir, other := t.TempDir(), t.TempDir()
	e := newEngine(t, dir)
	ctx := context.Background()
	got := e.Grab(ctx, []string{srv.URL + "/late.bin"}, engine.Options{Dir: other})
	if got[0].Online || !strings.HasPrefix(got[0].Dest, other) {
		t.Fatalf("an offline link must already know its folder: %+v", got[0])
	}
	up.Store(true)
	if e.Recheck(ctx, []int{got[0].ID}) != 1 {
		t.Fatal("the link must come online")
	}
	l := e.Links()[0]
	if !l.Online || filepath.Dir(l.Dest) != filepath.Dir(got[0].Dest) || !strings.HasPrefix(l.Dest, other) || !filepath.IsAbs(l.Dest) {
		t.Fatalf("the folder chosen when adding must survive: %+v", l)
	}
}
