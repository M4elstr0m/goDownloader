package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServiceAddReportsFailures(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GODL_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello"))
	}))
	defer srv.Close()

	svc, err := NewService("test")
	if err != nil {
		t.Fatal(err)
	}
	failures := svc.Add(t.Context(), srv.URL+"/ok.txt\nftp://example.org/no\n")
	if len(failures) != 1 || !strings.Contains(failures[0], "ftp://example.org/no") {
		t.Fatalf("failures: %v", failures)
	}
	if got := svc.Links(); len(got) != 1 || got[0].Name != "ok.txt" {
		t.Fatalf("links: %+v", got)
	}
	if a := svc.About(); a.Disclaimer == "" || !strings.Contains(a.Unofficial, "unofficial") {
		t.Fatal("about must carry disclaimer and unofficial notice")
	}
}
