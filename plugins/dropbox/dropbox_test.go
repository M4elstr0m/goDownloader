package dropbox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestResolveForcesDirectDownload(t *testing.T) {
	var gotDL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDL = r.URL.Query().Get("dl")
		if r.URL.Path == "/s/gone/x.txt" {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html>not found</html>"))
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="report.pdf"`)
		w.Header().Set("Content-Range", "bytes 0-0/777")
		w.WriteHeader(http.StatusPartialContent)
		w.Write([]byte("x"))
	}))
	defer srv.Close()
	host, _ := url.Parse(srv.URL)
	h := &Hoster{Hosts: []string{host.Hostname()}}

	u, _ := url.Parse(srv.URL + "/s/abc/report.pdf?dl=0&foo=bar")
	if !h.Matches(u) {
		t.Fatal("must match")
	}
	r, err := h.Resolve(context.Background(), http.DefaultClient, u)
	if err != nil || r.Name != "report.pdf" || r.Size != 777 {
		t.Fatalf("%+v %v", r, err)
	}
	if gotDL != "1" || !strings.Contains(r.URL, "foo=bar") {
		t.Fatalf("dl=%q url=%s", gotDL, r.URL)
	}
	u, _ = url.Parse(srv.URL + "/s/gone/x.txt")
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u); err == nil {
		t.Fatal("web page must be an error")
	}
}

func TestMatches(t *testing.T) {
	h := New()
	for u, want := range map[string]bool{
		"https://www.dropbox.com/s/abc/file.zip?dl=0":          true,
		"https://dropbox.com/scl/fi/abc/file.zip?rlkey=k&dl=0": true,
		"https://www.dropbox.com/home":                         false,
		"https://www.dropbox.com/sh/abc/def":                   false,
		"https://example.com/s/abc/file.zip":                   false,
	} {
		p, _ := url.Parse(u)
		if h.Matches(p) != want {
			t.Errorf("%s", u)
		}
	}
}
