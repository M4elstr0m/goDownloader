package uitest

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"godownloader/captcha"
	"godownloader/plugin"
)

const captchaImage = "data:image/svg+xml;utf8,%3Csvg xmlns='http://www.w3.org/2000/svg' width='160' height='60'%3E%3Ctext x='10' y='42' font-size='40'%3E4242%3C/text%3E%3C/svg%3E"

type lockedHost struct{ real string }

func (lockedHost) Name() string            { return "locked" }
func (lockedHost) Matches(u *url.URL) bool { return u.Host == "locked.invalid" }
func (lockedHost) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return &plugin.Resolved{Name: "locked.bin", Size: 200000, URL: "http://page.invalid/"}, nil
}
func (h lockedHost) Link(ctx context.Context, c *http.Client, src *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	answer, err := captcha.Solve(ctx, captcha.Challenge{Host: "locked.invalid", Kind: "image", Prompt: "Type the 4 digits", Image: captchaImage})
	if err != nil {
		return nil, err
	}
	if answer != "4242" {
		return nil, context.DeadlineExceeded
	}
	out := *r
	out.URL = h.real
	return &out, nil
}

func captchaPage(t *testing.T) *page {
	t.Helper()
	files := fileHandlerServer(t)
	reg := &plugin.Registry{}
	reg.Register(lockedHost{real: files + "/files/locked.bin"})
	return newPageWith(t, reg)
}

func TestCaptchaSolvedInsideTheApp(t *testing.T) {
	p := captchaPage(t)
	p.grabAndStart("http://locked.invalid/file")
	p.waitJS(`document.querySelector('[data-testid=captcha-dialog]').open`)
	if got := p.text("captcha-what"); !strings.Contains(got, "locked.invalid") || !strings.Contains(got, "locked.bin") {
		t.Fatalf("what: %q", got)
	}
	if got := p.text("captcha-prompt"); got != "Type the 4 digits" {
		t.Fatalf("prompt: %q", got)
	}
	var loaded bool
	p.eval(`(async () => { const i = document.querySelector('[data-testid=captcha-image]'); await i.decode(); return i.naturalWidth > 0 })()`, &loaded)
	if !loaded {
		t.Fatal("captcha image did not render")
	}
	if !strings.Contains(p.text("status-summary"), "") {
		t.Fatal()
	}
	p.setValue("captcha-answer", "4242")
	p.click("captcha-submit")
	p.waitJS(`!document.querySelector('[data-testid=captcha-dialog]').open`)
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)
}

func TestCaptchaSkipFailsTheLink(t *testing.T) {
	p := captchaPage(t)
	p.grabAndStart("http://locked.invalid/file")
	p.waitJS(`document.querySelector('[data-testid=captcha-dialog]').open`)
	p.click("captcha-skip")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=failed]')`)
	if got := p.texts("#panel-downloads tr.link td[data-col=status]")[0]; !strings.Contains(got, "skipped") {
		t.Fatalf("status: %q", got)
	}
	p.waitJS(`!document.querySelector('[data-testid=captcha-dialog]').open`)
}

func TestCaptchaLaterAndStatusbarReopen(t *testing.T) {
	p := captchaPage(t)
	p.grabAndStart("http://locked.invalid/file")
	p.waitJS(`document.querySelector('[data-testid=captcha-dialog]').open`)
	p.click("captcha-later")
	p.waitJS(`!document.querySelector('[data-testid=captcha-dialog]').open`)
	p.waitJS(`document.querySelector('[data-testid=status-captcha]')`)
	if got := p.text("status-captcha"); got != "1 captcha waiting" {
		t.Fatalf("%q", got)
	}
	if len(p.svc.Captchas()) != 1 {
		t.Fatal("dismissing the window must not cancel the challenge")
	}
	p.click("status-captcha")
	p.waitJS(`document.querySelector('[data-testid=captcha-dialog]').open`)
	p.setValue("captcha-answer", "4242")
	p.eval(`document.querySelector('[data-testid=captcha-answer]').dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)
}
