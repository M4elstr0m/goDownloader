package pixeldrain

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func fake(t *testing.T) (*Hoster, *httptest.Server) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/file/abc123/info", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":true,"id":"abc123","name":"My File.mkv","size":1048576}`))
	})
	mux.HandleFunc("/api/file/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/api/list/L1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":true,"title":"Holiday","files":[{"id":"f1","name":"a.jpg","size":10},{"id":"f2","name":"b.jpg","size":20}]}`))
	})
	mux.HandleFunc("/api/list/E1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":true,"title":"x","files":[]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	host, _ := url.Parse(srv.URL)
	return &Hoster{Hosts: []string{host.Hostname()}, APIBase: srv.URL + "/api", Site: srv.URL}, srv
}

func TestMatches(t *testing.T) {
	h := New()
	for u, want := range map[string]bool{
		"https://pixeldrain.com/u/abc123":        true,
		"https://pixeldrain.com/api/file/abc123": true,
		"https://www.pixeldrain.com/l/L1#item=1": true,
		"https://pixeldrain.com/about":           false,
		"https://example.com/u/abc123":           false,
		"ftp://pixeldrain.com/u/abc123":          false,
	} {
		p, _ := url.Parse(u)
		if got := h.Matches(p); got != want {
			t.Errorf("%s: %v", u, got)
		}
	}
}

func TestResolveFile(t *testing.T) {
	h, srv := fake(t)
	u, _ := url.Parse(srv.URL + "/u/abc123")
	r, err := h.Resolve(context.Background(), http.DefaultClient, u)
	if err != nil || r.Name != "My File.mkv" || r.Size != 1048576 || !strings.HasSuffix(r.URL, "/api/file/abc123?download") {
		t.Fatalf("%+v %v", r, err)
	}
	u, _ = url.Parse(srv.URL + "/u/missing1")
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("%v", err)
	}
}

func TestExpandList(t *testing.T) {
	h, srv := fake(t)
	u, _ := url.Parse(srv.URL + "/l/L1")
	exp, err := h.Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp.Package != "Holiday" || len(exp.Items) != 2 {
		t.Fatalf("%+v %v", exp, err)
	}
	u, _ = url.Parse(srv.URL + "/l/L1#item=1")
	exp, _ = h.Expand(context.Background(), http.DefaultClient, u)
	if len(exp.Items) != 1 || exp.Items[0].Name != "b.jpg" {
		t.Fatalf("item filter: %+v", exp)
	}
	u, _ = url.Parse(srv.URL + "/l/E1")
	if _, err := h.Expand(context.Background(), http.DefaultClient, u); err == nil {
		t.Fatal("empty list must be reported")
	}
	u, _ = url.Parse(srv.URL + "/u/abc123")
	if exp, err := h.Expand(context.Background(), http.DefaultClient, u); exp != nil || err != nil {
		t.Fatal("file links are not expandable")
	}
}

func TestMirrorDomainsUseTheirOwnAPI(t *testing.T) {
	h := New()
	for _, host := range []string{"pixeldrain.net", "www.pixeldra.in", "pixeldrain.dev"} {
		u, _ := url.Parse("https://" + host + "/u/abc123")
		if !h.Matches(u) {
			t.Fatalf("%s must match", host)
		}
		api, site := h.bases(u)
		bare := strings.TrimPrefix(host, "www.")
		if api != "https://"+bare+"/api" || site != "https://"+bare {
			t.Errorf("%s: %s %s", host, api, site)
		}
	}
}
