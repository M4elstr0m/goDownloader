package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWidgetPageIsLockedDownAndValidated(t *testing.T) {
	svc, _ := newThemeService(t)
	h := svc.WidgetHandler()
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/captcha/widget?"+q, nil))
		return rec
	}
	ok := get("kind=recaptcha2&sitekey=6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI")
	if ok.Code != 200 {
		t.Fatal(ok.Code)
	}
	csp := ok.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "www.google.com") || strings.Contains(csp, "*.example") {
		t.Fatalf("%s", csp)
	}
	if !strings.Contains(ok.Body.String(), `const SITEKEY = "6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI"`) {
		t.Fatal(ok.Body.String())
	}
	if hc := get("kind=hcaptcha&sitekey=10000000-ffff-ffff-ffff-000000000001"); hc.Code != 200 || !strings.Contains(hc.Header().Get("Content-Security-Policy"), "hcaptcha.com") {
		t.Fatal("hcaptcha")
	}
	if ts := get("kind=turnstile&sitekey=0x4AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"); ts.Code != 200 || !strings.Contains(ts.Header().Get("Content-Security-Policy"), "challenges.cloudflare.com") || !strings.Contains(ts.Body.String(), "turnstile.render") {
		t.Fatal("turnstile")
	}
	for _, q := range []string{"kind=evil&sitekey=abcdefgh", "kind=recaptcha2", "kind=recaptcha2&sitekey=" + `"%3E%3Cscript%3Ealert(1)%3C/script%3E`, "kind=recaptcha2&sitekey=short", "sitekey=abcdefghijkl"} {
		if rec := get(q); rec.Code != http.StatusBadRequest {
			t.Errorf("%q must be refused, got %d", q, rec.Code)
		}
	}
	svc.SetCaptchaScriptBase("http://127.0.0.1:9/x")
	rec := get("kind=recaptcha2&sitekey=abcdefghijkl")
	if !strings.Contains(rec.Body.String(), "http://127.0.0.1:9/x/recaptcha2.js") || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "http://127.0.0.1:9") {
		t.Fatal("script base override")
	}
}
