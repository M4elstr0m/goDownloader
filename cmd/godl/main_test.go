package main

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
