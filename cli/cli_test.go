package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGetDownloadsAndReportsFailures(t *testing.T) {
	body := strings.Repeat("z", 50_000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/missing") {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "f", time.Time{}, strings.NewReader(body))
	}))
	defer srv.Close()
	dir := t.TempDir()

	if code := get([]string{"-d", dir, srv.URL + "/ok.bin"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "ok.bin")); err != nil || string(b) != body {
		t.Fatalf("download wrong: %v", err)
	}
	if code := get([]string{"-d", dir, srv.URL + "/missing"}); code != 1 {
		t.Fatalf("missing file must exit 1, got %d", code)
	}
	if code := get([]string{"-d", dir, "-sha256", "00", srv.URL + "/bad.bin"}); code != 1 {
		t.Fatalf("checksum mismatch must exit 1, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "bad.bin")); err == nil {
		t.Fatal("file with a bad checksum must not be published")
	}
}

func TestEncryptAndDecryptCommandsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "note.txt")
	os.WriteFile(src, []byte("hello vault"), 0o644)
	pw := filepath.Join(dir, "pw")
	os.WriteFile(pw, []byte("a long password\n"), 0o600)
	if code := Run([]string{"encrypt", "-password-file", pw, src}, "test"); code != 0 {
		t.Fatalf("encrypt exit %d", code)
	}
	var enc string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".age") {
			enc = filepath.Join(dir, e.Name())
		}
	}
	if enc == "" || strings.Contains(filepath.Base(enc), "note") {
		t.Fatalf("the encrypted file must have a random name: %v", entries)
	}
	os.Remove(src)
	if code := Run([]string{"decrypt", "-password-file", pw, enc}, "test"); code != 0 {
		t.Fatalf("decrypt exit %d", code)
	}
	if b, _ := os.ReadFile(src); string(b) != "hello vault" {
		t.Fatalf("the original name must come back: %q", b)
	}
	os.WriteFile(pw, []byte("wrong password!!\n"), 0o600)
	os.Remove(src)
	if code := Run([]string{"decrypt", "-password-file", pw, enc}, "test"); code == 0 {
		t.Fatal("wrong password must fail")
	}
	if !IsCommand("encrypt") || !IsCommand("decrypt") {
		t.Fatal("commands are not recognised")
	}
}
