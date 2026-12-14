package uitest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func (p *page) shot(dir, name string) {
	p.t.Helper()
	buf, err := chromedp.Run(p.ctx, chromedp.CaptureScreenshot())
	if err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644); err != nil {
		p.t.Fatal(err)
	}
}

func TestScreenshots(t *testing.T) {
	dir := os.Getenv("GODL_SHOTS")
	if dir == "" {
		t.Skip("set GODL_SHOTS=<dir> to write screenshots")
	}
	os.MkdirAll(dir, 0o755)
	p := newPage(t)
	if th := os.Getenv("GODL_SHOT_THEME"); th != "" {
		p.svc.UpdateSettings(map[string]any{"theme": th})
		p.run(chromedp.Navigate(p.base + "/"))
		p.waitJS(`document.documentElement.dataset.theme === ` + fmt.Sprintf("%q", th))
	}
	p.shot(dir, "01-empty-downloads")
	p.addLinks(strings.Join([]string{p.fileURL("/files/movie.mkv"), p.fileURL("/files/archive.zip"), p.fileURL("/files/song.mp3"), p.fileURL("/nothing/missing.bin")}, "\n"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 4`)
	p.shot(dir, "02-grabber")
	p.click("tab-downloads")
	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'l', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
	p.shot(dir, "03-add-dialog")
	p.click("add-cancel")
	p.click("tab-grabber")
	p.click("grabber-start-all")
	p.addLinks(p.fileURL("/slow/big.iso"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 2`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=downloading]')`)
	p.eval(`document.querySelectorAll('#panel-downloads tr.link')[0].click(); true`, nil)
	p.waitJS(`document.querySelector('#panel-downloads tr.link.selected')`)
	p.shot(dir, "04-downloads-running")
	p.click("tb-graph")
	p.waitJS(`document.querySelector('[data-testid=graph-total] polyline')`)
	p.shot(dir, "07-graph")
	p.click("tab-downloads")
	p.run(chromedp.EmulateViewport(340, 210))
	p.run(chromedp.Navigate(p.base + "/?view=limit"))
	p.waitJS(`document.querySelector('[data-testid=limit-form]')`)
	p.shot(dir, "08-speed-limit-window")
	p.run(chromedp.EmulateViewport(1024, 585))
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=menu-title-Settings]')`)
	p.click("menu-title-Settings")
	p.shot(dir, "05-settings-menu")
	p.click("menu-Settings-Settings")
	p.waitJS(`document.querySelector('#panel-settings').classList.contains('active')`)
	p.shot(dir, "06-settings-tab")
}

func TestThemeGallery(t *testing.T) {
	dir := os.Getenv("GODL_GALLERY")
	if dir == "" {
		t.Skip("set GODL_GALLERY=<dir> to write one screenshot per theme")
	}
	os.MkdirAll(dir, 0o755)
	for _, id := range []string{"", "light", "netwatch", "arasaka", "ctos", "cyberpunk", "obsidian", "glass"} {
		name := id
		if name == "" {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			p := newPage(t)
			p.run(chromedp.EmulateViewport(1280, 760))
			if _, err := p.svc.UpdateSettings(map[string]any{"theme": id}); err != nil {
				t.Fatal(err)
			}
			p.run(chromedp.Navigate(p.base + "/"))
			p.waitJS(`document.documentElement.dataset.theme === ` + fmt.Sprintf("%q", name))
			p.addLinks(strings.Join([]string{
				p.fileURL("/files/Big_Buck_Bunny_1080p.mkv"), p.fileURL("/files/Ubuntu_Server_24.04.zip"), p.fileURL("/files/Lofi_Beats_Vol3.mp3"),
				p.fileURL("/slow/archlinux-2026.12.01-x86_64.iso"), p.fileURL("/slow/Blender_Cycles_Benchmark.zip"), p.fileURL("/slow/Sintel_4K.mp4"),
			}, "\n"))
			p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 6`)
			p.click("grabber-start-all")
			p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=downloading]').length >= 2`)
			p.waitJS(`[...document.querySelectorAll('#panel-downloads tr.link')].some((r) => r.dataset.state === 'finished')`)
			p.eval(`document.querySelectorAll('#panel-downloads tr.link')[3].click(); true`, nil)
			p.run(chromedp.Sleep(1500 * time.Millisecond))
			p.shot(dir, "theme-"+name)
			if id == "" {
				p.click("tb-graph")
				p.waitJS(`document.querySelector('[data-testid=graph-total] polyline')`)
				p.run(chromedp.EmulateViewport(1280, 1900))
				p.run(chromedp.Sleep(3500 * time.Millisecond))
				p.shot(dir, "network")
			}
		})
	}
}
