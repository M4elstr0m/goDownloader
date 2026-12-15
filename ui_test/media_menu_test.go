package uitest

import (
	"context"
	"github.com/chromedp/chromedp"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 4`)
	p.eval(`(() => { const r = document.querySelector('#panel-grabber tr.package'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 120, clientY: 120})); return true })()`, nil)
	p.waitJS(`!!document.querySelector('[data-testid=ctx-media]')`)
	p.waitJS(`document.querySelectorAll('[data-testid=ctx-media-menu] .menu-item').length === 4`)
	p.click("ctx-media")
	p.click("ctx-media-audio")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled && l.kind !== 'image').every((l) => l.kind === 'audio') && [...window.__godl.store.links.values()].filter((l) => !l.disabled).length === 2`)
	if !p.exists(`#panel-grabber`) || p.count(`#panel-grabber tr.link`) != 4 {
		t.Fatal("choosing a format must keep the links in the Links tab")
	}

	p.eval(`(() => { const r = document.querySelector('#panel-grabber tr.package'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 120, clientY: 120})); return true })()`, nil)
	p.click("ctx-media")
	p.click("ctx-media-video")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled).every((l) => l.kind === 'video') && [...window.__godl.store.links.values()].filter((l) => !l.disabled).length === 2`)
}

type fakeLadderSite struct{}

func (fakeLadderSite) Name() string            { return "fakeladder" }
func (fakeLadderSite) Matches(u *url.URL) bool { return u.Hostname() == "ladder.invalid" }
func (fakeLadderSite) Resolve(context.Context, *http.Client, *url.URL) (*plugin.Resolved, error) {
	return nil, plugin.ErrNoHoster
}

func (fakeLadderSite) Expand(context.Context, *http.Client, *url.URL) (*plugin.Expansion, error) {
	var streams []plugin.Stream
	for _, h := range []int{1080, 720, 360} {
		streams = append(streams, plugin.Stream{Kind: plugin.KindVideo, Height: h, Container: "mp4", URL: "http://media.invalid/v" + strconv.Itoa(h) + ".mp4"})
	}
	streams = append(streams, plugin.Stream{Kind: plugin.KindAudio, Bitrate: 128000, Container: "m4a", URL: "http://media.invalid/a.m4a"})
	exp := plugin.BuildExpansion("Clip", streams)
	for _, it := range exp.Items {
		it.Group = "clip"
	}
	return exp, nil
}

func TestQualityMenuPicksTheSizeAndKeepsTheLinksTab(t *testing.T) {
	reg := &plugin.Registry{}
	reg.Register(fakeLadderSite{})
	reg.SetFallback(directhttp.Hoster{})
	p := newPageWith(t, reg)
	p.addLinks("https://ladder.invalid/watch")
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 2`)
	p.eval(`(() => { const r = document.querySelector('#panel-grabber tr.package'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 120, clientY: 120})); return true })()`, nil)
	p.click("ctx-quality")
	p.waitJS(`document.querySelectorAll('[data-testid=ctx-quality-menu] .menu-item').length === 6`)
	p.click("ctx-quality-720")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled && l.kind === 'video').map((l) => l.height).join() === '720'`)
	if p.count(`#panel-grabber.active`) != 1 {
		t.Fatal("choosing a quality must stay in the Links tab")
	}
	p.eval(`(() => { const r = document.querySelector('#panel-grabber tr.package'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 120, clientY: 120})); return true })()`, nil)
	p.click("ctx-quality")
	p.click("ctx-quality-worst")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled && l.kind === 'video').map((l) => l.height).join() === '360'`)
}

func TestOnlineIsGreenFailuresShowTheirFullTextOnHover(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/files/fine.bin") + "\n" + p.fileURL("/nothing/here.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 2`)
	p.waitJS(`document.querySelector('#panel-grabber .st-online') && document.querySelector('#panel-grabber .st-offline')`)
	var same bool
	p.eval(`getComputedStyle(document.querySelector('#panel-grabber .st-online')).color === getComputedStyle(document.querySelector('#panel-grabber .st-offline')).color`, &same)
	if same {
		t.Fatal("online and offline must not share a colour")
	}
	var tip string
	p.eval(`document.querySelector('#panel-grabber tr.link:has(.st-offline) td[data-col=avail]').title`, &tip)
	if len(tip) < 4 || tip == "Offline" {
		t.Fatalf("the offline cell must carry the reason as a tooltip: %q", tip)
	}
}

func TestAddingAMediaLinkAsksForTheQualityRightAway(t *testing.T) {
	reg := &plugin.Registry{}
	reg.Register(fakeLadderSite{})
	reg.SetFallback(directhttp.Hoster{})
	p := newPageWith(t, reg)
	if _, err := p.svc.UpdateSettings(map[string]any{"skipQualityPrompt": false}); err != nil {
		t.Fatal(err)
	}
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=downloads-table] th') !== null`)
	p.addLinks("https://ladder.invalid/watch")
	p.waitJS(`document.querySelector('[data-testid=keep-dialog]').open`)
	p.run(chromedp.Click(`[data-testid=keep-audio]`))
	p.click("keep-ok")
	p.waitJS(`!document.querySelector('[data-testid=keep-dialog]').open`)
	if p.exists(`[data-testid=quality-dialog][open]`) {
		t.Fatal("audio only has no size to choose")
	}
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled).map((l) => l.kind).join() === 'audio'`)
	p.eval(`(() => { const r = document.querySelector('#panel-grabber tr.package'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 120, clientY: 120})); return true })()`, nil)
	p.click("ctx-media")
	p.click("ctx-media-video")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled).map((l) => l.kind).join() === 'video'`)
	p.eval(`(() => { const r = document.querySelector('#panel-grabber tr.package'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 120, clientY: 120})); return true })()`, nil)
	p.click("ctx-quality")
	p.click("ctx-quality-360")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled).map((l) => l.height).join() === '360'`)
}

func TestLinksGetAnIconThatFollowsTheirExtension(t *testing.T) {
	p := newPage(t)
	p.addLinks(strings.Join([]string{p.fileURL("/files/a.mp4"), p.fileURL("/files/b.zip"), p.fileURL("/files/c.mp3"), p.fileURL("/files/d.png"), p.fileURL("/files/e.iso"), p.fileURL("/files/f.pdf"), p.fileURL("/files/g.exe"), p.fileURL("/files/h.unknown")}, "\n"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 8`)
	var got []string
	p.eval(`[...document.querySelectorAll('#panel-grabber tr.link')].map((r) => r.querySelector('.cell-icon').dataset.icon).sort()`, &got)
	want := "file,k-audio,k-image,x-app,x-archive,x-disc,x-doc,x-video"
	if strings.Join(got, ",") != want {
		t.Fatalf("%v", got)
	}
	var sizes []string
	p.eval(`[...document.querySelectorAll('#panel-grabber tr.link td[data-col=size]')].map((c) => c.innerText)`, &sizes)
	for _, s := range sizes {
		if s == "?" || s == "0 B" {
			t.Fatalf("the size of every file must be measured before downloading: %v", sizes)
		}
	}
}

func TestOneEntryPerVideoWithADropDownForTheVersion(t *testing.T) {
	reg := &plugin.Registry{}
	reg.Register(fakeLadderSite{})
	reg.SetFallback(directhttp.Hoster{})
	p := newPageWith(t, reg)
	p.addLinks("https://ladder.invalid/watch")
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 2`)
	var options []string
	p.eval(`[...document.querySelector('#panel-grabber select.variant').options].map((o) => o.text)`, &options)
	if len(options) != 3 || !strings.HasPrefix(options[0], "1080p") || !strings.HasPrefix(options[2], "360p") {
		t.Fatalf("every size is in the drop down: %v", options)
	}
	var id string
	p.eval(`[...document.querySelector('#panel-grabber select.variant').options].find((o) => o.text.startsWith('360p')).value`, &id)
	p.run(chromedp.SetValue(`#panel-grabber select.variant`, id))
	p.eval(`document.querySelector('#panel-grabber select.variant').dispatchEvent(new Event('change', {bubbles: true})); true`, nil)
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled && l.kind === 'video').map((l) => l.height).join() === '360'`)
	p.waitJS(`document.querySelector('#panel-grabber select.variant').selectedOptions[0].text.startsWith('360p') && document.querySelectorAll('#panel-grabber tr.link').length === 2`)
}

func TestKeepPromptComesFirstThenTheSizeForVideoOnly(t *testing.T) {
	reg := &plugin.Registry{}
	reg.Register(fakeLadderSite{})
	reg.SetFallback(directhttp.Hoster{})
	p := newPageWith(t, reg)
	if _, err := p.svc.UpdateSettings(map[string]any{"skipQualityPrompt": false}); err != nil {
		t.Fatal(err)
	}
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=downloads-table] th') !== null`)
	p.addLinks("https://ladder.invalid/watch")
	p.waitJS(`document.querySelector('[data-testid=keep-dialog]').open`)
	if p.exists(`[data-testid=quality-dialog][open]`) {
		t.Fatal("the keep question comes before the size")
	}
	p.run(chromedp.Click(`[data-testid=keep-video]`))
	p.click("keep-ok")
	p.waitJS(`document.querySelector('[data-testid=quality-dialog]').open`)
	p.waitJS(`document.getElementById('qualityFormatRow').hidden`)
	p.run(chromedp.SetValue(`[data-testid=quality-select]`, "720"))
	p.click("quality-ok")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => !l.disabled).map((l) => l.kind + l.height).join() === 'video720'`)
}
