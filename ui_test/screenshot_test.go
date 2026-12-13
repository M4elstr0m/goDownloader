package uitest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	p.click("menu-title-Settings")
	p.shot(dir, "05-settings-menu")
	p.click("menu-Settings-Settings")
	p.waitJS(`document.querySelector('#panel-settings').classList.contains('active')`)
	p.shot(dir, "06-settings-tab")
}
