package uitest

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestNetwatchSweepsInsteadOfFlickering(t *testing.T) {
	p := newPage(t)
	if _, err := p.svc.UpdateSettings(map[string]any{"theme": "netwatch"}); err != nil {
		t.Fatal(err)
	}
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.documentElement.dataset.theme === 'netwatch'`)
	p.eval(`document.querySelector('.tab:not(.active)').click(); true`, nil)
	var names []string
	p.eval(`[document.querySelector('.panel.active'), document.querySelector('#toolbar .tb')].map((e) => getComputedStyle(e).animationName)`, &names)
	if names[0] != "nw-on" || names[1] != "none" {
		t.Fatalf("a panel must sweep and hovering a button must not animate: %v", names)
	}
	var flick bool
	p.eval(`[...document.styleSheets].some((s) => { try { return [...s.cssRules].some((r) => r.name === 'nw-flick' || r.name === 'nw-boot') } catch { return false } })`, &flick)
	if flick {
		t.Fatal("the flicker keyframes must be gone")
	}
	if dir := os.Getenv("GODL_SHOTS_TMP"); dir != "" {
		p.eval(`document.querySelector('.tab:not(.active)').click(); true`, nil)
		time.Sleep(120 * time.Millisecond)
		p.shot(dir, "netwatch-mid-sweep")
		fmt.Println("shot written")
	}
}

func TestSettingsCategoryIconsAreNeverTheColourOfTheirBackground(t *testing.T) {
	p := newPage(t)
	for _, id := range []string{"", "light", "netwatch", "arasaka", "ctos", "cyberpunk", "obsidian", "glass"} {
		if _, err := p.svc.UpdateSettings(map[string]any{"theme": id}); err != nil {
			t.Fatal(err)
		}
		p.run(chromedp.Navigate(p.base + "/"))
		p.waitJS(`document.querySelector('[data-testid=tb-settings]')`)
		p.click("tb-settings")
		p.waitJS(`document.querySelector('.settings-nav .cat.active svg')`)
		var same bool
		p.eval(`(() => { const c = document.querySelector('.settings-nav .cat.active'); const stroke = getComputedStyle(c.querySelector('svg path, svg circle, svg rect, svg line')).stroke; const bg = getComputedStyle(c).backgroundColor; return stroke === bg })()`, &same)
		if same {
			t.Errorf("theme %q: the active category icon has the colour of its background", id)
		}
	}
}
