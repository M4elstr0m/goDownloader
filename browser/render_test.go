package browser_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"godownloader/browser"
)

func TestRenderPage_NoBrowser(t *testing.T) {
	t.Setenv("PATH", "") // ensure no Chromium is found
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := browser.RenderPage(ctx, "https://example.com", 5*time.Second)
	if err == nil {
		t.Fatal("expected error when no browser is found")
	}
	if !strings.Contains(err.Error(), "no chromium") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRenderPage_LocalServer(t *testing.T) {
	bin, ok := findAnyChromium()
	if !ok {
		t.Skip("no chromium found")
	}
	_ = bin

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!DOCTYPE html><html><head><title>Test</title></head>
		<body><video src="https://cdn.example.com/clip.mp4"></video></body></html>`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := browser.RenderPage(ctx, srv.URL, 20*time.Second)
	if err != nil {
		t.Fatalf("RenderPage: %v", err)
	}
	if !strings.Contains(res.HTML, "<video") {
		t.Errorf("rendered HTML does not contain expected video element; got:\n%s", res.HTML[:min(500, len(res.HTML))])
	}
}

func findAnyChromium() (string, bool) {
	names := []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p, true
		}
	}
	return "", false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
