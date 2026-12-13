package dailymotion

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newServer(t *testing.T) (*Hoster, *httptest.Server) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta/abc123", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"title":"My: Clip?","qualities":{"auto":[{"type":"application/x-mpegURL","url":"%s/stream/master.m3u8"}]}}`, "http://"+r.Host)
	})
	mux.HandleFunc("/meta/mp4only", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"title":"Plain","qualities":{"720":[{"type":"video/mp4","url":"%s/files/plain.mp4"}]}}`, "http://"+r.Host)
	})
	mux.HandleFunc("/meta/private1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":{"title":"This video is private","message":"x"}}`))
	})
	mux.HandleFunc("/meta/empty11", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"title":"x","qualities":{}}`)) })
	mux.HandleFunc("/stream/master.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=900\nlow.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=2000\nhigh.m3u8\n"))
	})
	mux.HandleFunc("/stream/high.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("#EXTM3U\n#EXTINF:2,\nseg1.ts\n#EXTINF:2,\nseg2.ts\n#EXT-X-ENDLIST\n"))
	})
	mux.HandleFunc("/stream/seg1.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(bytes.Repeat([]byte("A"), 700)) })
	mux.HandleFunc("/stream/seg2.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(bytes.Repeat([]byte("B"), 300)) })
	mux.HandleFunc("/files/plain.mp4", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "p", time.Time{}, bytes.NewReader(bytes.Repeat([]byte("M"), 5000)))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Hoster{MetadataBase: srv.URL + "/meta"}, srv
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatches(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://www.dailymotion.com/video/x9yfz8u":        true,
		"https://dailymotion.com/video/x9yfz8u?playlist=1": true,
		"https://dai.ly/x9yfz8u":                           true,
		"https://geo.dailymotion.com/player.html?video=x":  false,
		"https://www.dailymotion.com/playlist/xyz":         false,
		"https://example.com/video/x9yfz8u":                false,
	} {
		if h.Matches(u(raw)) != want {
			t.Errorf("%s", raw)
		}
	}
}

func TestStreamIsDownloadedThroughHLS(t *testing.T) {
	h, _ := newServer(t)
	r, err := h.Resolve(context.Background(), http.DefaultClient, u("https://www.dailymotion.com/video/abc123"))
	if err != nil || r.Name != "My_ Clip_.ts" {
		t.Fatalf("%+v %v", r, err)
	}
	dest := filepath.Join(t.TempDir(), "o.ts")
	if err := h.Download(context.Background(), http.DefaultClient, r, dest, nil, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(dest)
	if len(b) != 1000 || b[0] != 'A' || b[999] != 'B' {
		t.Fatalf("%d bytes", len(b))
	}
}

func TestMP4FallbackAndErrors(t *testing.T) {
	h, _ := newServer(t)
	r, err := h.Resolve(context.Background(), http.DefaultClient, u("https://www.dailymotion.com/video/mp4only"))
	if err != nil || r.Name != "Plain.mp4" {
		t.Fatalf("%+v %v", r, err)
	}
	dest := filepath.Join(t.TempDir(), "p.mp4")
	if err := h.Download(context.Background(), http.DefaultClient, r, dest, nil, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); len(b) != 5000 {
		t.Fatal(len(b))
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u("https://www.dailymotion.com/video/private1")); err == nil || !strings.Contains(err.Error(), "private") {
		t.Fatalf("%v", err)
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u("https://www.dailymotion.com/video/empty11")); err == nil || !strings.Contains(err.Error(), "no playable") {
		t.Fatalf("%v", err)
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u("https://www.dailymotion.com/video/missing1")); err == nil {
		t.Fatal("unknown id")
	}
}
