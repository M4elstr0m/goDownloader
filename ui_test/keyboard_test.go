package uitest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func TestEnterConfirmsAPasswordPromptInsteadOfTypingANewLine(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/files/key.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.menuAt("grabber", "#panel-grabber tr.link")
	p.click("ctx-encrypt")
	p.click("ctx-encrypt-file")
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open`)
	p.run(chromedp.SendKeys(`[data-testid=prompt-input]`, "a long password"+kb.Enter))
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open && document.querySelector('[data-testid=prompt-input]').value === ''`)
	p.run(chromedp.SendKeys(`[data-testid=prompt-input]`, "a long password"+kb.Enter))
	p.waitJS(`[...window.__godl.store.links.values()][0].encrypt === 'file'`)
}

func TestEnterSubmitsTheAddDialogWithCtrlAndArrowsMoveTheSelection(t *testing.T) {
	p := newPage(t)
	p.addLinks(strings.Join([]string{p.fileURL("/files/a.bin"), p.fileURL("/files/b.bin"), p.fileURL("/files/c.bin")}, "\n"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 3`)
	p.eval(`document.activeElement.blur(); true`, nil)
	press := func(key string, shift bool) {
		p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: '`+key+`', shiftKey: `+map[bool]string{true: "true", false: "false"}[shift]+`, bubbles: true})); true`, nil)
	}
	press("ArrowDown", false)
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link.selected').length === 1`)
	press("ArrowDown", false)
	press("ArrowDown", true)
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link.selected').length === 2`)
	press("Home", false)
	p.waitJS(`document.querySelector('#panel-grabber tr.link.selected').dataset.id === document.querySelector('#panel-grabber tr.link').dataset.id`)
	press("End", false)
	p.waitJS(`document.querySelector('#panel-grabber tr.link.selected').dataset.id === [...document.querySelectorAll('#panel-grabber tr.link')].pop().dataset.id`)

	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'l', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
	p.setValue("add-text", p.fileURL("/files/d.bin"))
	p.run(chromedp.Focus(`[data-testid=add-text]`), chromedp.KeyEvent(kb.Enter, chromedp.KeyModifiers(chromedp.ModifierCtrl)))
	p.waitJS(`!document.querySelector('[data-testid=add-dialog]').open && document.querySelectorAll('#panel-grabber tr.link').length === 4`)
}

func TestToolsMenuEncryptsAndDecryptsAnyFile(t *testing.T) {
	p := newPage(t)
	p.svc.SetDesktop(true)
	p.svc.ExposeDesktopOnlyForTests()
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`window.__godl.store.caps.hooks === true`)
	plain := filepath.Join(p.dl, "holiday.mp4")
	os.WriteFile(plain, []byte("a video"), 0o644)

	p.click("menu-title-Tools")
	p.click("menu-Tools-Encrypt-a-File-or-Folder-")
	p.waitJS(`document.querySelector('[data-testid=vault-dialog]').open`)
	p.setValue("vault-path", plain)
	p.setValue("vault-pass", "short")
	p.setValue("vault-pass2", "short")
	p.click("vault-ok")
	p.waitJS(`document.querySelector('[data-testid=vault-error]').innerText.includes('8 characters')`)
	p.setValue("vault-pass", "a long password")
	p.setValue("vault-pass2", "a long password")
	p.run(chromedp.Focus(`[data-testid=vault-pass2]`), chromedp.KeyEvent(kb.Enter))
	p.waitJS(`document.querySelector('[data-testid=vault-result]').innerText.includes('.age')`)
	var enc string
	entries, _ := os.ReadDir(p.dl)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".age") {
			enc = filepath.Join(p.dl, e.Name())
		}
	}
	if enc == "" || strings.Contains(enc, "holiday") {
		t.Fatalf("a random name was expected: %v", entries)
	}
	os.Remove(plain)
	p.click("vault-cancel")

	p.click("menu-title-Tools")
	p.click("menu-Tools-Decrypt-a-File-")
	p.waitJS(`document.querySelector('[data-testid=vault-dialog]').open && document.querySelector('#vaultAgainRow').hidden`)
	var rows []float64
	p.eval(`['#vaultAgainRow', '#vaultDeleteRow'].map((s) => document.querySelector(s).getBoundingClientRect().height)`, &rows)
	if rows[0] != 0 || rows[1] != 0 {
		t.Fatalf("decrypting asks for the password once: the second password row must not be visible: %v", rows)
	}
	p.setValue("vault-path", enc)
	p.setValue("vault-pass", "a long password")
	p.click("vault-ok")
	p.waitJS(`document.querySelector('[data-testid=vault-result]').innerText.includes('holiday.mp4')`)
	var look struct {
		Colour string  `json:"c"`
		Size   float64 `json:"s"`
		Toast  bool    `json:"t"`
	}
	p.eval(`({c: getComputedStyle(document.querySelector('[data-testid=vault-result]')).color, s: parseFloat(getComputedStyle(document.querySelector('[data-testid=vault-result]')).fontSize), t: !!document.querySelector('dialog[open] [data-testid=toast-ok]')})`, &look)
	if look.Size < 16 || !look.Toast || look.Colour == "" {
		t.Fatalf("a success must be big, green and announced by a toast: %+v", look)
	}
	var normal string
	p.eval(`getComputedStyle(document.querySelector('[data-testid=vault-dialog] h2')).color`, &normal)
	if normal == look.Colour {
		t.Fatalf("the success text must not have the colour of normal text: %s", look.Colour)
	}
	if b, _ := os.ReadFile(plain); string(b) != "a video" {
		t.Fatalf("the original name and content must come back: %q", b)
	}
}

func TestAddLinksWindowIsFilledFromTheClipboard(t *testing.T) {
	p := newPage(t)
	p.svc.SetDesktop(true)
	p.svc.ExposeDesktopOnlyForTests()
	p.svc.SetClipboardReader(func() (string, bool) { return "look at this https://files.example/big.iso and that", true })
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`window.__godl.store.caps.hooks === true`)
	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'l', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open && document.querySelector('[data-testid=add-text]').value === 'https://files.example/big.iso'`)
	p.setValue("add-text", "")
	p.click("add-cancel")
	p.svc.SetClipboardReader(func() (string, bool) { return "no links in here", true })
	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'l', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
	p.run(chromedp.Sleep(300 * 1000 * 1000))
	var v string
	p.eval(`document.querySelector('[data-testid=add-text]').value`, &v)
	if v != "" {
		t.Fatalf("nothing must be pasted when the clipboard has no link: %q", v)
	}
}
