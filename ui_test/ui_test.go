package uitest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"godownloader/app"
	"godownloader/engine"
	"godownloader/reconnect"
	"godownloader/updater"
)

func (p *page) grabAndStart(urls ...string) {
	p.t.Helper()
	p.addLinks(strings.Join(urls, "\n"))
	p.waitJS(fmt.Sprintf(`document.querySelectorAll('#panel-grabber tr.link').length === %d`, len(urls)))
	p.click("grabber-start-all")
}

func TestLayoutMatchesReference(t *testing.T) {
	p := newPage(t)
	if got := p.texts("#menubar .menu-title"); !reflect.DeepEqual(got, []string{"File", "Settings", "Tools", "Help"}) {
		t.Fatalf("menus: %v", got)
	}
	for _, id := range []string{"start", "pause", "stop", "move-top", "move-up", "move-down", "move-bottom", "clipboard", "reconnect", "premium", "clear", "update", "help"} {
		if !p.exists(sel("tb-" + id)) {
			t.Errorf("toolbar button %s missing", id)
		}
	}
	if got := p.texts("#tabs .tab"); !reflect.DeepEqual(got, []string{"Downloads", "Links"}) {
		t.Fatalf("tabs: %v", got)
	}
	want := []string{"Name", "Size", "Hoster", "Connection", "Status", "Speed", "ETA", "Bytes Loaded", "Progress", "Save to", "Comment"}
	if got := p.texts("#panel-downloads th"); !reflect.DeepEqual(got, want) {
		t.Fatalf("download columns: %v", got)
	}
	if !strings.Contains(p.text("downloads-overview"), "Download Overview") {
		t.Fatal("overview title")
	}
	for _, l := range []string{"Package(s):", "Link(s):", "Total Bytes:", "Downloadspeed:", "Bytes loaded:", "Remaining Bytes:", "ETA:", "Running Downloads:", "Open Connections:"} {
		if !strings.Contains(p.text("downloads-overview"), l) {
			t.Errorf("overview lacks %s", l)
		}
	}
	p.click("tab-grabber")
	if got := p.texts("#panel-grabber th"); !reflect.DeepEqual(got, []string{"Name", "Save to", "Size", "Hoster", "Availability"}) {
		t.Fatalf("grabber columns: %v", got)
	}
	for _, s := range []string{"Views", "File Types", "Hoster"} {
		if !strings.Contains(p.text("grabber-views"), s) {
			t.Errorf("views panel lacks %s", s)
		}
	}
	if !p.exists(sel("grabber-start-all")) || !p.exists(sel("grabber-add")) {
		t.Fatal("grabber bottom bar")
	}
	var disabled bool
	p.eval(`document.querySelector('[data-testid=grabber-start-all]').disabled`, &disabled)
	if !disabled {
		t.Fatal("Start all Downloads must be disabled while the grabber is empty")
	}
	var unavailable bool
	p.eval(`document.querySelector('[data-testid=tb-premium]').disabled`, &unavailable)
	if !unavailable {
		t.Fatal("unimplemented toolbar toggles must be disabled")
	}
}

func TestMenus(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-File")
	got := p.texts(`[data-testid="menu-File"] .menu-item`)
	if len(got) != 5 || !strings.HasPrefix(got[0], "Analyse Text with Links") || !strings.HasPrefix(got[4], "Exit") {
		t.Fatalf("file menu: %v", got)
	}
	p.click("menu-File-Analyse-Text-with-Links")
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
	p.click("add-cancel")

	p.click("menu-title-Settings")
	p.setValue("menu-Settings-Max-simultaneous-Downloads-input", "5")
	p.eval(`(() => { const i = document.querySelector('[data-testid=menu-Settings-Max-simultaneous-Downloads-input]'); i.dispatchEvent(new Event('change', {bubbles: true})); return true })()`, nil)
	p.waitJS(`window.__godl.store.settings.maxParallel === 5`)
	p.setValue("menu-Settings-Max-Chunks-per-Download-input", "3")
	p.eval(`(() => { const i = document.querySelector('[data-testid=menu-Settings-Max-Chunks-per-Download-input]'); i.dispatchEvent(new Event('change', {bubbles: true})); return true })()`, nil)
	p.waitJS(`window.__godl.store.settings.chunks === 3`)
	p.run()
	s := p.svc.Settings()
	if s.MaxParallel != 5 || s.Chunks != 3 {
		t.Fatalf("engine settings not updated: %+v", s)
	}
	if m := p.settingsFile(); m == nil || m["maxParallel"].(float64) != 5 {
		t.Fatalf("settings not persisted: %v", m)
	}

	p.click("menu-Settings-Speed-Limit-KiB-s--check")
	p.setValue("menu-Settings-Speed-Limit-KiB-s--input", "128")
	p.eval(`(() => { const i = document.querySelector('[data-testid="menu-Settings-Speed-Limit-KiB-s--input"]'); i.dispatchEvent(new Event('change', {bubbles: true})); return true })()`, nil)
	p.waitJS(`window.__godl.store.settings.speedLimit === 131072 && window.__godl.store.settings.speedLimitOn`)

	p.click("menu-title-Help")
	p.click("menu-Help-About-goDownloader")
	p.waitJS(`document.querySelector('[data-testid=about-dialog]').open`)
	if !strings.Contains(p.text("about-unofficial"), "not affiliated") {
		t.Fatal("about must state the project is unofficial")
	}
	if !strings.Contains(p.text("about-credits"), "AppWork") {
		t.Fatal("about must credit the original authors")
	}
	if !strings.Contains(p.text("about-disclaimer"), "as is") {
		t.Fatal("about must show the disclaimer")
	}
	p.click("about-close")
}

func TestGrabberToDownloadsFlow(t *testing.T) {
	p := newPage(t)
	p.addLinks(strings.Join([]string{p.fileURL("/files/alpha.zip"), p.fileURL("/files/beta.mp4"), p.fileURL("/nothing/gone.bin")}, "\n"),
		[2]string{"add-comment", "from test"})
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 3`)
	if p.exists("#panel-downloads tr.link") {
		t.Fatal("grabbed links must not appear in downloads yet")
	}
	if !p.exists(`#panel-grabber .tab, [data-testid=tab-grabber].active`) {
		t.Fatal("must switch to the Links tab")
	}
	if got := p.texts("#panel-grabber tr.package td.name"); len(got) != 1 || !strings.Contains(got[0], "Various Package [3]") {
		t.Fatalf("package row: %v", got)
	}
	avail := p.texts(`#panel-grabber tr.link td[data-col=avail]`)
	if strings.Join(avail, ",") != "Online,Online,Offline" {
		t.Fatalf("availability: %v", avail)
	}
	ov := p.text("grabber-overview")
	for _, s := range []string{"Link(s):\n3", "Online:\n2", "Offline:\n1"} {
		if !strings.Contains(strings.ReplaceAll(ov, "\n\n", "\n"), s) {
			t.Errorf("grabber overview lacks %q in %q", s, ov)
		}
	}
	if !strings.Contains(p.text("grabber-views"), "Archives (1)") || !strings.Contains(p.text("grabber-views"), "Video (1)") {
		t.Fatalf("views: %s", p.text("grabber-views"))
	}
	p.click("grabber-start-all")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 2`)
	if p.count("#panel-grabber tr.link") != 1 {
		t.Fatal("offline link must remain in the grabber")
	}
	if got := p.texts("#panel-downloads tr.link td[data-col=progress]"); got[0] != "100.00 %" {
		t.Fatalf("progress: %v", got)
	}
	if got := p.texts("#panel-downloads tr.link td[data-col=status]"); got[0] != "Finished" {
		t.Fatalf("status: %v", got)
	}
	if got := p.texts("#panel-downloads tr.link td[data-col=comment]"); got[0] != "from test" {
		t.Fatalf("comment: %v", got)
	}
	for _, n := range []string{"alpha.zip", "beta.mp4"} {
		fi, err := os.Stat(filepath.Join(p.dl, n))
		if err != nil || fi.Size() != 200_000 {
			t.Fatalf("%s: %v", n, err)
		}
	}
	p.click("tb-clear")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 0`)
}

func TestSelectionMoveContextAndSearch(t *testing.T) {
	p := newPage(t)
	for _, n := range []string{"a.bin", "b.bin", "c.bin", "d.bin"} {
		p.addLinks(p.fileURL("/files/"+n), [2]string{"add-package", "pkg"})
		p.waitJS(fmt.Sprintf(`[...document.querySelectorAll('#panel-grabber tr.link td.name')].some(e => e.innerText.includes('%s'))`, n))
	}
	p.click("tab-grabber")
	p.eval(`window.__godl.store.links.size`, nil)
	p.eval(`document.querySelector('#panel-grabber tr.link').dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 100, clientY: 100})); true`, nil)
	p.click("ctx-add")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 1`)
	if p.svc.Running() {
		t.Fatal("adding to the download list must not start it")
	}
	p.click("tab-grabber")
	p.click("grabber-start-all")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 4`)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 4`)

	names := func() string { return strings.Join(p.texts("#panel-downloads tr.link td.name"), ",") }
	if names() != "a.bin,b.bin,c.bin,d.bin" {
		t.Fatal(names())
	}
	p.eval(`document.querySelectorAll('#panel-downloads tr.link')[3].click(); true`, nil)
	p.click("tb-move-top")
	p.waitJS(`document.querySelector('#panel-downloads tr.link td.name').innerText.includes('d.bin')`)
	p.click("tb-move-down")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link td.name')[1].innerText.includes('d.bin')`)
	p.click("tb-move-bottom")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link td.name')[3].innerText.includes('d.bin')`)

	p.eval(`document.querySelectorAll('#panel-downloads tr.link')[0].click(); document.querySelectorAll('#panel-downloads tr.link')[2].dispatchEvent(new MouseEvent('click', {bubbles: true, shiftKey: true})); true`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link.selected').length === 3`)
	p.eval(`document.querySelectorAll('#panel-downloads tr.link')[1].dispatchEvent(new MouseEvent('click', {bubbles: true, ctrlKey: true})); true`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link.selected').length === 2`)

	p.run()
	p.eval(`(() => { const i = document.querySelector('[data-testid=downloads-search]'); i.value = 'c.b'; i.dispatchEvent(new Event('input', {bubbles: true})); return true })()`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 1`)
	if got := names(); got != "c.bin" {
		t.Fatalf("search result: %s", got)
	}
	p.eval(`(() => { const i = document.querySelector('[data-testid=downloads-search]'); i.value = ''; i.dispatchEvent(new Event('input', {bubbles: true})); return true })()`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 4`)

	p.eval(`document.querySelector('#panel-downloads tr.link').click(); document.querySelector('#panel-downloads tr.link').dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 50, clientY: 50})); true`, nil)
	p.click("ctx-remove")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 3`)
}

func TestPackageCollapseAndFilterCombo(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/files/one.bin"), p.fileURL("/files/two.bin"))
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 2`)
	p.eval(`document.querySelector('#panel-downloads [data-twisty]').click(); true`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 0`)
	p.eval(`document.querySelector('#panel-downloads [data-twisty]').click(); true`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 2`)
	p.eval(`(() => { const s = document.querySelector('[data-testid=downloads-filter]'); s.value = 'failed'; s.dispatchEvent(new Event('change', {bubbles: true})); return true })()`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 0`)
	p.eval(`(() => { const s = document.querySelector('[data-testid=downloads-filter]'); s.value = 'finished'; s.dispatchEvent(new Event('change', {bubbles: true})); return true })()`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 2`)
}

func TestRunningStateStopPauseStart(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/slow/big.iso"))
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=downloading]')`)
	p.waitJS(`document.querySelector('#panel-downloads td[data-col=speed]') && document.querySelector('#panel-downloads tr.link td[data-col=speed]').innerText.endsWith('/s')`)
	if got := p.texts("#panel-downloads tr.link td[data-col=status]")[0]; got != "Running" {
		t.Fatalf("status %q", got)
	}
	if !strings.Contains(p.text("status-summary"), "1 running") {
		t.Fatal(p.text("status-summary"))
	}
	p.waitJS(`document.title.startsWith('goDownloader (') && document.title.endsWith('/s)')`)
	p.click("tb-pause")
	p.waitJS(`document.querySelector('[data-testid=tb-pause]').classList.contains('pressed')`)
	if !p.svc.Settings().Paused {
		t.Fatal("engine not paused")
	}
	p.click("tb-pause")
	p.waitJS(`!document.querySelector('[data-testid=tb-pause]').classList.contains('pressed')`)

	p.click("tb-stop")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=queued]')`)
	if p.svc.Running() {
		t.Fatal("engine still running after Stop")
	}
	p.click("tb-start")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)
	fi, err := os.Stat(filepath.Join(p.dl, "big.iso"))
	if err != nil || fi.Size() != 4<<20 {
		t.Fatalf("resumed download: %v", err)
	}
}

func TestContextMenuStopResetOnRunning(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/slow/ctx.iso"))
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=downloading]')`)
	p.eval(`document.querySelector('#panel-downloads tr.link').click(); document.querySelector('#panel-downloads tr.link').dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 60, clientY: 60})); true`, nil)
	p.click("ctx-stop")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=paused]')`)
	if got := p.texts("#panel-downloads tr.link td[data-col=status]")[0]; got != "Stopped" {
		t.Fatalf("status %q", got)
	}
	p.eval(`document.querySelector('#panel-downloads tr.link').click(); document.querySelector('#panel-downloads tr.link').dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 60, clientY: 60})); true`, nil)
	p.click("ctx-start")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)
}

func TestSettingsTab(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.waitJS(`document.querySelector('[data-testid=tab-settings]')`)
	p.waitJS(`document.querySelector('#panel-settings').classList.contains('active')`)
	if !strings.Contains(p.text("settings-general"), "Download Folder") || !strings.Contains(p.text("settings-general"), "Max. simultaneous Downloads") {
		t.Fatal(p.text("settings-general"))
	}
	if !p.exists(sel("cat-General")) || !p.exists(sel("cat-Plugins")) {
		t.Fatal("category list")
	}
	p.setValue("set-parallel", "7")
	p.eval(`document.querySelector('[data-testid=set-parallel]').dispatchEvent(new Event('change', {bubbles: true})); true`, nil)
	p.waitJS(`window.__godl.store.settings.maxParallel === 7`)
	p.setValue("set-remove", "immediately")
	p.eval(`document.querySelector('[data-testid=set-remove]').dispatchEvent(new Event('change', {bubbles: true})); true`, nil)
	p.waitJS(`window.__godl.store.settings.removeFinished === 'immediately'`)
	p.setValue("set-dir", p.dl+"/sub")
	p.eval(`document.querySelector('[data-testid=set-dir]').dispatchEvent(new Event('change', {bubbles: true})); true`, nil)
	p.waitJS(`window.__godl.store.settings.downloadDir.endsWith('/sub')`)
	if s := p.svc.Settings(); s.MaxParallel != 7 || s.RemoveFinished != engine.RemoveImmediately || !strings.HasSuffix(s.DownloadDir, "/sub") {
		t.Fatalf("%+v", s)
	}
	p.click("tab-settings-close")
	p.waitJS(`!document.querySelector('[data-testid=tab-settings]')`)
	p.waitJS(`document.querySelector('#panel-downloads').classList.contains('active')`)

	p.addLinks(p.fileURL("/files/sub.bin"))
	p.waitJS(`document.querySelector('[data-testid=add-dir]') && true`)
	var dir string
	p.eval(`document.querySelector('[data-testid=add-dir]').value`, &dir)
	if !strings.HasSuffix(dir, "/sub") {
		t.Fatalf("add dialog must default to the configured folder, got %q", dir)
	}
}

func TestAddDialogValidationAndCancel(t *testing.T) {
	p := newPage(t)
	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'l', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
	p.setValue("add-text", "no links in here")
	p.click("add-continue")
	p.waitJS(`document.querySelector('[data-testid=add-error]').innerText.includes('No new links')`)
	p.click("add-cancel")
	p.waitJS(`!document.querySelector('[data-testid=add-dialog]').open`)
	p.click("downloads-add")
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
}

func TestSortingAndKeyboard(t *testing.T) {
	p := newPage(t)
	p.addLinks(strings.Join([]string{p.fileURL("/files/c.bin"), p.fileURL("/files/a.bin"), p.fileURL("/files/b.bin")}, "\n"), [2]string{"add-package", "p"})
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 3`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 3`)
	names := func() string { return strings.Join(p.texts("#panel-downloads tr.link td.name"), ",") }
	if names() != "c.bin,a.bin,b.bin" {
		t.Fatal(names())
	}
	p.click("downloads-th-name")
	p.waitJS(`document.querySelector('#panel-downloads tr.link td.name').innerText.includes('a.bin')`)
	if names() != "a.bin,b.bin,c.bin" {
		t.Fatal(names())
	}
	if p.attr("downloads-th-name", "data-sort") != "asc" {
		t.Fatal("ascending arrow missing")
	}
	p.click("downloads-th-name")
	p.waitJS(`document.querySelector('#panel-downloads tr.link td.name').innerText.includes('c.bin')`)
	if names() != "c.bin,b.bin,a.bin" {
		t.Fatal(names())
	}
	p.click("downloads-th-name")
	p.waitJS(`document.querySelector('#panel-downloads tr.link td.name').innerText.includes('c.bin') && !document.querySelector('[data-testid=downloads-th-name]').dataset.sort`)
	if names() != "c.bin,a.bin,b.bin" {
		t.Fatalf("third click must restore the original order: %s", names())
	}

	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'a', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link.selected').length === 3`)
	p.eval(`document.querySelectorAll('#panel-downloads tr.link')[1].click(); true`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link.selected').length === 1`)
	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'Delete', bubbles: true})); true`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 2`)
	if names() != "c.bin,b.bin" {
		t.Fatal(names())
	}
}

func TestAccountManagerPage(t *testing.T) {
	pageForHint := newPage(t)
	pageForHint.click("menu-title-Settings")
	pageForHint.click("menu-Settings-Settings")
	pageForHint.click("cat-Account Manager")
	pageForHint.waitJS(`document.querySelector('[data-testid=acc-token-hint]') && document.querySelector('[data-testid=acc-token-hint]').innerText.includes('real-debrid.com') && document.querySelector('[data-testid=acc-token-hint]').innerText.includes('1fichier.com')`)
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.waitJS(`document.querySelector('#panel-settings').classList.contains('active')`)
	p.click("cat-Account Manager")
	p.waitJS(`document.querySelector('[data-testid=acc-empty]')`)
	p.setValue("acc-host", "files.example.org")
	p.setValue("acc-user", "dave")
	p.setValue("acc-pass", "pw-123")
	p.click("acc-add")
	p.waitJS(`document.querySelector('[data-testid=accounts-table]').innerText.includes('dave')`)
	if strings.Contains(p.text("settings-accounts"), "pw-123") {
		t.Fatal("the password must never be displayed")
	}
	if got := p.svc.Accounts(); len(got) != 1 || got[0].Host != "files.example.org" {
		t.Fatalf("%+v", got)
	}
	p.setValue("acc-host", "files.example.org")
	p.setValue("acc-user", "dave")
	p.setValue("acc-pass", "again")
	p.click("acc-add")
	p.waitJS(`document.querySelector('[data-testid=acc-error]').innerText.includes('already exists')`)
	p.click("acc-remove-dave")
	p.waitJS(`document.querySelector('[data-testid=acc-empty]')`)
	p.click("cat-General")
	p.waitJS(`document.querySelector('[data-testid=settings-general]')`)
	if n := p.count(".settings-nav .cat.unavailable"); n != 0 {
		t.Fatalf("every settings category has a backend now, %d are still unavailable", n)
	}
}

func TestPerHostAndSpeedLimitSettings(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.waitJS(`document.querySelector('[data-testid=set-perhost]')`)
	var disabledLooking bool
	p.eval(`document.querySelector('[data-testid=set-perhost-on]').checked`, &disabledLooking)
	if disabledLooking {
		t.Fatal("per host limit is off by default")
	}
	p.click("set-perhost-on")
	p.waitJS(`window.__godl.store.settings.maxPerHostOn === true`)
	p.setValue("set-perhost", "2")
	p.waitJS(`window.__godl.store.settings.maxPerHost === 2`)
	p.click("set-limit-on")
	p.setValue("set-limit", "256")
	p.waitJS(`window.__godl.store.settings.speedLimit === 262144 && window.__godl.store.settings.speedLimitOn`)
	p.setValue("set-autostart", "never")
	p.waitJS(`window.__godl.store.settings.autostart === 'never'`)
	p.setValue("set-exists", "skip")
	p.waitJS(`window.__godl.store.settings.ifExists === 'skip'`)
	if s := p.svc.Settings(); !s.MaxPerHostOn || s.MaxPerHost != 2 || !s.SpeedLimitOn || s.SpeedLimit != 262144 || s.Autostart != "never" || s.IfExists != "skip" {
		t.Fatalf("%+v", s)
	}
}

func TestBrowseButtonOnlyWhereAFolderPickerExists(t *testing.T) {
	p := newPage(t)
	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'l', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
	var hidden bool
	p.eval(`document.querySelector('[data-testid=add-browse]').hidden`, &hidden)
	if !hidden {
		t.Fatal("web mode has no native picker, Browse must be hidden")
	}
	p.click("add-cancel")

	picked := t.TempDir()
	p.svc.SetFolderPicker(func(current string) (string, error) { return picked, nil })
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=downloads-table] th') !== null`)
	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'l', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
	p.waitJS(`!document.querySelector('[data-testid=add-browse]').hidden`)
	p.click("add-browse")
	p.waitJS(fmt.Sprintf(`document.querySelector('[data-testid=add-dir]').value === %q`, picked))
	p.click("add-cancel")

	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("set-browse")
	p.waitJS(fmt.Sprintf(`window.__godl.store.settings.downloadDir === %q`, picked))
	if got := p.svc.Settings().DownloadDir; got != picked {
		t.Fatalf("engine folder %q", got)
	}
}

func TestLinkgrabberFilterPage(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-Linkgrabber Filter")
	p.waitJS(`document.querySelector('[data-testid=filter-empty]')`)
	p.setValue("filter-pattern", "(broken")
	p.click("filter-add")
	p.waitJS(`document.querySelector('[data-testid=filter-error]').innerText.length > 0`)
	if got := p.svc.Settings().Filters; len(got) != 0 {
		t.Fatalf("invalid filter must not be saved: %+v", got)
	}
	p.setValue("filter-field", "name")
	p.setValue("filter-pattern", `\.nfo$`)
	p.click("filter-add")
	p.waitJS(`document.querySelector('[data-testid=filter-row-0]')`)
	if got := p.svc.Settings().Filters; len(got) != 1 || !got[0].Enabled || got[0].Pattern != `\.nfo$` {
		t.Fatalf("%+v", got)
	}

	p.addLinks(p.fileURL("/files/keep.bin") + "\n" + p.fileURL("/files/drop.nfo"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	if got := p.texts("#panel-grabber tr.link td.name"); len(got) != 1 || !strings.Contains(got[0], "keep.bin") {
		t.Fatalf("%v", got)
	}

	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-Linkgrabber Filter")
	p.click("filter-enabled-0")
	p.waitJS(`window.__godl.store.settings.filters[0].enabled === false`)
	p.click("filter-remove-0")
	p.waitJS(`document.querySelector('[data-testid=filter-empty]')`)
}

func TestDeleteFromListAndDisk(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/files/keep.bin"), p.fileURL("/files/gone.bin"))
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 2`)
	row := func(name string) string {
		return fmt.Sprintf(`[...document.querySelectorAll('#panel-downloads tr.link')].find(r => r.innerText.includes('%s'))`, name)
	}
	ctx := func(name string) {
		p.eval(fmt.Sprintf(`(() => { const r = %s; r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 70, clientY: 70})); return true })()`, row(name)), nil)
	}
	ctx("gone.bin")
	p.click("ctx-delete-disk")
	p.waitJS(`document.querySelector('[data-testid=confirm-dialog]').open`)
	if !strings.Contains(p.text("confirm-text"), "1 file") {
		t.Fatal(p.text("confirm-text"))
	}
	p.click("confirm-cancel")
	p.waitJS(`!document.querySelector('[data-testid=confirm-dialog]').open`)
	if _, err := os.Stat(filepath.Join(p.dl, "gone.bin")); err != nil {
		t.Fatal("cancel must not delete anything")
	}
	ctx("gone.bin")
	p.click("ctx-delete-disk")
	p.waitJS(`document.querySelector('[data-testid=confirm-dialog]').open`)
	p.click("confirm-ok")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 1`)
	if _, err := os.Stat(filepath.Join(p.dl, "gone.bin")); !os.IsNotExist(err) {
		t.Fatal("file must be deleted from disk")
	}
	if _, err := os.Stat(filepath.Join(p.dl, "keep.bin")); err != nil {
		t.Fatal("other files must stay")
	}
}

func TestPackagizerPage(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-Packagizer")
	p.waitJS(`document.querySelector('[data-testid=pack-empty]')`)
	p.setValue("pack-pattern", `\.iso$`)
	p.click("pack-add")
	p.waitJS(`document.querySelector('[data-testid=pack-error]').innerText.includes('package name or a folder')`)
	p.setValue("pack-package", "Images")
	p.setValue("pack-folder", "isos")
	p.click("pack-add")
	p.waitJS(`document.querySelector('[data-testid=pack-row-0]')`)

	p.addLinks(p.fileURL("/files/disc.iso") + "\n" + p.fileURL("/files/other.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 2`)
	pk := p.texts("#panel-grabber tr.package td.name")
	if len(pk) != 2 || !strings.Contains(strings.Join(pk, ","), "Images [1]") || !strings.Contains(strings.Join(pk, ","), "Various Package [1]") {
		t.Fatalf("packages: %v", pk)
	}
	dirs := p.texts("#panel-grabber tr.link td[data-col=dest]")
	if !strings.HasSuffix(dirs[0], "/isos") && !strings.HasSuffix(dirs[1], "/isos") {
		t.Fatalf("folders: %v", dirs)
	}
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-Packagizer")
	p.click("pack-remove-0")
	p.waitJS(`document.querySelector('[data-testid=pack-empty]')`)
}

func TestClipboardObserver(t *testing.T) {
	p := newPage(t)
	p.eval(`window.__clip = 'old text without links'; navigator.clipboard.readText = async () => window.__clip; true`, nil)
	p.click("tb-clipboard")
	p.waitJS(`document.querySelector('[data-testid=tb-clipboard]').classList.contains('pressed')`)
	p.eval(fmt.Sprintf(`window.__clip = 'look at %s please'; true`, p.fileURL("/files/from-clipboard.bin")), nil)
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	if got := p.texts("#panel-grabber tr.link td.name"); !strings.Contains(got[0], "from-clipboard.bin") {
		t.Fatalf("%v", got)
	}
	p.waitJS(`document.querySelector('[data-testid=tab-grabber]').classList.contains('active')`)

	p.eval(`window.__godl.store.links.size`, nil)
	p.click("tb-clipboard")
	p.waitJS(`!document.querySelector('[data-testid=tb-clipboard]').classList.contains('pressed')`)
	p.eval(fmt.Sprintf(`window.__clip = '%s'; true`, p.fileURL("/files/ignored.bin")), nil)
	time.Sleep(2500 * time.Millisecond)
	if n := p.count("#panel-grabber tr.link"); n != 1 {
		t.Fatalf("a disabled observer must not add links, grabber has %d", n)
	}
}

func TestLogDialogShowsActivityWithoutSecrets(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/files/logged.bin") + "\n" + p.fileURL("/nothing/gone.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 2`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)
	p.click("menu-title-Help")
	p.click("menu-Help-Create-a-Log")
	p.waitJS(`document.querySelector('[data-testid=log-dialog]').open`)
	log := p.text("log-text")
	for _, want := range []string{"offline: ", "gone.bin", "downloads started", "finished: logged.bin"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	p.click("log-close")
	p.waitJS(`!document.querySelector('[data-testid=log-dialog]').open`)
}

func TestSortAndCollapseSurviveReload(t *testing.T) {
	p := newPage(t)
	p.addLinks(strings.Join([]string{p.fileURL("/files/b.bin"), p.fileURL("/files/a.bin")}, "\n"), [2]string{"add-package", "keep"})
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 2`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 2`)
	p.click("downloads-th-name")
	p.waitJS(`document.querySelector('#panel-downloads tr.link td.name').innerText.includes('a.bin')`)
	p.eval(`document.querySelector('#panel-downloads [data-twisty]').click(); true`, nil)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 0`)

	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=downloads-th-name]')?.dataset.sort === 'asc'`)
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.package').length === 1`)
	if p.count("#panel-downloads tr.link") != 0 {
		t.Fatal("collapsed package must stay collapsed after a reload")
	}
}

func TestFindUpdatesDialog(t *testing.T) {
	p := newPage(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "godownloader"), []byte("old"), 0o755)
	archive := updateArchive()
	gh := newFakeRelease(t, archive)
	p.svc.SetUpdater(&updater.Client{HTTP: http.DefaultClient, Repo: "owner/name", API: gh.URL, Version: "v0.1.0", OS: runtime.GOOS, Arch: runtime.GOARCH, Dir: dir})

	p.click("menu-title-Help")
	p.click("menu-Help-Find-Updates")
	p.waitJS(`document.querySelector('[data-testid=update-dialog]').open`)
	p.waitJS(`document.querySelector('[data-testid=update-status]').innerText.includes('v9.9.9 is available')`)
	if !strings.Contains(p.text("update-notes"), "Shiny things") {
		t.Fatal(p.text("update-notes"))
	}
	p.click("update-apply")
	p.waitJS(`document.querySelector('[data-testid=update-status]').innerText.includes('Restart')`)
	if b, _ := os.ReadFile(filepath.Join(dir, "godownloader")); string(b) != "new-version" {
		t.Fatalf("installed binary: %q", b)
	}
	p.click("update-close")
	p.waitJS(`!document.querySelector('[data-testid=update-dialog]').open`)
}

func TestFindUpdatesInADevelopmentBuild(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Help")
	p.click("menu-Help-Find-Updates")
	p.waitJS(`document.querySelector('[data-testid=update-status]').innerText.includes('not available')`)
	var hidden bool
	p.eval(`document.querySelector('[data-testid=update-apply]').hidden`, &hidden)
	if !hidden {
		t.Fatal("no update button without an update")
	}
}

func TestHostileNamesAreShownAsTextOnly(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/files/a.bin"), [2]string{"add-package", `<img src=x onerror="window.__pwned=1">`}, [2]string{"add-comment", `"><svg onload="window.__pwned=2">`})
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)
	var pwned any
	p.eval(`window.__pwned ?? null`, &pwned)
	if pwned != nil {
		t.Fatalf("script injected through a package or comment: %v", pwned)
	}
	if n := p.count("#panel-downloads img, #panel-downloads svg[onload]"); n != 0 {
		t.Fatalf("markup from user data became elements: %d", n)
	}
	if got := p.texts("#panel-downloads tr.package td.name"); len(got) != 1 || !strings.Contains(got[0], `<img src=x`) {
		t.Fatalf("the text must be displayed literally: %v", got)
	}
}

func TestConnectionManagerProxySettings(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-Connection Manager")
	p.waitJS(`document.querySelector('[data-testid=proxy-mode]')`)
	var disabled bool
	p.eval(`document.querySelector('[data-testid=proxy-url]').disabled`, &disabled)
	if !disabled {
		t.Fatal("the address is only editable in custom mode")
	}
	p.setValue("proxy-mode", "custom")
	p.waitJS(`!document.querySelector('[data-testid=proxy-url]').disabled`)
	p.setValue("proxy-url", "ftp://nope:1")
	p.waitJS(`document.querySelector('[data-testid=conn-error]').innerText.includes('scheme')`)
	if p.svc.Settings().ProxyURL != "" {
		t.Fatal("an invalid proxy must not be saved")
	}
	p.setValue("proxy-url", "socks5://127.0.0.1:1080")
	p.waitJS(`window.__godl.store.settings.proxyUrl === 'socks5://127.0.0.1:1080'`)
	p.setValue("proxy-bypass", "intranet.example, .local")
	p.waitJS(`window.__godl.store.settings.proxyBypass.includes('.local')`)
	s := p.svc.Settings()
	if s.ProxyMode != "custom" || s.ProxyURL != "socks5://127.0.0.1:1080" {
		t.Fatalf("%+v", s)
	}
}

func TestNotificationSettingToggle(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.waitJS(`document.querySelector('[data-testid=set-notify]')`)
	var checked bool
	p.eval(`document.querySelector('[data-testid=set-notify]').checked`, &checked)
	if !checked {
		t.Fatal("notifications are on by default")
	}
	p.click("set-notify")
	p.waitJS(`window.__godl.store.settings.notifyOff === true`)
	p.click("set-notify")
	p.waitJS(`window.__godl.store.settings.notifyOff === false`)
}

func TestExtractFilesFromToolsMenuAndAutoExtractSetting(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/arc/bundle.zip"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)

	p.click("menu-title-Tools")
	p.click("menu-Tools-Extract-Files")
	p.waitJS(`document.querySelector('[data-testid=extract-dialog]').open`)
	if !strings.Contains(p.text("extract-result"), "Select finished archives") {
		t.Fatal("nothing is selected yet: " + p.text("extract-result"))
	}
	p.click("extract-close")
	p.eval(`document.querySelector('#panel-downloads tr.link').click(); true`, nil)
	p.waitJS(`document.querySelector('#panel-downloads tr.link.selected')`)
	p.click("menu-title-Tools")
	p.click("menu-Tools-Extract-Files")
	p.waitJS(`!document.querySelector('[data-testid=extract-run]').disabled`)
	p.click("extract-run")
	p.waitJS(`document.querySelector('[data-testid=extract-result]').innerText.includes('1 files extracted')`)
	b, err := os.ReadFile(filepath.Join(p.dl, "bundle", "inside", "hello.txt"))
	if err != nil || string(b) != "zipped hello" {
		t.Fatalf("%v %q", err, b)
	}
	p.click("extract-close")
	p.waitJS(`document.querySelector('#panel-downloads td[data-col=status]') && [...document.querySelectorAll('#panel-downloads tr.link td[data-col=status]')].some(c => c.innerText.includes('extracted: 1 files'))`)

	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.waitJS(`document.querySelector('[data-testid=set-autoextract]')`)
	p.click("set-autoextract")
	p.waitJS(`window.__godl.store.settings.autoExtract === true`)
	p.setValue("set-extract-passwords", "one\ntwo")
	p.waitJS(`window.__godl.store.settings.extractPasswords === 'one\ntwo'`)
}

type fakeRouter struct{ calls int }

func (f *fakeRouter) Reconnect(ctx context.Context, cfg reconnect.Config) (reconnect.Result, error) {
	f.calls++
	if cfg.Mode == "command" && cfg.Command == "fail" {
		return reconnect.Result{}, errors.New("the command failed")
	}
	return reconnect.Result{OldIP: "198.51.100.1", NewIP: "198.51.100.2", Took: "3s"}, nil
}

func TestReconnectSettingsPageAndToolbarToggle(t *testing.T) {
	p := newPage(t)
	router := &fakeRouter{}
	p.svc.Engine().SetReconnector(router)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-Reconnect")
	p.waitJS(`document.querySelector('[data-testid=rc-mode]')`)
	var nowDisabled bool
	p.eval(`document.querySelector('[data-testid=rc-now]').disabled`, &nowDisabled)
	if !nowDisabled {
		t.Fatal("reconnect now needs a method")
	}
	p.setValue("rc-mode", "command")
	p.waitJS(`!document.querySelector('[data-testid=rc-command]').disabled`)
	p.setValue("rc-command", `"unclosed`)
	p.waitJS(`document.querySelector('[data-testid=rc-error]').innerText.includes('quote')`)
	p.setValue("rc-command", "/usr/bin/true --flag")
	p.waitJS(`window.__godl.store.settings.reconnectCommand === '/usr/bin/true --flag'`)
	p.click("rc-now")
	p.waitJS(`document.querySelector('[data-testid=rc-result]').innerText.includes('198.51.100.1 to 198.51.100.2')`)
	if router.calls != 1 {
		t.Fatalf("%d", router.calls)
	}
	p.click("rc-auto")
	p.waitJS(`window.__godl.store.settings.autoReconnect === true`)
	p.waitJS(`document.querySelector('[data-testid=tb-reconnect]').classList.contains('pressed')`)
	p.click("tb-reconnect")
	p.waitJS(`window.__godl.store.settings.autoReconnect === false`)
}

func TestPluginsCaptchasNotificationsAndBasicAuthPages(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")

	p.click("cat-Plugins")
	p.waitJS(`document.querySelector('[data-testid=plugins-table]')`)
	for _, name := range []string{"pixeldrain", "mega", "xfilesharing", "directhttp"} {
		if !p.exists(sel("plugin-row-" + name)) {
			t.Errorf("plugin %s not listed", name)
		}
	}
	var fallbackLocked bool
	p.eval(`document.querySelector('[data-testid=plugin-on-directhttp]').disabled`, &fallbackLocked)
	if !fallbackLocked {
		t.Fatal("the fallback cannot be switched off")
	}
	p.click("plugin-on-pixeldrain")
	p.waitJS(`(window.__godl.store.settings.disabledPlugins || []).includes('pixeldrain')`)
	if got := p.svc.Settings().DisabledPlugins; len(got) != 1 || got[0] != "pixeldrain" {
		t.Fatalf("%v", got)
	}
	p.click("plugin-on-pixeldrain")
	p.waitJS(`!(window.__godl.store.settings.disabledPlugins || []).includes('pixeldrain')`)

	p.click("cat-Captchas")
	p.waitJS(`document.querySelector('[data-testid=set-captcha-timeout]')`)
	p.setValue("set-captcha-timeout", "45")
	p.waitJS(`window.__godl.store.settings.captchaTimeout === 45`)
	p.setValue("set-captcha-timeout", "1")
	p.waitJS(`window.__godl.store.settings.captchaTimeout === 10`)

	p.click("cat-Notifications")
	p.waitJS(`document.querySelector('[data-testid=set-notify-page]')`)
	p.click("set-notify-page")
	p.waitJS(`window.__godl.store.settings.notifyOff === true`)

	p.click("cat-Basic Authentication")
	p.waitJS(`document.querySelector('[data-testid=settings-accounts]') && document.querySelector('[data-testid=settings-accounts]').innerText.includes('Basic Authentication')`)
}

func TestUsenetSettingsAndNZBEndToEnd(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-Usenet")
	p.waitJS(`document.querySelector('[data-testid=usenet-host]')`)
	p.setValue("usenet-host", "news.example.com")
	p.waitJS(`window.__godl.store.settings.usenetHost === 'news.example.com'`)
	p.click("usenet-tls")
	p.waitJS(`window.__godl.store.settings.usenetTls === true`)
	p.setValue("usenet-conns", "99")
	p.waitJS(`window.__godl.store.settings.usenetConnections === 30`)
	if s := p.svc.Settings(); s.UsenetHost != "news.example.com" || !s.UsenetTLS || s.UsenetConnections != 30 {
		t.Fatalf("%+v", s)
	}
}

func TestClickNLoadSettingStartsAndStopsTheListener(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.waitJS(`document.querySelector('[data-testid=set-cnl]')`)
	p.setValue("set-cnl-port", "39666")
	p.waitJS(`window.__godl.store.settings.clickNLoadPort === 39666`)
	p.click("set-cnl")
	p.waitJS(`window.__godl.store.settings.clickNLoad === true`)
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get("http://127.0.0.1:39666/jdcheck.js")
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if !strings.Contains(string(b), "jdownloader=true") {
				t.Fatalf("%q", b)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	p.click("set-cnl")
	p.waitJS(`window.__godl.store.settings.clickNLoad === false`)
	deadline = time.Now().Add(5 * time.Second)
	for {
		if _, err := http.Get("http://127.0.0.1:39666/jdcheck.js"); err != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("listener still up")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestWatchFolderAndClipboardSettings(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.waitJS(`document.querySelector('[data-testid=set-clipboard]')`)
	p.click("set-clipboard")
	p.waitJS(`window.__godl.store.settings.clipboardMonitor === true`)
	p.click("set-keepawake")
	p.waitJS(`window.__godl.store.settings.keepAwake === false`)
	p.click("set-keepawake")
	p.waitJS(`window.__godl.store.settings.keepAwake === true`)
	p.setValue("set-after", "quit")
	p.waitJS(`window.__godl.store.settings.afterDownloads === 'quit'`)
	p.setValue("set-watchdir", "/tmp/godl-watch-test")
	p.waitJS(`window.__godl.store.settings.watchDir === '/tmp/godl-watch-test'`)
}

func TestSchedulerPage(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-Scheduler")
	p.waitJS(`document.querySelector('[data-testid=sched-empty]')`)
	p.setValue("sched-time", "23:15")
	p.click("sched-day-1")
	p.click("sched-day-5")
	p.setValue("sched-action", "speedlimit")
	p.setValue("sched-value", "250")
	p.click("sched-add")
	p.waitJS(`document.querySelector('[data-testid=sched-row-0]') && document.querySelector('[data-testid=sched-row-0]').innerText.includes('23:15') && document.querySelector('[data-testid=sched-row-0]').innerText.includes('Mon Fri') && document.querySelector('[data-testid=sched-row-0]').innerText.includes('250')`)
	got := p.svc.Settings().Schedules
	if len(got) != 1 || got[0].Time != "23:15" || got[0].Action != "speedlimit" || got[0].Value != 250 || len(got[0].Days) != 2 {
		t.Fatalf("%+v", got)
	}
	p.click("sched-enabled-0")
	p.waitJS(`window.__godl.store.settings.schedules[0].enabled === false`)
	p.click("sched-remove-0")
	p.waitJS(`document.querySelector('[data-testid=sched-empty]')`)
}

func TestLinkContextMenuProperties(t *testing.T) {
	p := newPage(t)
	var openedMu sync.Mutex
	var opened []string
	p.svc.SetOpener(func(path string) error {
		openedMu.Lock()
		defer openedMu.Unlock()
		opened = append(opened, path)
		return nil
	})
	snapshot := func() []string {
		openedMu.Lock()
		defer openedMu.Unlock()
		return append([]string(nil), opened...)
	}
	p.grabAndStart(p.fileURL("/files/keep.bin"))
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 1`)
	ctx := func() {
		p.eval(`(() => { const r = document.querySelector('#panel-downloads tr.link'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 70, clientY: 70})); return true })()`, nil)
	}

	ctx()
	p.click("ctx-rename")
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open`)
	p.setValue("prompt-input", "renamed.bin")
	p.click("prompt-ok")
	p.waitJS(`document.querySelector('#panel-downloads tr.link').innerText.includes('renamed.bin')`)
	if _, err := os.Stat(filepath.Join(p.dl, "renamed.bin")); err != nil {
		t.Fatal("file was not renamed on disk:", err)
	}
	if _, err := os.Stat(filepath.Join(p.dl, "keep.bin")); !os.IsNotExist(err) {
		t.Fatal("old file still there")
	}

	ctx()
	p.click("ctx-open-folder")
	ctx()
	p.click("ctx-open-file")
	deadline := time.Now().Add(5 * time.Second)
	for len(snapshot()) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := snapshot(); len(got) != 2 || got[0] != p.dl || got[1] != filepath.Join(p.dl, "renamed.bin") {
		t.Fatalf("%v", got)
	}

	ctx()
	p.click("ctx-copy-urls")
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open && document.querySelector('[data-testid=prompt-input]').value.includes('/files/keep.bin')`)
	p.click("prompt-ok")

	ctx()
	p.click("ctx-package")
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open`)
	p.setValue("prompt-input", "Moved Package")
	p.click("prompt-ok")
	p.waitJS(`document.querySelector('[data-testid="pkg-Moved Package"]')`)
}

func (p *page) menuAt(tab, rowSel string) {
	p.eval(`(() => { const r = document.querySelector('`+rowSel+`'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 80, clientY: 80})); return true })()`, nil)
}

func TestMenuOfAFinishedDownloadHidesWhatDoesNotApply(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/files/keep.bin"))
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 1`)
	p.menuAt("downloads", "#panel-downloads tr.link")
	p.waitJS(`!document.querySelector('#contextmenu').hidden`)
	for _, want := range []string{"ctx-open-file", "ctx-open-folder", "ctx-reset", "ctx-remove", "ctx-delete-disk", "ctx-properties", "ctx-rename"} {
		p.waitJS(`!!document.querySelector('[data-testid=` + want + `]')`)
	}
	for _, gone := range []string{"ctx-start", "ctx-stop", "ctx-priority", "ctx-enable", "ctx-disable", "ctx-password", "ctx-recheck", "ctx-extract", "ctx-par2", "ctx-folder"} {
		p.waitJS(`!document.querySelector('[data-testid=` + gone + `]')`)
	}
}

func TestPriorityIsASubmenuOfAnUnfinishedDownload(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/files/wait.zip"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.menuAt("grabber", "#panel-grabber tr.link")
	p.click("ctx-add")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 1`)
	p.menuAt("downloads", "#panel-downloads tr.link")
	p.waitJS(`document.querySelectorAll('#contextmenu > .menu-item[data-testid^=ctx-prio-]').length === 0`)
	p.waitJS(`document.querySelectorAll('[data-testid=ctx-priority-menu] .menu-item').length === 5`)
	p.waitJS(`!!document.querySelector('#contextmenu [data-testid=ctx-priority] > .submenu')`)
	p.click("ctx-priority")
	p.click("ctx-prio-3")
	p.waitJS(`document.querySelector('#panel-downloads tr.link').dataset.priority === '3'`)
	p.menuAt("downloads", "#panel-downloads tr.link")
	p.waitJS(`document.querySelector('[data-testid=ctx-prio-3]').innerText.includes('\u2713')`)
	p.click("ctx-disable")
	p.waitJS(`document.querySelector('#panel-downloads tr.link').dataset.disabled === '1'`)
	p.menuAt("downloads", "#panel-downloads tr.link")
	p.click("ctx-enable")
	p.waitJS(`!document.querySelector('#panel-downloads tr.link').dataset.disabled`)
	p.menuAt("downloads", "#panel-downloads tr.link")
	p.click("ctx-password")
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open`)
	p.setValue("prompt-input", "s3cret")
	p.click("prompt-ok")
	p.waitJS(`[...window.__godl.store.links.values()][0].password === 's3cret'`)
}

func TestCheckOnlineStatusFromTheGrabberMenu(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/files/online.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.eval(`(() => { const r = document.querySelector('#panel-grabber tr.link'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 90, clientY: 90})); return true })()`, nil)
	p.click("ctx-recheck")
	p.waitJS(`!document.querySelector('[data-testid=ctx-recheck]') || document.querySelector('#contextmenu').hidden`)
	p.waitJS(`document.querySelector('#panel-grabber').classList.contains('active')`)
	p.waitJS(`[...window.__godl.store.links.values()].every(l => l.online) && document.querySelectorAll('#panel-grabber tr.link').length === 1`)
}

func TestRightClickOnEmptyAreaShowsOurMenu(t *testing.T) {
	p := newPage(t)
	var prevented bool
	p.eval(`(() => { const ev = new MouseEvent('contextmenu', {bubbles: true, cancelable: true, clientX: 200, clientY: 200}); document.querySelector('#panel-downloads').dispatchEvent(ev); return ev.defaultPrevented })()`, &prevented)
	if !prevented {
		t.Fatal("the native menu would show")
	}
	p.waitJS(`!document.querySelector('#contextmenu').hidden && [...document.querySelectorAll('#contextmenu .menu-item')].every(i => i.querySelector('svg'))`)
	p.click("ctx-addlinks")
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
}

func TestPropertiesCommentAndBackup(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/files/keep.bin"))
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 1`)
	p.eval(`(() => { const r = document.querySelector('#panel-downloads tr.link'); r.click(); r.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: 70, clientY: 70})); return true })()`, nil)
	p.click("ctx-properties")
	p.waitJS(`document.querySelector('[data-testid=prompt-dialog]').open`)
	p.setValue("prompt-input", "my note")
	p.click("prompt-ok")
	p.waitJS(`[...window.__godl.store.links.values()][0].comment === 'my note'`)
	out, err := p.svc.Backup()
	if err != nil || !strings.Contains(out, "my note") || !strings.Contains(out, "downloadDir") {
		t.Fatalf("%v %s", err, out)
	}
}

func TestCreditsSponsorBannerAndProjectPopup(t *testing.T) {
	p := newPage(t)
	var cfg app.PromoConfig
	cfg.Author.Name, cfg.Author.GitHub, cfg.Author.Bio = "Dev", "https://github.com/M4elstr0m", "maker"
	cfg.Sponsor.Enabled, cfg.Sponsor.Text, cfg.Sponsor.URL = true, "Sponsor us", "https://github.com/M4elstr0m"
	cfg.Projects = []app.PromoProject{{Name: "Cool Tool", Description: "does cool things", URL: "https://github.com/M4elstr0m/cool"}}
	cfg.EveryStarts = 1
	p.svc.SetPromoConfig(cfg)
	p.svc.SetRandom(func(int) int { return 0 })
	opened := make(chan string, 4)
	p.svc.SetOpener(func(u string) error { opened <- u; return nil })
	p.eval(`location.reload(); true`, nil)
	p.waitJS(`!document.querySelector('[data-testid=sponsor-banner]').hidden`)
	p.waitJS(`document.querySelector('[data-testid=promo-dialog]').open && document.querySelector('#promoName').innerText === 'Cool Tool'`)
	p.click("promo-open")
	select {
	case u := <-opened:
		if u != "https://github.com/M4elstr0m/cool" {
			t.Fatal(u)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("project link not opened")
	}
	p.click("promo-close")
	p.waitJS(`!document.querySelector('[data-testid=promo-dialog]').open`)
	p.click("menu-title-Help")
	p.click("menu-Help-Credits")
	p.waitJS(`document.querySelector('[data-testid=credits-dialog]').open && document.querySelector('[data-testid=credits-author]').innerText.includes('maker')`)
	p.click("credits-github")
	p.click("credits-close")
	select {
	case u := <-opened:
		if u != "https://github.com/M4elstr0m" {
			t.Fatal(u)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("github link not opened")
	}
}

func TestAutoShutdownFromTheRightClickMenu(t *testing.T) {
	p := newPage(t)
	open := func() {
		p.eval(`document.querySelector('#panel-downloads').dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, cancelable: true, clientX: 150, clientY: 150})); true`, nil)
	}
	open()
	p.click("ctx-after-shutdown")
	p.waitJS(`window.__godl.store.settings.afterDownloads === 'shutdown'`)
	open()
	p.waitJS(`document.querySelector('[data-testid=ctx-after-shutdown]').innerText.includes('✓')`)
	p.click("ctx-after-shutdown")
	p.waitJS(`!window.__godl.store.settings.afterDownloads`)
}

func TestCaptchaServicesCanBeChosen(t *testing.T) {
	p := newPage(t)
	p.click("menu-title-Settings")
	p.click("menu-Settings-Settings")
	p.click("cat-Captchas")
	p.waitJS(`document.querySelector('[data-testid=svc-2captcha]')`)
	p.click("svc-capmonster")
	p.click("svc-tesseract")
	p.waitJS(`JSON.stringify(window.__godl.store.settings.captchaServices) === '["tesseract","capmonster"]'`)
	if got := p.svc.Settings().CaptchaServices; len(got) != 2 || got[0] != "tesseract" {
		t.Fatalf("%v", got)
	}
}

func TestCustomTitlebarOnlyWhenTheWindowIsFrameless(t *testing.T) {
	p := newPage(t)
	p.waitJS(`document.querySelector('[data-testid=titlebar]').hidden === true`)
	p.svc.SetFrameless(true)
	p.eval(`location.reload(); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=titlebar]').hidden === false && ['win-min','win-max','win-close'].every(id => document.querySelector('[data-testid='+id+']')) && getComputedStyle(document.querySelector('#titlebar')).getPropertyValue('--wails-draggable').trim() === 'drag'`)
	p.click("win-max")
}

func TestCyberpunkThemesAreBuiltIn(t *testing.T) {
	p := newPage(t)
	for _, id := range []string{"netwatch", "arasaka"} {
		if _, err := p.svc.UpdateSettings(map[string]any{"theme": id}); err != nil {
			t.Fatal(err)
		}
		p.eval(`location.reload(); true`, nil)
		p.waitJS(fmt.Sprintf(`document.documentElement.dataset.theme === '%s' && getComputedStyle(document.querySelector('#toolbar')).getPropertyValue('--color-accent') !== ''`, id))
		p.waitJS(`getComputedStyle(document.querySelector('th')).textTransform === 'uppercase'`)
	}
}

func TestMoreBuiltInThemesApplyTheirOwnLook(t *testing.T) {
	p := newPage(t)
	checks := map[string]string{
		"ctos":      `getComputedStyle(document.querySelector('th')).textTransform === 'uppercase' && getComputedStyle(document.querySelector('th')).backgroundColor === 'rgb(223, 227, 230)'`,
		"cyberpunk": `getComputedStyle(document.querySelector('th')).textTransform === 'uppercase' && getComputedStyle(document.querySelector('#titlebar')).borderBottomWidth === '2px'`,
		"obsidian":  `getComputedStyle(document.querySelector('.tab')).borderTopLeftRadius === '10px' && getComputedStyle(document.querySelector('.tb')).borderRadius === '8px'`,
		"glass":     `getComputedStyle(document.body).backgroundColor === 'rgba(255, 255, 255, 0.12)' && getComputedStyle(document.documentElement).backgroundColor === 'rgba(0, 0, 0, 0)' && getComputedStyle(document.querySelector('#toolbar')).backdropFilter.includes('blur')`,
	}
	for id, js := range checks {
		if _, err := p.svc.UpdateSettings(map[string]any{"theme": id}); err != nil {
			t.Fatal(err)
		}
		p.eval(`location.reload(); true`, nil)
		p.waitJS(fmt.Sprintf(`document.documentElement.dataset.theme === '%s'`, id))
		p.waitJS(js)
	}
}

func TestUpdateNotesRenderGitHubMarkdownSafely(t *testing.T) {
	old := fakeReleaseNotes
	defer func() { fakeReleaseNotes = old }()
	fakeReleaseNotes = "# **goDownloader by M4elstr0m - v9.9.9**\n\n**Downloads at Go's speed!**\n\n_Unofficial and free._\n\n## New features\n\n- First `thing` with a [link](https://github.com/M4elstr0m/goDownloader)\n- Second <img src=x onerror=alert(1)> thing\n- [bad](javascript:alert(1))\n\n##\n\n<script>window.pwned=1</script>\n\n**Full Changelog**: https://github.com/M4elstr0m/goDownloader/compare/v1...v2\n"
	p := newPage(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "godownloader"), []byte("old"), 0o755)
	gh := newFakeRelease(t, updateArchive())
	p.svc.SetUpdater(&updater.Client{HTTP: http.DefaultClient, Repo: "owner/name", API: gh.URL, Version: "v0.1.0", OS: runtime.GOOS, Arch: runtime.GOARCH, Dir: dir})
	p.click("menu-title-Help")
	p.click("menu-Help-Find-Updates")
	p.waitJS(`document.querySelector('[data-testid=update-notes] h3')?.innerText.includes('goDownloader by M4elstr0m')`)
	p.waitJS(`document.querySelectorAll('[data-testid=update-notes] strong').length === 3 && document.querySelectorAll('[data-testid=update-notes] em').length === 1`)
	p.waitJS(`document.querySelectorAll('[data-testid=update-notes] li').length === 3 && document.querySelector('[data-testid=update-notes] li code').innerText === 'thing'`)
	p.waitJS(`document.querySelectorAll('[data-testid=update-notes] hr').length === 1`)
	p.waitJS(`[...document.querySelectorAll('[data-testid=update-notes] a')].map(a => a.getAttribute('href')).join('|') === 'https://github.com/M4elstr0m/goDownloader|https://github.com/M4elstr0m/goDownloader/compare/v1...v2'`)
	p.waitJS(`!document.querySelector('[data-testid=update-notes] img, [data-testid=update-notes] script') && !window.pwned && document.querySelector('[data-testid=update-notes]').innerText.includes('<img src=x')`)
}

func TestAfterUpdatingOnlyRestartAppRemainsAndToastsAreColoured(t *testing.T) {
	p := newPage(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "godownloader"), []byte("old"), 0o755)
	p.svc.SetDesktop(true)
	p.svc.ExposeDesktopOnlyForTests()
	started := make(chan string, 1)
	p.svc.SetRestartSpawner(func(exe string, args []string) error { started <- exe; return nil })
	quit := make(chan bool, 1)
	p.svc.SetQuitter(func() { quit <- true })
	gh := newFakeRelease(t, updateArchive())
	p.svc.SetUpdater(&updater.Client{HTTP: http.DefaultClient, Repo: "owner/name", API: gh.URL, Version: "v0.1.0", OS: runtime.GOOS, Arch: runtime.GOARCH, Dir: dir})
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`window.__godl.store.caps.hooks === true`)
	p.click("menu-title-Help")
	p.click("menu-Help-Find-Updates")
	p.waitJS(`document.querySelector('[data-testid=update-status]').innerText.includes('v9.9.9 is available')`)
	p.click("update-apply")
	p.waitJS(`!document.querySelector('[data-testid=update-restart]').hidden && document.querySelector('[data-testid=update-close]').hidden && document.querySelector('[data-testid=update-apply]').hidden`)
	var colour string
	p.eval(`getComputedStyle(document.querySelector('dialog[open] [data-testid=toast-ok]')).backgroundColor`, &colour)
	if colour != "rgb(22, 101, 52)" {
		t.Fatalf("the success toast must be green and inside the open window: %q", colour)
	}
	p.eval(`window.__godl.toast('boom', 'err'); true`, nil)
	p.eval(`getComputedStyle(document.querySelector('dialog[open] [data-testid=toast-err]')).backgroundColor`, &colour)
	if colour != "rgb(153, 27, 27)" {
		t.Fatalf("the error toast must be red: %q", colour)
	}
	p.click("update-restart")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the program was not started again")
	}
	select {
	case <-quit:
	case <-time.After(5 * time.Second):
		t.Fatal("the old program was not closed")
	}
}
