package engine_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

type unsizedSite struct{ base string }

func (unsizedSite) Name() string            { return "unsized" }
func (unsizedSite) Matches(u *url.URL) bool { return u.Hostname() == "unsized.invalid" }
func (s unsizedSite) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return &plugin.Resolved{Name: "clip.mp4", Size: -1, URL: s.base + u.Path, Header: http.Header{"X-Needed": {"yes"}}}, nil
}

func TestUnknownSizesAreMeasuredBeforeTheDownloadStarts(t *testing.T) {
	data := randomBytes(12345)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Needed") != "yes" {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/nohead" && r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		http.ServeContent(w, r, "x", time.Time{}, strings.NewReader(string(data)))
	}))
	defer srv.Close()
	reg := &plugin.Registry{}
	reg.Register(unsizedSite{base: srv.URL})
	reg.SetFallback(directhttp.Hoster{})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	got := e.Grab(context.Background(), []string{"https://unsized.invalid/withhead", "https://unsized.invalid/nohead"}, engine.Options{})
	if len(got) != 2 {
		t.Fatal(len(got))
	}
	for _, l := range got {
		if l.Size != int64(len(data)) {
			t.Errorf("%s: size %d, want %d", l.URL, l.Size, len(data))
		}
	}
	fmt.Print()
}
