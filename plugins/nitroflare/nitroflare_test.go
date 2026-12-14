package nitroflare

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"godownloader/plugin"
)

type creds struct{ key string }

func (c creds) Credentials(host string) (string, string, bool) {
	if host == "nitroflare.com" && c.key != "" {
		return "me", c.key, true
	}
	return "", "", false
}

func fake(t *testing.T) *Hoster {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v2/getFileInfo":
			switch q.Get("files") {
			case "abc123":
				w.Write([]byte(`{"type":"success","result":{"files":{"abc123":{"status":"online","name":"Film.2024.mkv","size":"987654321","md5":"d41d8cd98f00b204e9800998ecf8427e"}}}}`))
			case "off456":
				w.Write([]byte(`{"type":"success","result":{"files":{"off456":{"status":"offline","name":"Gone.rar","size":1}}}}`))
			case "maint1":
				w.Write([]byte(`In these moments we are upgrading the site system`))
			default:
				w.Write([]byte(`{"type":"success","result":{"files":[]}}`))
			}
		case "/api/v2/getDownloadLink":
			if q.Get("premiumKey") != "goodkey" || q.Get("user") != "me" {
				w.Write([]byte(`{"type":"error","message":"Wrong login","code":8}`))
				return
			}
			if q.Get("file") == "prem999" {
				w.Write([]byte(`{"type":"error","message":"Access denied","code":1}`))
				return
			}
			w.Write([]byte(`{"type":"success","result":{"url":"https://s1.nitroflare.com/d/xyz","name":"x","size":"1"}}`))
		}
	}))
	t.Cleanup(srv.Close)
	return &Hoster{API: srv.URL + "/api/v2"}
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatches(t *testing.T) {
	h := New()
	for _, ok := range []string{"https://nitroflare.com/view/ABCDEF123/Film.mkv", "https://nitro.download/view/ABCDEF123", "http://www.nitroflare.net/view/ABCDEF123/"} {
		if !h.Matches(u(ok)) {
			t.Errorf("%s", ok)
		}
	}
	for _, bad := range []string{"https://nitroflare.com/folder/1", "https://example.com/view/ABCDEF123", "https://nitroflare.com/view/"} {
		if h.Matches(u(bad)) {
			t.Errorf("%s", bad)
		}
	}
}

func TestLinkCheckNeedsNoAccountAndGivesSizeAndHash(t *testing.T) {
	h := fake(t)
	r, err := h.Resolve(context.Background(), http.DefaultClient, u("https://nitroflare.com/view/abc123/Film.mkv"))
	if err != nil || r.Name != "Film.2024.mkv" || r.Size != 987654321 || r.Hash != "md5:d41d8cd98f00b204e9800998ecf8427e" {
		t.Fatalf("%+v %v", r, err)
	}
	for id, want := range map[string]string{"off456": "not found", "zzz999": "not found"} {
		if _, err := h.Resolve(context.Background(), http.DefaultClient, u("https://nitroflare.com/view/"+id)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u("https://nitroflare.com/view/maint1")); !errors.Is(err, plugin.ErrTemporary) {
		t.Fatalf("maintenance mode is temporary: %v", err)
	}
}

func TestPremiumDownloadAddressAndErrors(t *testing.T) {
	h := fake(t)
	src := u("https://nitroflare.com/view/abc123/Film.mkv")
	r, _ := h.Resolve(context.Background(), http.DefaultClient, src)
	ctx := func(key string) context.Context { return plugin.WithCredentials(context.Background(), creds{key}) }
	l, err := h.Link(ctx("goodkey"), http.DefaultClient, src, r)
	if err != nil || l.URL != "https://s1.nitroflare.com/d/xyz" || l.Name != r.Name {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := h.Link(context.Background(), http.DefaultClient, src, r); err == nil || !strings.Contains(err.Error(), "Account Manager") {
		t.Fatalf("%v", err)
	}
	if _, err := h.Link(ctx("badkey"), http.DefaultClient, src, r); err == nil || !strings.Contains(err.Error(), "login failed") {
		t.Fatalf("%v", err)
	}
	if _, err := h.Link(ctx("goodkey"), http.DefaultClient, u("https://nitroflare.com/view/prem999"), r); err == nil || !strings.Contains(err.Error(), "premium key") {
		t.Fatalf("%v", err)
	}
}
