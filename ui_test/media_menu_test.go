package uitest

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

type fakePlaylist struct{}

func (fakePlaylist) Name() string            { return "fakeplaylist" }
func (fakePlaylist) Matches(u *url.URL) bool { return u.Hostname() == "list.invalid" }
func (fakePlaylist) Resolve(context.Context, *http.Client, *url.URL) (*plugin.Resolved, error) {
	return nil, plugin.ErrNoHoster
}

func (fakePlaylist) Expand(context.Context, *http.Client, *url.URL) (*plugin.Expansion, error) {
	exp := &plugin.Expansion{Package: "Road Trip"}
	for _, id := range []string{"one", "two"} {
		part := plugin.BuildExpansion("Song "+id, []plugin.Stream{
			{Kind: plugin.KindMuxed, Height: 360, Container: "mp4", URL: "http://media.invalid/" + id + "-360.mp4"},
			{Kind: plugin.KindVideo, Height: 1080, Container: "mp4", URL: "http://media.invalid/" + id + "-1080.mp4"},
			{Kind: plugin.KindAudio, Bitrate: 128000, Container: "m4a", URL: "http://media.invalid/" + id + ".m4a"},
		})
		for _, it := range part.Items {
			it.Group = id
		}
		exp.Items = append(exp.Items, part.Items...)
	}
	return exp, nil
}

func TestPlaylistFolderMenuChoosesWhatEveryTrackKeeps(t *testing.T) {
	reg := &plugin.Registry{}
	reg.Register(fakePlaylist{})
	reg.SetFallback(directhttp.Hoster{})
	p := newPageWith(t, reg)
	p.addLinks("https://list.invalid/playlist")
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 6`)
	p.eval(`(() => { const r = document.querySelector('#panel-grabber tr.package'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 120, clientY: 120})); return true })()`, nil)
	p.waitJS(`!!document.querySelector('[data-testid=ctx-media]')`)
	p.waitJS(`document.querySelectorAll('[data-testid=ctx-media-menu] .menu-item').length === 4`)
	p.click("ctx-media")
	p.click("ctx-media-audio")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled && l.kind !== 'image').every((l) => l.kind === 'audio') && [...window.__godl.store.links.values()].filter((l) => !l.disabled).length === 2`)
	if !p.exists(`#panel-grabber`) || p.count(`#panel-grabber tr.link`) != 6 {
		t.Fatal("choosing a format must keep the links in the Links tab")
	}

	p.eval(`(() => { const r = document.querySelector('#panel-grabber tr.package'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 120, clientY: 120})); return true })()`, nil)
	p.click("ctx-media")
	p.click("ctx-media-video")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled).every((l) => l.kind === 'video') && [...window.__godl.store.links.values()].filter((l) => !l.disabled).length === 2`)
}
