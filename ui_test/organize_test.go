package uitest

import (
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestShiftAndCtrlMouseDownDoNotStartATextSelection(t *testing.T) {
	p := newPage(t)
	p.addLinks(strings.Join([]string{p.fileURL("/files/a.bin"), p.fileURL("/files/b.bin"), p.fileURL("/files/c.bin"), p.fileURL("/files/d.bin")}, "\n"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 4`)
	var blocked []bool
	p.eval(`['shiftKey', 'ctrlKey'].map((k) => { const row = document.querySelectorAll('#panel-grabber tr.link td.name')[1]; const ev = new MouseEvent('mousedown', {bubbles: true, cancelable: true, [k]: true}); row.dispatchEvent(ev); return ev.defaultPrevented })`, &blocked)
	if len(blocked) != 2 || !blocked[0] || !blocked[1] {
		t.Fatalf("modifier mouse down must be cancelled: %v", blocked)
	}
	p.eval(`document.querySelectorAll('#panel-grabber tr.link')[0].click(); document.querySelectorAll('#panel-grabber tr.link')[3].dispatchEvent(new MouseEvent('click', {bubbles: true, shiftKey: true})); true`, nil)
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link.selected').length === 4`)
}

func packagesOf(p *page) string {
	var out string
	p.eval(`[...window.__godl.store.links.values()].map((l) => l.name + '=' + l.package).sort().join()`, &out)
	return out
}

func TestSelectedLinksGoIntoOnePackageFromTheButtonAndByDragging(t *testing.T) {
	p := newPage(t)
	p.addLinks(strings.Join([]string{p.fileURL("/files/a.bin"), p.fileURL("/files/b.bin"), p.fileURL("/files/c.bin")}, "\n"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 3`)
	p.waitJS(`document.querySelector('[data-testid=grabber-group]').disabled`)
	p.eval(`document.querySelectorAll('#panel-grabber tr.link')[0].click(); document.querySelectorAll('#panel-grabber tr.link')[1].dispatchEvent(new MouseEvent('click', {bubbles: true, shiftKey: true})); true`, nil)
	p.waitJS(`!document.querySelector('[data-testid=grabber-group]').disabled`)
	p.click("grabber-group")
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open`)
	p.run(chromedp.SendKeys(`[data-testid=prompt-input]`, "Trip"))
	p.click("prompt-ok")
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => l.package === 'Trip').length === 2`)
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.package').length === 2`)

	p.eval(`(() => {
		const rows = [...document.querySelectorAll('#panel-grabber tr.link')];
		const lone = rows.find((r) => !window.__godl.store.links.get(Number(r.dataset.id)).package.includes('Trip'));
		const dt = new DataTransfer();
		lone.dispatchEvent(new DragEvent('dragstart', {bubbles: true, dataTransfer: dt}));
		const pkg = document.querySelector('#panel-grabber tr.package[data-pkg="Trip"]');
		pkg.dispatchEvent(new DragEvent('dragover', {bubbles: true, cancelable: true, dataTransfer: dt}));
		pkg.dispatchEvent(new DragEvent('drop', {bubbles: true, cancelable: true, dataTransfer: dt}));
		return true })()`, nil)
	p.waitJS(`[...window.__godl.store.links.values()].filter((l) => l.package === 'Trip').length === 3`)
	if got := packagesOf(p); strings.Count(got, "=Trip") != 3 {
		t.Fatal(got)
	}
}

func TestCtrlGGroupsTheSelectionOnTheLinksTab(t *testing.T) {
	p := newPage(t)
	p.addLinks(strings.Join([]string{p.fileURL("/files/a.bin"), p.fileURL("/files/b.bin")}, "\n"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 2`)
	p.eval(`document.activeElement.blur(); document.dispatchEvent(new KeyboardEvent('keydown', {key: 'a', ctrlKey: true, bubbles: true})); document.dispatchEvent(new KeyboardEvent('keydown', {key: 'g', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open`)
	p.run(chromedp.SendKeys(`[data-testid=prompt-input]`, "Both"))
	p.click("prompt-ok")
	p.waitJS(`[...window.__godl.store.links.values()].every((l) => l.package === 'Both')`)
}
