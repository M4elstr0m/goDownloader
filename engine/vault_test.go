package engine_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"godownloader/engine"
)

var threeWords = regexp.MustCompile(`^([A-Z][a-z]+){3}\.age$`)

func vaultServer(files map[string][]byte) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(data))
	}))
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestEncryptingBeforeTheDownloadStartsLeavesOnlyTheEncryptedFile(t *testing.T) {
	plain := randomBytes(300_000)
	srv := vaultServer(map[string][]byte{"movie.mp4": plain})
	defer srv.Close()
	dir := t.TempDir()
	e := newEngine(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	got := e.Grab(ctx, []string{srv.URL + "/movie.mp4"}, engine.Options{Package: "Trip"})
	if err := e.SetEncryption([]int{got[0].ID}, "file", "short"); err == nil {
		t.Fatal("a short password must be refused")
	}
	if err := e.SetEncryption([]int{got[0].ID}, "file", "a long password"); err != nil {
		t.Fatal(err)
	}
	e.Commit([]int{got[0].ID}, true)
	waitFor(t, "encrypted", func() bool {
		l := e.Links()
		return len(l) == 1 && l[0].Encrypted == "encrypted"
	})
	l := e.Links()[0]
	if !threeWords.MatchString(l.Name) || l.Encrypt != "" || strings.Contains(l.Name, "movie") {
		t.Fatalf("an encrypted file gets a random three word name: %+v", l)
	}
	entries, _ := os.ReadDir(filepath.Dir(l.Dest))
	for _, en := range entries {
		if en.Name() != "queue.json" && en.Name() != l.Name {
			t.Fatalf("unexpected file %s", en.Name())
		}
	}
	e.Flush()
	queue, _ := os.ReadFile(filepath.Join(dir, "queue.json"))
	if len(queue) == 0 {
		t.Fatal("the queue was not written")
	}
	if bytes.Contains(queue, []byte("a long password")) {
		t.Fatal("the password must never be written to disk")
	}
	paths, err := e.Decrypt([]int{l.ID}, "a long password")
	if err != nil || len(paths) != 1 {
		t.Fatalf("%v %v", paths, err)
	}
	if filepath.Base(paths[0]) != "movie.mp4" {
		t.Fatalf("the real name comes back: %v", paths)
	}
	if b, _ := os.ReadFile(paths[0]); !bytes.Equal(b, plain) {
		t.Fatal("decrypted file differs")
	}
	if _, err := e.Decrypt([]int{l.ID}, "not the password"); err == nil {
		t.Fatal("wrong password must fail")
	}
}

func TestBundleWaitsForEveryFileThenMakesOneEncryptedArchive(t *testing.T) {
	srv := vaultServer(map[string][]byte{"a.mp4": randomBytes(1000), "b.mp4": randomBytes(2000), "c.mp4": randomBytes(3000)})
	defer srv.Close()
	dir := t.TempDir()
	e := newEngine(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	got := e.Grab(ctx, []string{srv.URL + "/a.mp4", srv.URL + "/b.mp4", srv.URL + "/c.mp4"}, engine.Options{Package: "Holiday Videos"})
	var ids []int
	for _, l := range got {
		ids = append(ids, l.ID)
	}
	if err := e.SetEncryption(ids, "bundle", "a long password"); err != nil {
		t.Fatal(err)
	}
	e.Commit(ids, true)
	waitFor(t, "bundled", func() bool {
		l := e.Links()
		return len(l) == 1 && l[0].Encrypted == "encrypted"
	})
	l := e.Links()[0]
	if !threeWords.MatchString(l.Name) {
		t.Fatalf("%q", l.Name)
	}
	var files []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() != "queue.json" {
			files = append(files, d.Name())
		}
		return nil
	})
	if len(files) != 1 {
		t.Fatalf("only the archive may remain: %v", files)
	}
	paths, err := e.Decrypt([]int{l.ID}, "a long password")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(paths[0]) != "Holiday Videos" {
		t.Fatalf("the package folder comes back: %v", paths)
	}
	for _, n := range []string{"a.mp4", "b.mp4", "c.mp4"} {
		if _, err := os.Stat(filepath.Join(paths[0], n)); err != nil {
			t.Fatalf("%s missing after decrypting: %v", n, err)
		}
	}
}

func TestEncryptionCanBeSwitchedOffAndRefusesUnknownModes(t *testing.T) {
	srv := vaultServer(map[string][]byte{"a.bin": randomBytes(100)})
	defer srv.Close()
	e := newEngine(t, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	got := e.Grab(ctx, []string{srv.URL + "/a.bin"}, engine.Options{})
	if e.SetEncryption([]int{got[0].ID}, "bogus", "a long password") == nil {
		t.Fatal("unknown mode")
	}
	e.SetEncryption([]int{got[0].ID}, "file", "a long password")
	e.SetEncryption([]int{got[0].ID}, "", "")
	e.Commit([]int{got[0].ID}, true)
	waitFor(t, "finished", func() bool { l := e.Links(); return len(l) == 1 && l[0].State == engine.Finished })
	time.Sleep(100 * time.Millisecond)
	if l := e.Links()[0]; l.Encrypted != "" || strings.HasSuffix(l.Name, ".age") {
		t.Fatalf("%+v", l)
	}
}
