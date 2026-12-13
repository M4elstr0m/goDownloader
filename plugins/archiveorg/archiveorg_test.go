package archiveorg

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestExpandItem(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/metadata/demo":
			w.Write([]byte(`{"metadata":{"title":"Demo Item"},"files":[
 {"name":"demo.mp4","source":"original","size":"1000"},
 {"name":"sub dir/notes.txt","source":"original","size":"5"},
 {"name":"demo_meta.xml","source":"original","size":"1"},
 {"name":"demo.ogv","source":"derivative","size":"9"},
 {"name":"__ia_thumb.jpg","source":"original","size":"1"}]}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	host, _ := url.Parse(srv.URL)
	h := &Hoster{Hosts: []string{host.Hostname()}, Base: srv.URL}
	u, _ := url.Parse(srv.URL + "/details/demo")
	if !h.Matches(u) {
		t.Fatal("must match details page")
	}
	exp, err := h.Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp.Package != "Demo Item" || len(exp.Items) != 2 {
		t.Fatalf("%+v %v", exp, err)
	}
	if exp.Items[1].Name != "notes.txt" || exp.Items[1].URL != srv.URL+"/download/demo/sub%20dir/notes.txt" || exp.Items[0].Size != 1000 {
		t.Fatalf("%+v %+v", exp.Items[0], exp.Items[1])
	}
	u, _ = url.Parse(srv.URL + "/details/none")
	if _, err := h.Expand(context.Background(), http.DefaultClient, u); err == nil {
		t.Fatal("unknown item must fail")
	}
	u, _ = url.Parse("https://archive.org/download/demo/demo.mp4")
	if New().Matches(u) {
		t.Fatal("direct download links belong to directhttp")
	}
}
