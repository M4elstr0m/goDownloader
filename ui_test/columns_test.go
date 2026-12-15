package uitest

import (
	"strconv"
	"testing"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

func (p *page) colWidth(tab, col string) float64 {
	var w float64
	p.eval(`document.querySelector('#panel-`+tab+` col[data-col=`+col+`]').getBoundingClientRect().width`, &w)
	return w
}

func (p *page) dragGrip(tab, col string, dx float64) {
	var box []float64
	p.eval(`(() => { const r = document.querySelector('[data-testid=`+tab+`-resize-`+col+`]').getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2] })()`, &box)
	p.run(
		chromedp.MouseEvent(input.DispatchMouseEventTypeMouseMoved, box[0], box[1]),
		chromedp.MouseEvent(input.DispatchMouseEventTypeMousePressed, box[0], box[1], chromedp.ButtonLeft),
		chromedp.MouseEvent(input.DispatchMouseEventTypeMouseMoved, box[0]+dx/2, box[1], chromedp.ButtonLeft),
		chromedp.MouseEvent(input.DispatchMouseEventTypeMouseMoved, box[0]+dx, box[1], chromedp.ButtonLeft),
		chromedp.MouseEvent(input.DispatchMouseEventTypeMouseReleased, box[0]+dx, box[1], chromedp.ButtonLeft),
	)
}

func TestColumnHeadersCanBeResizedAndTheWidthsAreKept(t *testing.T) {
	p := newPage(t)
	p.run(chromedp.EmulateViewport(1280, 800))
	before := p.colWidth("downloads", "name")
	next := p.colWidth("downloads", "size")
	p.dragGrip("downloads", "name", 80)
	p.waitJS(`document.querySelector('#panel-downloads col[data-col=name]').getBoundingClientRect().width > ` + ftoa(before+60))
	after := p.colWidth("downloads", "name")
	if shrunk := p.colWidth("downloads", "size"); shrunk >= next {
		t.Fatalf("the next column should give way: %v -> %v", next, shrunk)
	}
	if sorted := p.exists(`#panel-downloads th[data-sort]`); sorted {
		t.Fatal("resizing must not sort the column")
	}

	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=downloads-table] th') !== null`)
	if kept := p.colWidth("downloads", "name"); kept < after-2 || kept > after+2 {
		t.Fatalf("the width was not kept: %v vs %v", kept, after)
	}

	p.dragGrip("downloads", "name", -5000)
	p.waitJS(`document.querySelector('#panel-downloads col[data-col=name]').getBoundingClientRect().width < ` + ftoa(before))
	if w := p.colWidth("downloads", "name"); w < 20 {
		t.Fatalf("a column must not vanish: %v", w)
	}

	p.eval(`document.querySelector('[data-testid=downloads-resize-name]').dispatchEvent(new MouseEvent('dblclick', {bubbles: true})); true`, nil)
	p.waitJS(`Math.abs(document.querySelector('#panel-downloads col[data-col=name]').getBoundingClientRect().width - ` + ftoa(before) + `) < 2`)
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
