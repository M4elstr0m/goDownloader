package uitest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (p *page) fillPrompt(value string) {
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open`)
	p.setValue("prompt-input", value)
	p.click("prompt-ok")
}

func TestEncryptBeforeDownloadingThenDecryptFromTheMenu(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/files/secret.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.menuAt("grabber", "#panel-grabber tr.link")
	p.click("ctx-encrypt")
	p.click("ctx-encrypt-file")
	p.waitJS(`document.querySelector('[data-testid=prompt-input]').classList.contains('secret')`)
	p.fillPrompt("a long password")
	p.fillPrompt("a long password")
	p.waitJS(`[...window.__godl.store.links.values()][0].encrypt === 'file'`)
	p.menuAt("grabber", "#panel-grabber tr.link")
	p.click("ctx-start-grabbed")
	p.waitJS(`document.querySelector('#panel-downloads tr.link td[data-col=status]')?.innerText === 'Finished (encrypted)'`)
	entries, _ := os.ReadDir(p.dl)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 1 || !strings.HasSuffix(names[0], ".age") || strings.Contains(names[0], "secret") {
		t.Fatalf("only the encrypted file may remain: %v", names)
	}

	p.menuAt("downloads", "#panel-downloads tr.link")
	p.waitJS(`!document.querySelector('[data-testid=ctx-encrypt]') && !!document.querySelector('[data-testid=ctx-decrypt]')`)
	p.click("ctx-decrypt")
	p.fillPrompt("a long password")
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open && document.querySelector('[data-testid=prompt-input]').value.includes('secret.bin')`)
	p.click("prompt-ok")
	if _, err := os.Stat(filepath.Join(p.dl, "secret.bin")); err != nil {
		t.Fatal("the decrypted file is missing:", err)
	}
}
