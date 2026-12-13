package mediafire

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"godownloader/plugin"
)

func setup(t *testing.T, page string) (*Hoster, *httptest.Server) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/1.5/file/get_info.php", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("quick_key") == "dead" {
			w.Write([]byte(`{"response":{"result":"Error","message":"Unknown or Invalid QuickKey","error":110}}`))
			return
		}
		w.Write([]byte(`{"response":{"result":"Success","file_info":{"quickkey":"abc","filename":"data set.zip","size":"4096"}}}`))
	})
	mux.HandleFunc("/file/", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "gone") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(page))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	host, _ := url.Parse(srv.URL)
	return &Hoster{Hosts: []string{host.Hostname()}, APIBase: srv.URL + "/api/1.5", Site: srv.URL}, srv
}

func TestResolveUsesAPI(t *testing.T) {
	h, srv := setup(t, "")
	u, _ := url.Parse(srv.URL + "/file/abc/data_set.zip/file")
	if !h.Matches(u) {
		t.Fatal("must match")
	}
	r, err := h.Resolve(context.Background(), http.DefaultClient, u)
	if err != nil || r.Name != "data set.zip" || r.Size != 4096 {
		t.Fatalf("%+v %v", r, err)
	}
	u, _ = url.Parse(srv.URL + "/file/dead/x")
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("%v", err)
	}
}

func TestLinkExtraction(t *testing.T) {
	scrambled := base64.StdEncoding.EncodeToString([]byte("https://download9.example/scrambled.zip"))
	pages := map[string]string{
		"https://download1.example/kno.zip":       `<script>var kNO = "https://download1.example/kno.zip";</script>`,
		"https://download2.example/button.zip":    `<a class="input popsok" aria-label="Download file" href="https://download2.example/button.zip" id="downloadButton">Download</a>`,
		"https://download9.example/scrambled.zip": `<a id="downloadButton" data-scrambled-url="` + scrambled + `" href="#">x</a>`,
	}
	for want, page := range pages {
		h, srv := setup(t, page)
		u, _ := url.Parse(srv.URL + "/file/abc/x")
		got, err := h.Link(context.Background(), http.DefaultClient, u, &plugin.Resolved{})
		if err != nil || got.URL != want {
			t.Errorf("want %s got %+v %v", want, got, err)
		}
	}
	h, srv := setup(t, `<html>nothing</html>`)
	u, _ := url.Parse(srv.URL + "/file/abc/x")
	if _, err := h.Link(context.Background(), http.DefaultClient, u, &plugin.Resolved{}); err == nil {
		t.Fatal("page without link must fail")
	}
	u, _ = url.Parse(srv.URL + "/file/gone/x")
	if _, err := h.Link(context.Background(), http.DefaultClient, u, &plugin.Resolved{}); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("%v", err)
	}
}
