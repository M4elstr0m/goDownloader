package uitest

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"godownloader/updater"
)

func TestHostileFileNamesAreShownAsText(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/files/%3Cimg%20src=x%20onerror=window.__xss=1%3E%3Cb%3Eboom.bin"))
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 1`)
	p.waitJS(`document.querySelector('#panel-downloads tr.link .name').textContent.includes('boom')`)
	p.waitJS(`!window.__xss && !document.querySelector('#panel-downloads tr.link img[onerror]') && !document.querySelector('#panel-downloads tr.link b')`)
}

func TestNewVersionPopupOffersTheUpgrade(t *testing.T) {
	p := newPage(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "godl"), []byte("old"), 0o755)
	gh := newFakeRelease(t, updateArchive())
	p.svc.SetUpdater(&updater.Client{HTTP: http.DefaultClient, Repo: "owner/name", API: gh.URL, Version: "v0.1.0", OS: runtime.GOOS, Arch: runtime.GOARCH, Dir: dir})
	p.svc.RefreshUpdate(context.Background())
	if got := p.svc.PendingUpdate(); !got.Available || got.Latest != "v9.9.9" {
		t.Fatalf("%+v", got)
	}

	p.waitJS(`document.querySelector('[data-testid=update-dialog]').open`)
	p.waitJS(`document.querySelector('[data-testid=update-status]').innerText.includes('v9.9.9 is available')`)
	p.waitJS(`document.querySelector('[data-testid=update-close]').innerText === 'Later'`)
	p.click("update-close")
	p.waitJS(`!document.querySelector('[data-testid=update-dialog]').open`)
	p.run(chromedp.Sleep(1500 * time.Millisecond))
	var open bool
	p.eval(`document.querySelector('[data-testid=update-dialog]').open`, &open)
	if open {
		t.Fatal("the popup must not come back in the same session after Later")
	}

	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=update-dialog]').open`)
	p.click("update-apply")
	p.waitJS(`document.querySelector('[data-testid=update-status]').innerText.includes('Restart')`)
	if b, _ := os.ReadFile(filepath.Join(dir, "godl")); string(b) != "new-version" {
		t.Fatalf("installed binary: %q", b)
	}
}
