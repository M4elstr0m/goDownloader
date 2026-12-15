package uitest

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

const scanJS = `(() => {
  const parse = (c) => {
    let m = c.match(/^rgba?\(([^)]+)\)$/);
    if (m) { const v = m[1].split(/[ ,\/]+/).filter(Boolean).map(parseFloat); return [v[0], v[1], v[2], v.length > 3 ? v[3] : 1]; }
    m = c.match(/^color\(srgb ([^)]+)\)$/);
    if (m) { const v = m[1].split(/[ \/]+/).filter(Boolean).map(parseFloat); return [v[0] * 255, v[1] * 255, v[2] * 255, v.length > 3 ? v[3] : 1]; }
    return null;
  };
  const lum = (c) => { const f = (x) => { x /= 255; return x <= 0.03928 ? x / 12.92 : Math.pow((x + 0.055) / 1.055, 2.4); }; return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2]); };
  const over = (top, bottom) => { const a = top[3]; return [top[0] * a + bottom[0] * (1 - a), top[1] * a + bottom[1] * (1 - a), top[2] * a + bottom[2] * (1 - a), 1]; };
  const background = (el) => {
    const layers = [];
    for (let n = el; n; n = n.parentElement) {
      const cs = getComputedStyle(n);
      const c = parse(cs.backgroundColor);
      if (cs.backgroundImage !== "none" && !(c && c[3] >= 1)) return null;
      if (c && c[3] > 0) { layers.push(c); if (c[3] >= 1) break; }
    }
    if (!layers.length || layers[layers.length - 1][3] < 1) return null;
    return layers.reverse().reduce((acc, c) => over(c, acc));
  };
  const visible = (el) => {
    if (el.closest("[hidden], dialog:not([open])")) return false;
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return false;
    for (let n = el; n; n = n.parentElement) { const cs = getComputedStyle(n); if (cs.display === "none" || cs.visibility === "hidden" || parseFloat(cs.opacity) < 0.05) return false; }
    return true;
  };
  return (root) => {
    const out = [];
    const els = [root, ...root.querySelectorAll("*")];
    for (const el of els) {
      if (!visible(el) || el.disabled || el.closest(".disabled, [disabled], .unavailable")) continue;
      const own = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
      const field = (el.tagName === "INPUT" && !["checkbox", "radio", "range"].includes(el.type) && el.value) || el.tagName === "SELECT" || el.tagName === "TEXTAREA";
      if (!own && !field) continue;
      const cs = getComputedStyle(el);
      const fg = parse(cs.color), bg = background(el);
      if (!fg || !bg) continue;
      const solid = over(fg, bg);
      const l1 = lum(solid), l2 = lum(bg);
      const ratio = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
      if (ratio < 2.2) out.push(el.tagName.toLowerCase() + "." + [...el.classList].join(".") + "[" + (el.dataset.testid || "") + "] '" + (el.innerText || el.value || "").trim().slice(0, 24) + "' " + cs.color + " on " + bg.map(Math.round).join(",") + " ratio " + ratio.toFixed(2));
    }
    return out;
  };
})()`

func (p *page) scan(label string, root string, found map[string]bool) {
	p.t.Helper()
	var out []string
	p.eval(`(() => { const f = `+scanJS+`; const r = document.querySelector(`+fmt.Sprintf("%q", root)+`); return r ? f(r) : [] })()`, &out)
	for _, o := range out {
		found[label+": "+o] = true
	}
}

func (p *page) hover(css string) bool {
	var box []float64
	p.eval(`(() => { const e = document.querySelector(`+fmt.Sprintf("%q", css)+`); if (!e) return []; e.scrollIntoView({block: 'nearest'}); const r = e.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2] })()`, &box)
	if len(box) != 2 {
		return false
	}
	p.run(chromedp.MouseEvent(input.DispatchMouseEventTypeMouseMoved, box[0], box[1]))
	return true
}

func TestEveryThemeKeepsTextReadableInEveryState(t *testing.T) {
	for _, id := range []string{"", "light", "netwatch", "arasaka", "ctos", "cyberpunk", "obsidian", "glass"} {
		name := id
		if name == "" {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			p := newPage(t)
			p.run(chromedp.EmulateViewport(1280, 900))
			if _, err := p.svc.UpdateSettings(map[string]any{"theme": id}); err != nil {
				t.Fatal(err)
			}
			p.run(chromedp.Navigate(p.base + "/"))
			p.waitJS(`document.documentElement.dataset.theme === ` + fmt.Sprintf("%q", name))
			found := map[string]bool{}
			p.addLinks(strings.Join([]string{p.fileURL("/files/a.zip"), p.fileURL("/files/b.bin"), p.fileURL("/slow/c.iso")}, "\n"))
			p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 3`)
			p.scan("links", "body", found)
			p.click("grabber-start-all")
			p.waitJS(`[...document.querySelectorAll('#panel-downloads tr.link')].some((r) => r.dataset.state === 'finished')`)
			p.eval(`document.querySelectorAll('#panel-downloads tr.link')[0].click(); true`, nil)
			p.scan("downloads", "body", found)
			p.scan("downloads-selected", "body", found)

			for _, sel := range []string{"#menubar .menu-title", "#toolbar .tb", ".tab", "#panel-downloads tr.row", "#panel-downloads button", "#panel-downloads th"} {
				var n int
				p.eval(`document.querySelectorAll(`+fmt.Sprintf("%q", sel)+`).length`, &n)
				for i := 0; i < n && i < 14; i++ {
					one := fmt.Sprintf("(%s):nth-of-type(%d)", sel, i+1)
					_ = one
					var idx string
					p.eval(`(() => { const e = document.querySelectorAll(`+fmt.Sprintf("%q", sel)+`)[`+fmt.Sprint(i)+`]; e.dataset.scanIdx = 'x'; return 'x' })()`, &idx)
					if p.hover(`[data-scan-idx]`) {
						p.scan("hover "+sel, "[data-scan-idx]", found)
					}
					p.eval(`document.querySelectorAll('[data-scan-idx]').forEach((e) => delete e.dataset.scanIdx); true`, nil)
				}
			}

			p.eval(`(() => { const r = document.querySelector('#panel-downloads tr.link'); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 300, clientY: 200})); return true })()`, nil)
			p.waitJS(`!document.querySelector('#contextmenu').hidden`)
			p.scan("context menu", "#contextmenu", found)
			var items int
			p.eval(`document.querySelectorAll('#contextmenu > .menu-item').length`, &items)
			for i := 0; i < items; i++ {
				p.eval(`document.querySelectorAll('#contextmenu > .menu-item')[`+fmt.Sprint(i)+`].dataset.scanIdx = 'x'; true`, nil)
				p.hover(`[data-scan-idx]`)
				p.scan("hover context item", "[data-scan-idx]", found)
				p.eval(`document.querySelectorAll('[data-scan-idx]').forEach((e) => delete e.dataset.scanIdx); true`, nil)
			}
			p.eval(`document.dispatchEvent(new MouseEvent('click', {bubbles: true})); true`, nil)

			p.click("menu-title-Settings")
			p.click("menu-Settings-Settings")
			p.waitJS(`document.querySelector('[data-testid=settings-nav]')`)
			var cats []string
			p.eval(`[...document.querySelectorAll('[data-testid=settings-nav] .cat[data-cat]:not(.unavailable)')].map((c) => c.dataset.cat)`, &cats)
			for _, c := range cats {
				p.click("cat-" + c)
				time.Sleep(60 * time.Millisecond)
				p.scan("settings "+c, "dialog[open]", found)
			}
			p.eval(`document.querySelectorAll('dialog[open]').forEach((d) => d.close()); true`, nil)
			p.click("tb-graph")
			p.waitJS(`document.querySelector('[data-testid=graph-total]')`)
			p.scan("dashboard", "body", found)

			for k := range found {
				t.Error(k)
			}
		})
	}
}

func TestNoDropDownCutsItsText(t *testing.T) {
	for _, id := range []string{"", "light", "netwatch", "arasaka", "ctos", "cyberpunk", "obsidian", "glass"} {
		p := newPage(t)
		p.run(chromedp.EmulateViewport(1280, 900))
		if _, err := p.svc.UpdateSettings(map[string]any{"theme": id}); err != nil {
			t.Fatal(err)
		}
		p.run(chromedp.Navigate(p.base + "/"))
		p.waitJS(`document.querySelector('[data-testid=downloads-table] th') !== null`)
		p.addLinks(p.fileURL("/files/a.bin"))
		p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
		var bad []string
		check := `[...document.querySelectorAll('select')].filter((s) => s.offsetParent !== null).map((s) => { const c = getComputedStyle(s); const need = parseFloat(c.fontSize) * 1.25 + parseFloat(c.paddingTop) + parseFloat(c.paddingBottom) + parseFloat(c.borderTopWidth) + parseFloat(c.borderBottomWidth); return s.offsetHeight + 0.5 < need ? (s.dataset.testid || s.id || 'select') + ' ' + s.offsetHeight + '<' + need.toFixed(1) : '' }).filter(Boolean)`
		p.eval(check, &bad)
		p.click("tb-settings")
		p.waitJS(`document.querySelector('.settings-nav .cat.active')`)
		var more []string
		p.eval(check, &more)
		bad = append(bad, more...)
		p.click("tb-graph")
		p.waitJS(`document.querySelector('[data-testid=graph-window]')`)
		p.eval(check, &more)
		bad = append(bad, more...)
		var heights []float64
		p.eval(`document.querySelectorAll('.tab')[0].click(); true`, nil)
		p.waitJS(`document.querySelector('#panel-downloads.active')`)
		p.eval(`['#panel-downloads .bottombar button', '#panel-downloads .bottombar select', '#panel-downloads .bottombar input[type=text]'].map((s) => document.querySelector(s).offsetHeight)`, &heights)
		if len(heights) == 3 && (heights[0] < heights[1]-1 || heights[0] > heights[1]+1 || heights[2] < heights[1]-1 || heights[2] > heights[1]+1) {
			bad = append(bad, fmt.Sprintf("button, drop down and field heights differ: %v", heights))
		}
		if len(bad) > 0 {
			t.Errorf("theme %q: drop downs too short for their text: %v", id, bad)
		}
	}
}
