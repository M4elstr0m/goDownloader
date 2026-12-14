package app

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var siteKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)

var widgetScripts = map[string]struct {
	script string
	hosts  string
	render string
}{
	"recaptcha2": {"https://www.google.com/recaptcha/api.js?render=explicit&onload=onCaptchaLoad", "https://www.google.com https://www.gstatic.com https://www.recaptcha.net", `grecaptcha.render('box', {sitekey: SITEKEY, callback: done})`},
	"hcaptcha":   {"https://js.hcaptcha.com/1/api.js?render=explicit&onload=onCaptchaLoad", "https://js.hcaptcha.com https://*.hcaptcha.com https://hcaptcha.com", `hcaptcha.render('box', {sitekey: SITEKEY, callback: done})`},
	"turnstile":  {"https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit&onload=onCaptchaLoad", "https://challenges.cloudflare.com", `turnstile.render('#box', {sitekey: SITEKEY, callback: done})`},
}

func (s *Service) SetCaptchaScriptBase(base string) { s.captchaScript = base }

func (s *Service) WidgetHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := r.URL.Query().Get("kind")
		key := r.URL.Query().Get("sitekey")
		def, ok := widgetScripts[kind]
		if !ok || !siteKeyPattern.MatchString(key) {
			http.Error(w, "unknown captcha kind or invalid site key", http.StatusBadRequest)
			return
		}
		script, hosts := def.script, def.hosts
		if s.captchaScript != "" {
			u, err := url.Parse(s.captchaScript)
			if err != nil || u.Host == "" {
				http.Error(w, "bad script base", http.StatusInternalServerError)
				return
			}
			script = strings.TrimRight(s.captchaScript, "/") + "/" + kind + ".js"
			hosts = u.Scheme + "://" + u.Host
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'none'; script-src 'unsafe-inline' %s; frame-src %s; style-src 'unsafe-inline'; img-src https: data:; connect-src %s; base-uri 'none'", hosts, hosts, hosts))
		w.Header().Set("Referrer-Policy", "no-referrer")
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><style>body{margin:0;display:grid;place-items:center;min-height:100vh;font:13px sans-serif}</style><div id="box"></div>
<script>
const SITEKEY = %q;
function done(token) { parent.postMessage({ type: "captcha-token", token }, location.origin); }
function onCaptchaLoad() { %s }
</script>
<script src="%s" async defer></script>`, key, def.render, html.EscapeString(script))
	})
}

func (s *Service) AssetHandler(static http.Handler) http.Handler {
	widget := s.WidgetHandler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/captcha/widget" {
			widget.ServeHTTP(w, r)
			return
		}
		static.ServeHTTP(w, r)
	})
}
