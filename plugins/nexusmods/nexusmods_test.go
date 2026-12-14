package nexusmods

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"godownloader/plugin"
)

type creds map[string]string

func (c creds) Credentials(h string) (string, string, bool) { v, ok := c[h]; return "", v, ok }

func setup(t *testing.T) (*Hoster, context.Context) {
	mux := http.NewServeMux()
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("apikey") != "KEY" {
			w.WriteHeader(401)
			return false
		}
		return true
	}
	mux.HandleFunc("/games/skyrim/mods/42.json", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			w.Write([]byte(`{"name":"Cool Mod"}`))
		}
	})
	mux.HandleFunc("/games/skyrim/mods/42/files.json", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			w.Write([]byte(`{"files":[{"file_id":1,"file_name":"main.7z","size_kb":2,"category_name":"MAIN"},{"file_id":2,"file_name":"old.7z","size_kb":1,"category_name":"ARCHIVED"}]}`))
		}
	})
	mux.HandleFunc("/games/skyrim/mods/42/files/1.json", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			w.Write([]byte(`{"file_id":1,"file_name":"main.7z","size_kb":2}`))
		}
	})
	mux.HandleFunc("/games/skyrim/mods/42/files/1/download_link.json", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		if r.URL.Query().Get("key") == "" {
			w.WriteHeader(403)
			return
		}
		w.Write([]byte(`[{"name":"Nexus CDN","URI":"https://cdn.example/main.7z"}]`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	h := &Hoster{API: srv.URL, Now: func() time.Time { return time.Unix(1000, 0) }}
	return h, plugin.WithCredentials(context.Background(), creds{"nexusmods.com": "KEY"})
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatchesPagesAndNxmLinks(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://www.nexusmods.com/skyrim/mods/42":                     true,
		"https://www.nexusmods.com/skyrim/mods/42?tab=files&file_id=1": true,
		"nxm://skyrim/mods/42/files/1?key=a&expires=9&user_id=3":       true,
		"https://www.nexusmods.com/skyrim":                             false,
		"https://example.com/skyrim/mods/42":                           false,
	} {
		if got := h.Matches(u(raw)); got != want {
			t.Errorf("%s %v", raw, got)
		}
	}
}

func TestExpandListsCurrentFilesOnly(t *testing.T) {
	h, ctx := setup(t)
	exp, err := h.Expand(ctx, http.DefaultClient, u("https://www.nexusmods.com/skyrim/mods/42"))
	if err != nil || exp.Package != "Cool Mod" || len(exp.Items) != 1 || exp.Items[0].Name != "main.7z" || exp.Items[0].Size != 2048 {
		t.Fatalf("%+v %v", exp, err)
	}
	if _, err := h.Expand(context.Background(), http.DefaultClient, u("https://www.nexusmods.com/skyrim/mods/42")); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("%v", err)
	}
}

func TestLinkNeedsNxmKeyAndHonorsExpiry(t *testing.T) {
	h, ctx := setup(t)
	res := &plugin.Resolved{Name: "main.7z"}
	if _, err := h.Link(ctx, http.DefaultClient, u("https://www.nexusmods.com/skyrim/mods/42?file_id=1"), res); err == nil || !strings.Contains(err.Error(), "premium") {
		t.Fatalf("%v", err)
	}
	out, err := h.Link(ctx, http.DefaultClient, u("nxm://skyrim/mods/42/files/1?key=abc&expires=2000&user_id=3"), res)
	if err != nil || out.URL != "https://cdn.example/main.7z" {
		t.Fatalf("%+v %v", out, err)
	}
	if _, err := h.Link(ctx, http.DefaultClient, u("nxm://skyrim/mods/42/files/1?key=abc&expires=10&user_id=3"), res); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("%v", err)
	}
	r2, err := h.Resolve(ctx, http.DefaultClient, u("nxm://skyrim/mods/42/files/1?key=abc&expires=2000"))
	if err != nil || r2.Name != "main.7z" {
		t.Fatalf("%+v %v", r2, err)
	}
}
