package uitest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"godownloader/captcha"
)

func fakeWidgetScripts(t *testing.T) string {
	mux := http.NewServeMux()
	for _, kind := range []string{"recaptcha2", "hcaptcha", "turnstile"} {
		global := map[string]string{"recaptcha2": "grecaptcha", "hcaptcha": "hcaptcha", "turnstile": "turnstile"}[kind]
		mux.HandleFunc("/"+kind+".js", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/javascript")
			w.Write([]byte(`window.` + global + ` = { render(id, opts) { const b = document.createElement('button'); b.id = 'solve'; b.textContent = 'I am human'; b.onclick = () => opts.callback('TOKEN-' + opts.sitekey); document.getElementById(id.replace("#", "")).append(b); } }; window.onCaptchaLoad();`))
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestWidgetCaptchasAreSolvedInTheAppWindow(t *testing.T) {
	for _, kind := range []string{"recaptcha2", "hcaptcha", "turnstile"} {
		t.Run(kind, func(t *testing.T) {
			p := newPage(t)
			p.svc.SetCaptchaScriptBase(fakeWidgetScripts(t))
			answer := make(chan string, 1)
			go func() {
				a, err := p.svc.Engine().Captcha().Solve(context.Background(), captcha.Challenge{Host: "site.example", Kind: kind, SiteKey: "SITEKEY-123456", Prompt: "Prove you are human"})
				if err != nil {
					a = "error: " + err.Error()
				}
				answer <- a
			}()
			p.waitJS(`document.querySelector('[data-testid=captcha-dialog]').open`)
			p.waitJS(`!document.querySelector('[data-testid=captcha-frame]').hidden`)
			var textBoxHidden bool
			p.eval(`document.querySelector('[data-testid=captcha-answer]').hidden`, &textBoxHidden)
			if !textBoxHidden {
				t.Fatal("the text box must be hidden for widget captchas")
			}
			p.waitJS(`document.querySelector('[data-testid=captcha-frame]').contentDocument?.getElementById('solve')`)
			p.eval(`document.querySelector('[data-testid=captcha-frame]').contentDocument.getElementById('solve').click(); true`, nil)
			got := <-answer
			if got != "TOKEN-SITEKEY-123456" {
				t.Fatalf("token: %q", got)
			}
			p.waitJS(`!document.querySelector('[data-testid=captcha-dialog]').open`)
		})
	}
	_ = strings.Contains
}
