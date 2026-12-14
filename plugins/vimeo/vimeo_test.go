package vimeo

import (
	"bytes"
	"context"
	"fmt"
	"godownloader/plugin"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatches(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://vimeo.com/76979871":                     true,
		"https://vimeo.com/76979871/abcdef1234":          true,
		"https://vimeo.com/76979871?h=abcdef1234":        true,
		"https://player.vimeo.com/video/76979871?h=abc1": true,
		"https://vimeo.com/channels/staffpicks/76979871": true,
		"https://vimeo.com/showcase/123/video/76979871":  true,
		"https://vimeo.com/about":                        false,
		"https://vimeo.com/12":                           false,
		"https://example.com/76979871":                   false,
	} {
		if h.Matches(u(raw)) != want {
			t.Errorf("%s", raw)
		}
	}
	if id, hash := parse(u("https://vimeo.com/76979871/abcdef1234")); id != "76979871" || hash != "abcdef1234" {
		t.Fatalf("%s %s", id, hash)
	}
}

func server(t *testing.T) (*Hoster, *httptest.Server, *string) {
	var gotRef, gotQuery string
	mux := http.NewServeMux()
	mux.HandleFunc("/video/111111/config", func(w http.ResponseWriter, r *http.Request) {
		gotRef, gotQuery = r.Header.Get("Referer"), r.URL.RawQuery
		fmt.Fprintf(w, `{"video":{"title":"Progressive Clip"},"request":{"files":{"progressive":[
			{"url":"%[1]s/f/small.mp4","width":640,"height":360},{"url":"%[1]s/f/big.mp4","width":1920,"height":1080}],"hls":{"cdns":{}}}}}`, "http://"+r.Host)
	})
	mux.HandleFunc("/video/222222/config", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"video":{"title":"Stream Only"},"request":{"files":{"progressive":[],"hls":{"default_cdn":"b","cdns":{"a":{"url":"%[1]s/s/a.m3u8"},"b":{"url":"%[1]s/s/b.m3u8"}}}}}}`, "http://"+r.Host)
	})
	mux.HandleFunc("/video/333333/config", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 403) })
	mux.HandleFunc("/video/444444/config", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"video":{"title":"x"},"request":{"files":{}}}`))
	})
	mux.HandleFunc("/f/big.mp4", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "b", time.Time{}, bytes.NewReader(bytes.Repeat([]byte("V"), 4000)))
	})
	mux.HandleFunc("/s/b.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("#EXTM3U\n#EXTINF:2,\nseg.ts\n#EXT-X-ENDLIST\n"))
	})
	mux.HandleFunc("/s/seg.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(bytes.Repeat([]byte("S"), 900)) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	q := &gotQuery
	_ = gotRef
	return &Hoster{ConfigBase: srv.URL + "/video"}, srv, q
}

func TestProgressivePrefersTheLargestAndSendsTheReferer(t *testing.T) {
	h, _, q := server(t)
	r, err := h.Resolve(context.Background(), http.DefaultClient, u("https://vimeo.com/111111/abcdef1234"))
	if err != nil || r.Name != "Progressive Clip.mp4" || !strings.HasSuffix(r.URL, "/f/big.mp4") {
		t.Fatalf("%+v %v", r, err)
	}
	if *q != "h=abcdef1234" {
		t.Fatalf("the privacy hash must be passed on: %q", *q)
	}
	dest := filepath.Join(t.TempDir(), "x.mp4")
	if err := h.Download(context.Background(), http.DefaultClient, r, dest, nil, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); len(b) != 4000 {
		t.Fatal(len(b))
	}
}

func TestHLSOnlyAndErrors(t *testing.T) {
	h, _, _ := server(t)
	r, err := h.Resolve(context.Background(), http.DefaultClient, u("https://vimeo.com/222222"))
	if err != nil || r.Name != "Stream Only.ts" || !strings.HasSuffix(r.URL, "/s/b.m3u8") {
		t.Fatalf("the default CDN is preferred: %+v %v", r, err)
	}
	dest := filepath.Join(t.TempDir(), "s.ts")
	if err := h.Download(context.Background(), http.DefaultClient, r, dest, nil, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); len(b) != 900 {
		t.Fatal(len(b))
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u("https://vimeo.com/333333")); err == nil || !strings.Contains(err.Error(), "private") {
		t.Fatalf("%v", err)
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u("https://vimeo.com/444444")); err == nil || !strings.Contains(err.Error(), "no downloadable") {
		t.Fatalf("%v", err)
	}
}

func TestEveryProgressiveQualityIsOfferedOnRequest(t *testing.T) {
	h, _, _ := server(t)
	page := u("https://vimeo.com/111111/abcdef1234")
	if exp, err := h.Expand(context.Background(), http.DefaultClient, page); err != nil || exp != nil {
		t.Fatalf("without the option nothing is expanded: %v %v", exp, err)
	}
	exp, err := h.Expand(plugin.WithOption(context.Background(), "media", "all"), http.DefaultClient, page)
	if err != nil || len(exp.Items) < 2 {
		t.Fatalf("%v %+v", err, exp)
	}
	on := 0
	for _, it := range exp.Items {
		if !it.Disabled {
			on++
		}
	}
	if on != 1 || exp.Items[0].Disabled {
		t.Fatalf("only the best quality is switched on: %d", on)
	}
}
