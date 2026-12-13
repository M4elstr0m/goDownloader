package ard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func fake(t *testing.T) *Hoster {
	mux := http.NewServeMux()
	mux.HandleFunc("/page-gateway/pages/ard/item/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/page-gateway/pages/ard/item/")
		switch id {
		case "GEOBLOCKED1":
			w.Write([]byte(`{"title":"Geo","widgets":[{"mediaCollection":{"embedded":{"isGeoBlocked":true,"streams":[]}}}]}`))
		case "HLSONLY001":
			w.Write([]byte(`{"title":"Live","widgets":[{"mediaCollection":{"embedded":{"streams":[{"media":[{"url":"https://hls.example/a.m3u8","mimeType":"application/vnd.apple.mpegurl","maxHResolutionPx":1080}]}]}}}]}`))
		case "Y3JpZDovL2Fh":
			w.Write([]byte(`{"title":"Tagesschau: 20 Uhr/Spezial","widgets":[{"mediaCollection":{"embedded":{"streams":[{"media":[
				{"url":"https://cdn.example/low.mp4","mimeType":"video/mp4","maxHResolutionPx":640},
				{"url":"//cdn.example/high.mp4","mimeType":"video/mp4","maxHResolutionPx":1920},
				{"url":"https://hls.example/a.m3u8","mimeType":"application/vnd.apple.mpegurl","maxHResolutionPx":1920}]}]}}}]}`))
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Hoster{API: srv.URL}
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatchesVideoAndPlayerUrls(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://www.ardmediathek.de/video/tagesschau/tagesschau-20-uhr/das-erste/Y3JpZDovL2Fh": true,
		"https://www.ardmediathek.de/video/Y3JpZDovL2Fh":                                        true,
		"https://www.ardmediathek.de/ard/player/Y3JpZDovL2Fh":                                   true,
		"https://www.ardmediathek.de/sendung/tagesschau/Y3JpZDovL2Fh":                           false,
		"https://example.com/video/Y3JpZDovL2Fh":                                                false,
		"ftp://www.ardmediathek.de/video/Y3JpZDovL2Fh":                                          false,
	} {
		if got := h.Matches(u(raw)); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}

func TestExpandPicksTheBestMP4AndCleansTheName(t *testing.T) {
	h := fake(t)
	exp, err := h.Expand(context.Background(), http.DefaultClient, u("https://www.ardmediathek.de/video/tagesschau/x/das-erste/Y3JpZDovL2Fh"))
	if err != nil || len(exp.Items) != 1 {
		t.Fatalf("%+v %v", exp, err)
	}
	it := exp.Items[0]
	if it.URL != "https://cdn.example/high.mp4" || it.Name != "Tagesschau_ 20 Uhr_Spezial.mp4" || exp.Package == "" || it.Header.Get("Referer") == "" {
		t.Fatalf("%+v", it)
	}
}

func TestHLSOnlyGeoBlockAndMissing(t *testing.T) {
	h := fake(t)
	exp, err := h.Expand(context.Background(), http.DefaultClient, u("https://www.ardmediathek.de/video/HLSONLY001"))
	if err != nil || len(exp.Links) != 1 || exp.Links[0] != "https://hls.example/a.m3u8" {
		t.Fatalf("%+v %v", exp, err)
	}
	if _, err := h.Expand(context.Background(), http.DefaultClient, u("https://www.ardmediathek.de/video/GEOBLOCKED1")); err == nil || !strings.Contains(err.Error(), "geo-blocked") {
		t.Fatalf("%v", err)
	}
	if _, err := h.Expand(context.Background(), http.DefaultClient, u("https://www.ardmediathek.de/video/NOTEXISTS99")); err == nil {
		t.Fatal("missing video accepted")
	}
}
