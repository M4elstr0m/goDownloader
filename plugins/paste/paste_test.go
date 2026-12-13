package paste

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatches(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://pastebin.com/AbCd1234":     true,
		"https://pastebin.com/raw/AbCd1234": true,
		"https://pastebin.com/u/someone":    false,
		"https://rentry.co/my-list":         true,
		"https://example.com/AbCd1234":      false,
	} {
		if h.Matches(u(raw)) != want {
			t.Errorf("%s", raw)
		}
	}
}

func TestLinksInAPasteAreReturnedWithoutTheSitesOwnLinks(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path
		if strings.Contains(r.URL.Path, "Missing1") {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(r.URL.Path, "Empty123") {
			w.Write([]byte("nothing here"))
			return
		}
		w.Write([]byte("files:\nhttps://files.example/a.zip\nhttp://" + r.Host + "/self\nhttps://files.example/a.zip\nftp://ftp.example/b.iso"))
	}))
	defer srv.Close()
	host := u(srv.URL).Host
	h := &Hoster{Base: srv.URL, Sites: []site{{host: strings.Split(host, ":")[0], path: regexp.MustCompile(`^/([A-Za-z0-9]{8})$`), raw: "/raw/%s"}}}
	exp, err := h.Expand(context.Background(), http.DefaultClient, u(srv.URL+"/AbCd1234"))
	if err != nil || asked != "/raw/AbCd1234" {
		t.Fatalf("%v %q", err, asked)
	}
	if strings.Join(exp.Links, ",") != "https://files.example/a.zip,ftp://ftp.example/b.iso" {
		t.Fatalf("%v", exp.Links)
	}
	if _, err := h.Expand(context.Background(), http.DefaultClient, u(srv.URL+"/Missing1")); err == nil {
		t.Fatal("missing")
	}
	if _, err := h.Expand(context.Background(), http.DefaultClient, u(srv.URL+"/Empty123")); err == nil {
		t.Fatal("empty paste")
	}
}
