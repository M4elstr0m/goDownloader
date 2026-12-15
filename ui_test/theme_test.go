package uitest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

const bg = `getComputedStyle(document.body).backgroundColor`

func (p *page) openThemes() {
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-User Interface")
	p.waitJS(`document.querySelector('[data-testid=themes-table]')`)
}

func (p *page) fire(id, event string) {
	p.eval(`document.querySelector('[data-testid=`+id+`]').dispatchEvent(new Event('`+event+`', {bubbles: true})); true`, nil)
}

func TestDefaultThemeIsDark(t *testing.T) {
	p := newPage(t)
	var got string
	p.eval(bg, &got)
	if got != "rgb(30, 31, 35)" {
		t.Fatalf("default background %s", got)
	}
	var scheme, attr string
	p.eval(`getComputedStyle(document.documentElement).colorScheme`, &scheme)
	p.eval(`document.documentElement.dataset.theme`, &attr)
	if scheme != "dark" || attr != "dark" {
		t.Fatalf("scheme %q theme attribute %q", scheme, attr)
	}
}

func TestBuiltInLightThemeAndUserThemeFromFolder(t *testing.T) {
	p := newPage(t)
	themes := filepath.Join(p.cfg, "themes")
	os.MkdirAll(themes, 0o755)
	os.WriteFile(filepath.Join(themes, "midnight.css"), []byte("/* name: Midnight Blue\n author: tester */\n:root { --color-window: rgb(1, 2, 3); }"), 0o644)
	p.openThemes()
	if got := p.text("theme-row-midnight"); !strings.Contains(got, "Midnight Blue") || !strings.Contains(got, "tester") {
		t.Fatalf("metadata not shown: %q", got)
	}
	p.setValue("set-theme", "light")
	p.waitJS(bg + ` === 'rgb(248, 250, 252)'`)
	p.setValue("set-theme", "midnight")
	p.waitJS(bg + ` === 'rgb(1, 2, 3)'`)
	p.eval(`document.documentElement.dataset.theme`, new(string))

	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=downloads-table] th') !== null`)
	p.waitJS(bg + ` === 'rgb(1, 2, 3)'`)

	p.openThemes()
	p.setValue("set-theme", "")
	p.waitJS(bg + ` === 'rgb(30, 31, 35)'`)
}

func TestThemeEditorImportEditDelete(t *testing.T) {
	p := newPage(t)
	p.openThemes()

	p.click("theme-template")
	p.waitJS(`document.querySelector('[data-testid=theme-css]').value.includes('--color-window')`)
	p.setValue("theme-id", "ocean")
	p.setValue("theme-css", "/* name: Ocean\n author: me\n description: Deep blue */\n:root { --color-window: rgb(0, 20, 40); } #toolbar { border-bottom: 3px solid rgb(255, 0, 0); }")
	p.click("theme-save-use")
	p.waitJS(`document.querySelector('[data-testid=theme-row-ocean]')`)
	p.waitJS(bg + ` === 'rgb(0, 20, 40)'`)
	p.waitJS(`getComputedStyle(document.getElementById('toolbar')).borderBottomWidth === '3px'`)
	if got := p.text("theme-row-ocean"); !strings.Contains(got, "Deep blue") {
		t.Fatal(got)
	}
	if s := p.svc.Settings(); s.Theme != "ocean" {
		t.Fatalf("%+v", s)
	}
	if _, err := os.Stat(filepath.Join(p.cfg, "themes", "ocean.css")); err != nil {
		t.Fatal(err)
	}

	p.setValue("theme-id", "bad")
	p.setValue("theme-css", "body { background: url(https://tracker.example/pixel.png); }")
	p.click("theme-save")
	p.waitJS(`document.querySelector('[data-testid=theme-error]').innerText.includes('internet')`)
	if _, err := os.Stat(filepath.Join(p.cfg, "themes", "bad.css")); err == nil {
		t.Fatal("invalid theme must not be stored")
	}

	p.setValue("theme-id", "light")
	p.setValue("theme-css", "a{}")
	p.click("theme-save")
	p.waitJS(`document.querySelector('[data-testid=theme-error]').innerText.includes('built-in')`)

	p.click("theme-edit-ocean")
	p.waitJS(`document.querySelector('[data-testid=theme-id]').value === 'ocean' && document.querySelector('[data-testid=theme-css]').value.includes('Deep blue')`)

	p.setValue("custom-css", ".tb { outline: 2px solid rgb(0, 255, 0); }")
	p.click("custom-save")
	p.waitJS(`getComputedStyle(document.querySelector('.tb')).outlineStyle === 'solid'`)
	p.waitJS(bg + ` === 'rgb(0, 20, 40)'`)

	p.click("theme-delete-ocean")
	p.waitJS(`!document.querySelector('[data-testid=theme-row-ocean]')`)
	p.waitJS(bg + ` === 'rgb(30, 31, 35)'`)
	if p.svc.Settings().Theme != "" {
		t.Fatal("deleting the active theme restores the default")
	}
}

func TestThemeFileUploadFillsTheEditor(t *testing.T) {
	p := newPage(t)
	p.openThemes()
	p.eval(`(() => {
		const input = document.querySelector('[data-testid=theme-file]');
		const dt = new DataTransfer();
		dt.items.add(new File([':root { --color-window: rgb(9, 9, 9); }'], 'from file.css', {type: 'text/css'}));
		input.files = dt.files;
		input.dispatchEvent(new Event('change', {bubbles: true}));
		return true })()`, nil)
	p.waitJS(`document.querySelector('[data-testid=theme-id]').value === 'from-file' && document.querySelector('[data-testid=theme-css]').value.includes('rgb(9, 9, 9)')`)
}

func TestContentSecurityPolicyBlocksRemoteStyles(t *testing.T) {
	p := newPage(t)
	var csp string
	p.eval(`document.querySelector('meta[http-equiv="Content-Security-Policy"]').content`, &csp)
	for _, want := range []string{"default-src 'self'", "img-src 'self' data: blob:", "connect-src 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %s: %s", want, csp)
		}
	}
	var loaded bool
	p.eval(`(async () => { const i = new Image(); i.src = 'http://127.0.0.1:1/x.png'; return await new Promise(r => { i.onload = () => r(true); i.onerror = () => r(false); }) })()`, &loaded)
	if loaded {
		t.Fatal("remote images must be blocked")
	}
}
