package engine_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/directhttp"
	"godownloader/transfer"
)

type fakeMedia struct{ base string }

func (fakeMedia) Name() string { return "fakemedia" }
func (fakeMedia) Matches(u *url.URL) bool {
	return u.Hostname() == "media.invalid"
}

func (f fakeMedia) streams() []plugin.Stream {
	return []plugin.Stream{
		{Kind: plugin.KindMuxed, Height: 720, Container: "mp4", URL: f.base + "/v720.mp4"},
		{Kind: plugin.KindMuxed, Height: 360, Container: "mp4", URL: f.base + "/v360.mp4"},
		{Kind: plugin.KindAudio, Bitrate: 128000, Container: "m4a", URL: f.base + "/a.m4a"},
		{Kind: plugin.KindImage, Width: 640, Height: 360, URL: f.base + "/t.jpg"},
	}
}

func (f fakeMedia) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return plugin.BuildExpansion("Clip", f.streams()).Items[0], nil
}

func (f fakeMedia) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	if !plugin.WantsAllStreams(ctx) {
		return nil, nil
	}
	return plugin.BuildExpansion("Clip", f.streams()), nil
}

func (fakeMedia) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, l *transfer.Limiter, p func(done, total int64)) error {
	return transfer.Download(ctx, c, transfer.Request{URL: r.URL, Dest: dest, Chunks: 1, Limiter: l, OnProgress: p})
}

func TestOfferingEveryFormatCreatesSwitchedOffLinksForTheRest(t *testing.T) {
	data := randomBytes(20_000)
	srv := rangeServer(data)
	defer srv.Close()
	run := func(all bool) ([]engine.Link, string) {
		dir := t.TempDir()
		reg := &plugin.Registry{}
		reg.Register(fakeMedia{base: srv.URL})
		reg.SetFallback(directhttp.Hoster{})
		e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: dir, MediaOneLink: !all}, Registry: reg, RetryDelays: []time.Duration{time.Millisecond}})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		e.Start(ctx)
		got := e.Grab(ctx, []string{"https://media.invalid/watch?v=1"}, engine.Options{})
		var ids []int
		for _, l := range got {
			ids = append(ids, l.ID)
		}
		e.Commit(ids, true)
		waitIdleOrSettle(t, e, 1)
		time.Sleep(200 * time.Millisecond)
		return e.Links(), dir
	}

	links, _ := run(false)
	if len(links) != 1 || links[0].Disabled {
		t.Fatalf("by default one link with the best quality: %+v", links)
	}

	links, dir := run(true)
	if len(links) != 4 {
		t.Fatalf("every format must be offered: %d", len(links))
	}
	kinds := map[string]bool{}
	var on []string
	for _, l := range links {
		kinds[l.Kind] = true
		if !l.Disabled {
			on = append(on, l.Name)
		}
	}
	if !kinds["muxed"] || !kinds["audio"] || !kinds["image"] || len(on) != 1 || !strings.Contains(on[0], "[720p].mp4") {
		t.Fatalf("kinds %v, on %v", kinds, on)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || !strings.Contains(entries[0].Name(), "720p") {
		t.Fatalf("only the switched on file may be downloaded: %v", entries)
	}
}
