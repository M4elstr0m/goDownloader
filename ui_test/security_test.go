package uitest

import (
	"errors"
	"fmt"
	"net/url"

	"context"
	"godownloader/plugin"
	"godownloader/plugins/all"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	os.WriteFile(filepath.Join(dir, "godownloader"), []byte("old"), 0o755)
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
	if b, _ := os.ReadFile(filepath.Join(dir, "godownloader")); string(b) != "new-version" {
		t.Fatalf("installed binary: %q", b)
	}
}

func TestSortArrowIsAnIconCenteredWithTheText(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/files/b.bin") + "\n" + p.fileURL("/files/a.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 2`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link[data-state=finished]').length === 2`)
	p.click("downloads-th-name")
	p.waitJS(`document.querySelector('[data-testid=downloads-th-name] svg.sort')`)
	var delta float64
	p.eval(`(() => { const th = document.querySelector('[data-testid=downloads-th-name]'); const a = th.querySelector('.th-text').getBoundingClientRect(), b = th.querySelector('svg.sort').getBoundingClientRect(); return Math.abs((a.top + a.height / 2) - (b.top + b.height / 2)); })()`, &delta)
	if delta > 1.5 {
		t.Fatalf("icon and text centers differ by %.1fpx", delta)
	}
	var glyph bool
	p.eval(`/[▲▼]/.test(document.querySelector('[data-testid=downloads-th-name]').innerText)`, &glyph)
	if glyph {
		t.Fatal("the arrow must be an icon, not a character")
	}
}

func TestSizeUnitsCanBeSwitchedToOctets(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/files/units.bin"))
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)
	p.waitJS(`document.querySelector('#panel-downloads tr.link td[data-col=size]').innerText.endsWith(' KB')`)
	if _, err := p.svc.UpdateSettings(map[string]any{"byteUnit": "o"}); err != nil {
		t.Fatal(err)
	}
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('#panel-downloads tr.link td[data-col=size]')?.innerText.endsWith(' Ko')`)
	if _, err := p.svc.UpdateSettings(map[string]any{"byteUnit": "bogus"}); err != nil || p.svc.Settings().ByteUnit != "B" {
		t.Fatalf("unknown unit must fall back to bytes: %v %q", err, p.svc.Settings().ByteUnit)
	}
}

func TestSpeedLimitWindowFromTheTray(t *testing.T) {
	p := newPage(t)
	p.run(chromedp.Navigate(p.base + "/?view=limit"))
	p.waitJS(`document.querySelector('[data-testid=limit-form]')`)
	if typ := p.attr("limit-value", "type"); typ != "text" {
		t.Fatalf("the field must not be a number spinner: %q", typ)
	}
	p.run(chromedp.SendKeys(`[data-testid=limit-value]`, "12a345"))
	var v string
	p.eval(`document.querySelector('[data-testid=limit-value]').value`, &v)
	if v != "123" {
		t.Fatalf("digits only, at most three: %q", v)
	}
	p.run(chromedp.SetValue(`[data-testid=limit-unit]`, "1"))
	p.click("limit-apply")
	p.waitJS(`true`)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !p.svc.Settings().SpeedLimitOn {
		time.Sleep(50 * time.Millisecond)
	}
	if s := p.svc.Settings(); !s.SpeedLimitOn || s.SpeedLimit != 123*1024*1024 {
		t.Fatalf("%+v", s)
	}
	p.run(chromedp.Navigate(p.base + "/?view=limit"))
	p.waitJS(`document.querySelector('[data-testid=limit-value]')?.value === '123' && document.querySelector('[data-testid=limit-unit]')?.value === '1'`)
	p.click("limit-off")
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && p.svc.Settings().SpeedLimitOn {
		time.Sleep(50 * time.Millisecond)
	}
	if p.svc.Settings().SpeedLimitOn {
		t.Fatal("limit not removed")
	}
}

func TestNetworkGraphPanel(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/slow/graph.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=downloading]')`)
	p.click("tb-graph")
	p.waitJS(`document.querySelector('[data-testid=panel-graph]').classList.contains('active')`)
	p.waitJS(`document.querySelector('[data-testid=graph-total] polyline')`)
	p.waitJS(`document.querySelector('[data-testid=graph-each] polyline')`)
	p.waitJS(`document.querySelector('[data-testid=graph-hosts] tr[data-host]')`)
	p.waitJS(`!document.querySelector('[data-testid=graph-record]').innerText.startsWith('0 ')`)
	if p.count("[data-testid=graph-legend] li") == 0 {
		t.Fatal("legend is empty")
	}
	p.run(chromedp.SetValue(`[data-testid=graph-window]`, "60"))
	p.waitJS(`document.querySelector('[data-testid=graph-window]').value === '60'`)
	p.click("tab-graph-close")
	p.waitJS(`!document.querySelector('[data-testid=tab-graph]')`)
}

func TestInterfaceCanBeTranslated(t *testing.T) {
	p := newPage(t)
	if _, err := p.svc.UpdateSettings(map[string]any{"language": "fr"}); err != nil {
		t.Fatal(err)
	}
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=menu-title-File]')?.innerText === 'Fichier'`)
	p.waitJS(`document.querySelector('[data-testid=tab-downloads]')?.innerText.includes('Téléchargements')`)
	p.waitJS(`document.querySelector('[data-testid=tb-start]')?.title === 'Démarrer tous les téléchargements'`)
	p.waitJS(`document.querySelector('[data-testid=status-summary]')?.innerText.startsWith('0 en cours')`)
	p.click("tb-settings")
	p.waitJS(`document.querySelector('[data-testid=panel-settings]').innerText.includes('Général')`)
	p.waitJS(`document.documentElement.lang === 'fr'`)

	if _, err := p.svc.UpdateSettings(map[string]any{"language": "zz"}); err != nil {
		t.Fatal(err)
	}
	if p.svc.Settings().Language != "zz" {
		t.Fatal("an unknown but well formed code is kept and falls back to English in the page")
	}
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=menu-title-File]')?.innerText === 'File' && document.documentElement.lang === 'en'`)
	if _, err := p.svc.UpdateSettings(map[string]any{"language": "Not A Code!"}); err != nil || p.svc.Settings().Language != "" {
		t.Fatalf("malformed codes are dropped: %q", p.svc.Settings().Language)
	}
}

func TestBandwidthLeftForTheDownloaderIsShown(t *testing.T) {
	p := newPage(t)
	p.click("tb-graph")
	p.waitJS(`document.querySelector('[data-testid=graph-bandwidth]')`)
	var supported bool
	p.eval(`!document.querySelector('[data-testid=graph-bandwidth]').innerText.includes('does not give network counters')`, &supported)
	if !supported {
		t.Skip("this system has no network counters")
	}
	p.waitJS(`document.querySelector('[data-testid=bw-others]') && document.querySelector('[data-testid=bw-free]')`)
	p.run(chromedp.SendKeys(`[data-testid=graph-line-speed]`, "1000a"))
	p.eval(`document.querySelector('[data-testid=graph-line-speed]').dispatchEvent(new Event('change', {bubbles: true}))`, nil)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && p.svc.Settings().LineSpeedMbit != 1000 {
		time.Sleep(50 * time.Millisecond)
	}
	if p.svc.Settings().LineSpeedMbit != 1000 {
		t.Fatalf("connection speed not saved: %d", p.svc.Settings().LineSpeedMbit)
	}
	p.waitJS(`document.querySelector('[data-testid=bw-free]').innerText.includes('MB/s')`)
}

func TestPrivacySettingsPage(t *testing.T) {
	p := newPage(t)
	p.click("tb-settings")
	p.click("cat-Privacy")
	p.waitJS(`document.querySelector('[data-testid=settings-privacy]')`)
	p.waitJS(`document.querySelector('[data-testid=pv-iface]').options.length >= 2`)
	var iface string
	p.eval(`[...document.querySelector('[data-testid=pv-iface]').options].map(o => o.value).find(v => v && v !== 'lo') || ''`, &iface)
	if iface == "" {
		t.Skip("no non-loopback interface")
	}
	p.run(chromedp.SetValue(`[data-testid=pv-iface]`, iface))
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && p.svc.Settings().BindInterface != iface {
		time.Sleep(50 * time.Millisecond)
	}
	if p.svc.Settings().BindInterface != iface {
		t.Fatal("interface not saved")
	}
	p.run(chromedp.SetValue(`[data-testid=pv-iface]`, ""))
	p.run(chromedp.SendKeys(`[data-testid=pr-host]`, ".vpnonly.example"))
	p.run(chromedp.SendKeys(`[data-testid=pr-proxy]`, "socks5://127.0.0.1:1080"))
	p.click("pr-add")
	p.waitJS(`document.querySelector('[data-testid=pr-row-0]')`)
	p.run(chromedp.SendKeys(`[data-testid=pr-host]`, "a.com"))
	p.run(chromedp.SendKeys(`[data-testid=pr-proxy]`, "ftp://bad"))
	p.click("pr-add")
	p.waitJS(`document.querySelector('[data-testid=pv-error]').innerText.includes('scheme must be')`)
	p.click("pr-del-0")
	p.waitJS(`document.querySelector('[data-testid=pr-empty]')`)
	p.run(chromedp.SendKeys(`[data-testid=ua-host]`, ".example.org"))
	p.run(chromedp.SendKeys(`[data-testid=ua-value]`, "MyClient/1.0"))
	p.click("ua-add")
	p.waitJS(`document.querySelector('[data-testid=ua-row-0]')`)
	p.waitJS(`document.querySelector('[data-testid=ck-empty]')`)
	p.run(chromedp.SendKeys(`[data-testid=ck-host]`, ".example.org"))
	p.run(chromedp.SendKeys(`[data-testid=ck-value]`, "clearance=abc"))
	p.click("ck-add")
	p.waitJS(`document.querySelector('[data-testid=ck-row-0]')`)
	if got := p.svc.Settings().CookieRules; len(got) != 1 || got[0].Cookie != "clearance=abc" {
		t.Fatalf("%+v", got)
	}
	p.click("ck-del-0")
	p.waitJS(`document.querySelector('[data-testid=ck-empty]')`)
}

func TestFeedsSettingsPage(t *testing.T) {
	p := newPage(t)
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<rss version="2.0"><channel><item><title>One</title><guid>1</guid><enclosure url="http://files.example/one.bin"/></item></channel></rss>`))
	}))
	defer feed.Close()
	p.click("tb-settings")
	p.click("cat-Feeds")
	p.waitJS(`document.querySelector('[data-testid=feed-empty]')`)
	p.run(chromedp.SendKeys(`[data-testid=feed-url]`, feed.URL+"/f.xml"))
	p.run(chromedp.SendKeys(`[data-testid=feed-package]`, "Pack"))
	p.eval(`document.querySelector('[data-testid=feed-existing]').click(); true`, nil)
	p.click("feed-add")
	p.waitJS(`document.querySelector('[data-testid=feed-row-0]')`)
	p.click("feed-check-0")
	p.waitJS(`document.querySelector('[data-testid=feed-message]').innerText.includes('1 new, 1 added')`)
	if n := len(p.svc.Links()); n != 1 {
		t.Fatalf("links: %d", n)
	}
	p.run(chromedp.SetValue(`[data-testid=feed-every]`, "1"))
	p.run(chromedp.SendKeys(`[data-testid=feed-url]`, feed.URL+"/other.xml"))
	p.click("feed-add")
	p.waitJS(`document.querySelector('[data-testid=feed-error]').innerText.includes('5 to 1440')`)
	p.click("feed-del-0")
	p.waitJS(`document.querySelector('[data-testid=feed-empty]')`)
}

func TestAutomationPageIsReadOnlyOutsideTheDesktopApp(t *testing.T) {
	p := newPage(t)
	p.click("tb-settings")
	p.click("cat-Automation")
	p.waitJS(`document.querySelector('[data-testid=auto-desktop-only]')`)
	if p.exists("[data-testid=hook-add]") || p.exists("[data-testid=nt-add]") {
		t.Fatal("the editing forms must not exist outside the desktop application")
	}
}

func TestAutomationPageInTheDesktopApp(t *testing.T) {
	p := newPage(t)
	p.svc.SetDesktop(true)
	p.svc.ExposeDesktopOnlyForTests()
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer hook.Close()
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`window.__godl.store.caps.hooks === true`)
	p.click("tb-settings")
	p.click("cat-Automation")
	p.waitJS(`document.querySelector('[data-testid=hook-add]')`)
	p.eval(`window.confirm = () => true; true`, nil)
	p.run(chromedp.SendKeys(`[data-testid=hook-program]`, "relative.sh"))
	p.click("hook-add")
	p.waitJS(`document.querySelector('[data-testid=auto-error]').innerText.includes('absolute path')`)
	p.run(chromedp.SendKeys(`[data-testid=nt-url]`, hook.URL+"/secret-token"))
	p.click("nt-add")
	p.waitJS(`document.querySelector('[data-testid=nt-row-0]')`)
	if txt := p.text("nt-row-0"); strings.Contains(txt, "secret-token") {
		t.Fatalf("the secret is displayed: %q", txt)
	}
	p.click("nt-test-0")
	p.waitJS(`document.querySelector('[data-testid=auto-message]').innerText.includes('Test message sent')`)
	p.click("nt-del-0")
	p.waitJS(`document.querySelector('[data-testid=nt-empty]')`)
}

func TestRemoteAccessPageAndPhoneLayout(t *testing.T) {
	p := newPage(t)
	p.click("tb-settings")
	p.click("cat-Remote")
	p.waitJS(`document.querySelector('[data-testid=settings-remote]')`)
	p.eval(`document.querySelector('[data-testid=rm-enabled]').click(); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=rm-error]').innerText.includes('access token first')`)
	p.click("rm-token")
	p.waitJS(`document.querySelector('[data-testid=rm-token-value]')?.value.length >= 40`)
	var token string
	p.eval(`document.querySelector('[data-testid=rm-token-value]').value`, &token)
	if token == "" || !p.svc.RemoteStatus().HasToken {
		t.Fatal("no token created")
	}

	p.run(chromedp.EmulateViewport(390, 800))
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=tb-start]')`)
	var overflow bool
	p.eval(`document.documentElement.scrollWidth > window.innerWidth + 1`, &overflow)
	if overflow {
		t.Fatal("the page scrolls sideways on a phone")
	}
	p.waitJS(`(() => { const e = document.querySelector('[data-testid=downloads-th-host]'); return e && getComputedStyle(e).display === 'none'; })()`)
	p.run(chromedp.EmulateViewport(1024, 700))
}

func TestHistoryAndLinkHealthSettings(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/files/history.bin"))
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && p.svc.History(1).Total == 0 {
		time.Sleep(50 * time.Millisecond)
	}
	p.click("tb-graph")
	p.waitJS(`document.querySelector('[data-testid=graph-history]')`)
	p.waitJS(`!document.querySelector('[data-testid=history-total]').innerText.startsWith('0 ')`)
	p.waitJS(`document.querySelectorAll('[data-testid=graph-history] rect.g-bar-rect').length === 30`)
	p.click("tb-settings")
	p.waitJS(`document.querySelector('[data-testid=set-recheck]')`)
	p.run(chromedp.SetValue(`[data-testid=set-recheck]`, "12"))
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && p.svc.Settings().RecheckHours != 12 {
		time.Sleep(50 * time.Millisecond)
	}
	if p.svc.Settings().RecheckHours != 12 {
		t.Fatal("the recheck interval was not saved")
	}
}

type uiMedia struct{}

func (uiMedia) Name() string            { return "uimedia" }
func (uiMedia) Matches(u *url.URL) bool { return u.Hostname() == "media.invalid" }
func (uiMedia) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return nil, errors.New("single")
}
func (uiMedia) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	return plugin.BuildExpansion("Clip", []plugin.Stream{
		{Kind: plugin.KindMuxed, Height: 720, Container: "mp4", URL: "http://127.0.0.1:1/v720.mp4"},
		{Kind: plugin.KindAudio, Bitrate: 128000, Container: "m4a", URL: "http://127.0.0.1:1/a.m4a"},
		{Kind: plugin.KindImage, Width: 640, Height: 360, URL: "http://127.0.0.1:1/t.jpg"},
	}), nil
}

func TestMediaFormatsAreOfferedAndShownWithKindIcons(t *testing.T) {
	reg := all.Registry()
	reg.Register(uiMedia{})
	p := newPageWith(t, reg)
	if _, err := p.svc.UpdateSettings(map[string]any{"mediaOneLink": false}); err != nil {
		t.Fatal(err)
	}
	p.addLinks("https://media.invalid/watch?v=1")
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 3`)
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link .cell-icon[data-kind]').length === 3`)
	var kinds []string
	p.eval(`[...document.querySelectorAll('#panel-grabber tr.link .cell-icon[data-kind]')].map(e => e.dataset.kind).sort()`, &kinds)
	if strings.Join(kinds, ",") != "audio,image,muxed" {
		t.Fatalf("%v", kinds)
	}
	var disabled int
	p.eval(`document.querySelectorAll('#panel-grabber tr.link[data-disabled="1"]').length`, &disabled)
	if disabled != 2 {
		t.Fatalf("everything but the best file starts switched off: %d", disabled)
	}
}

func TestEveryShippedLanguageIsApplied(t *testing.T) {
	p := newPage(t)
	for code, want := range map[string][2]string{
		"es": {"Archivo", "Ajustes"},
		"pt": {"Arquivo", "Configurações"},
		"zh": {"文件", "设置"},
		"ru": {"Файл", "Настройки"},
		"de": {"Datei", "Einstellungen"},
	} {
		if _, err := p.svc.UpdateSettings(map[string]any{"language": code}); err != nil {
			t.Fatal(err)
		}
		p.run(chromedp.Navigate(p.base + "/"))
		p.waitJS(fmt.Sprintf(`document.documentElement.lang === '%s' && document.querySelector('[data-testid=menu-title-File]')?.innerText === '%s' && document.querySelector('[data-testid=menu-title-Settings]')?.innerText === '%s'`, code, want[0], want[1]))
	}
}
