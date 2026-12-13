package soundcloud

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

type fakeSite struct {
	srv     *httptest.Server
	validID atomic.Value
	idFetch atomic.Int32
	h       *Hoster
}

func newSite(t *testing.T) *fakeSite {
	f := &fakeSite{}
	f.validID.Store("a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6")
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><script src="%s/assets/vendor.js"></script><script src="%s/assets/app.js"></script></html>`, f.srv.URL, f.srv.URL)
	})
	mux.HandleFunc("/assets/vendor.js", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`var x = 1;`)) })
	mux.HandleFunc("/assets/app.js", func(w http.ResponseWriter, r *http.Request) {
		f.idFetch.Add(1)
		fmt.Fprintf(w, `window.cfg = {client_id:"%s", other: 2}`, f.validID.Load())
	})
	checkID := func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("client_id") != f.validID.Load() {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("/resolve", func(w http.ResponseWriter, r *http.Request) {
		if !checkID(w, r) {
			return
		}
		target := r.URL.Query().Get("url")
		switch {
		case strings.HasSuffix(target, "/my-song"):
			fmt.Fprintf(w, `{"kind":"track","id":1,"title":"My Song","permalink_url":%q,"streamable":true,"track_authorization":"AUTH1","user":{"username":"Artist"},
				"media":{"transcodings":[{"url":"%s/media/hls","format":{"protocol":"hls","mime_type":"audio/mpeg"}},{"url":"%s/media/prog","format":{"protocol":"progressive","mime_type":"audio/mpeg"}}]}}`, target, f.srv.URL, f.srv.URL)
		case strings.HasSuffix(target, "/locked"):
			w.Write([]byte(`{"kind":"track","id":2,"title":"Locked","streamable":false,"user":{"username":"A"}}`))
		case strings.HasSuffix(target, "/hlsonly"):
			fmt.Fprintf(w, `{"kind":"track","id":3,"title":"Only HLS","streamable":true,"user":{"username":"A"},"media":{"transcodings":[{"url":"x","format":{"protocol":"hls","mime_type":"audio/mpeg"}}]}}`)
		case strings.Contains(target, "/sets/"):
			fmt.Fprintf(w, `{"kind":"playlist","title":"My Set","tracks":[
				{"id":10,"kind":"track"},
				{"id":11,"title":"Full One","streamable":true,"user":{"username":"B"},"media":{"transcodings":[{"url":"%s/media/prog","format":{"protocol":"progressive","mime_type":"audio/mpeg"}}]}}]}`, f.srv.URL)
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/tracks", func(w http.ResponseWriter, r *http.Request) {
		if !checkID(w, r) {
			return
		}
		fmt.Fprintf(w, `[{"id":10,"title":"Stub Filled","streamable":true,"user":{"username":"C"},"media":{"transcodings":[{"url":"%s/media/prog","format":{"protocol":"progressive","mime_type":"audio/mpeg"}}]}}]`, f.srv.URL)
	})
	mux.HandleFunc("/media/prog", func(w http.ResponseWriter, r *http.Request) {
		if !checkID(w, r) {
			return
		}
		fmt.Fprintf(w, `{"url":"%s/cdn/%s/file.mp3"}`, f.srv.URL, r.URL.Query().Get("track_authorization"))
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	f.h = &Hoster{Site: f.srv.URL, API: f.srv.URL}
	return f
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatches(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://soundcloud.com/artist/my-song":     true,
		"https://soundcloud.com/artist/sets/my-set": true,
		"https://m.soundcloud.com/artist/my-song":   true,
		"https://soundcloud.com/artist":             false,
		"https://soundcloud.com/discover/sets/x":    false,
		"https://soundcloud.com/stream":             false,
		"https://example.com/artist/song":           false,
	} {
		if h.Matches(u(raw)) != want {
			t.Errorf("%s", raw)
		}
	}
}

func TestTrackResolveAndLinkExchange(t *testing.T) {
	f := newSite(t)
	r, err := f.h.Resolve(context.Background(), http.DefaultClient, u(f.srv.URL+"/artist/my-song"))
	if err != nil || r.Name != "Artist - My Song.mp3" || !strings.HasPrefix(r.URL, f.srv.URL+"/media/prog?") {
		t.Fatalf("progressive must be preferred over hls: %+v %v", r, err)
	}
	fresh, err := f.h.Link(context.Background(), http.DefaultClient, u(r.Source), r)
	if err != nil || fresh.URL != f.srv.URL+"/cdn/AUTH1/file.mp3" {
		t.Fatalf("%+v %v", fresh, err)
	}
	if f.idFetch.Load() != 1 {
		t.Fatalf("client id is cached, fetched %d times", f.idFetch.Load())
	}
}

func TestRotatedClientIDIsRediscovered(t *testing.T) {
	f := newSite(t)
	if _, err := f.h.Resolve(context.Background(), http.DefaultClient, u(f.srv.URL+"/artist/my-song")); err != nil {
		t.Fatal(err)
	}
	f.validID.Store("ffffffffffffffffffffffffffffffff")
	if _, err := f.h.Resolve(context.Background(), http.DefaultClient, u(f.srv.URL+"/artist/my-song")); err != nil {
		t.Fatalf("a refused id must be re-read from the site: %v", err)
	}
	if f.idFetch.Load() != 2 {
		t.Fatalf("%d", f.idFetch.Load())
	}
}

func TestPlaylistFillsStubTracksAndErrors(t *testing.T) {
	f := newSite(t)
	exp, err := f.h.Expand(context.Background(), http.DefaultClient, u(f.srv.URL+"/artist/sets/my-set"))
	if err != nil || exp.Package != "My Set" || len(exp.Items) != 2 || exp.Items[0].Name != "C - Stub Filled.mp3" {
		t.Fatalf("%+v %v", exp, err)
	}
	if exp, err := f.h.Expand(context.Background(), http.DefaultClient, u(f.srv.URL+"/artist/my-song")); exp != nil || err != nil {
		t.Fatal("single tracks are not expandable")
	}
	if _, err := f.h.Resolve(context.Background(), http.DefaultClient, u(f.srv.URL+"/artist/locked")); err == nil || !strings.Contains(err.Error(), "not streamable") {
		t.Fatalf("%v", err)
	}
	if _, err := f.h.Resolve(context.Background(), http.DefaultClient, u(f.srv.URL+"/artist/hlsonly")); err == nil || !strings.Contains(err.Error(), "no downloadable") {
		t.Fatalf("%v", err)
	}
	if _, err := f.h.Resolve(context.Background(), http.DefaultClient, u(f.srv.URL+"/artist/missing")); err == nil {
		t.Fatal("unknown track")
	}
}
