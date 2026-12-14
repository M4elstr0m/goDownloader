package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWebTokenIsRequiredWhenEnabled(t *testing.T) {
	_, svc := newAPI(t)
	h, err := svc.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(WithToken(h, "secret-token"))
	defer srv.Close()

	do := func(req *http.Request) *http.Response {
		t.Helper()
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	get := func(path string) *http.Request {
		r, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		return r
	}
	if got := do(get("/")).StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("no token: got %d, want 401", got)
	}
	if got := do(get("/?token=wrong")).StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("wrong token: got %d, want 401", got)
	}
	redirect := do(get("/?token=secret-token"))
	if redirect.StatusCode != http.StatusSeeOther || redirect.Header.Get("Location") != "/" {
		t.Fatalf("token link: got %d to %q", redirect.StatusCode, redirect.Header.Get("Location"))
	}
	cookies := redirect.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("session cookie not hardened: %+v", cookies)
	}
	withCookie := get("/")
	withCookie.AddCookie(cookies[0])
	if got := do(withCookie).StatusCode; got != http.StatusOK {
		t.Fatalf("with cookie: got %d", got)
	}
	bearer := get("/")
	bearer.Header.Set("Authorization", "Bearer secret-token")
	if got := do(bearer).StatusCode; got != http.StatusOK {
		t.Fatalf("with bearer: got %d", got)
	}
	post, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/Links?token=secret-token", bytes.NewReader([]byte("[]")))
	post.Header.Set("Content-Type", "application/json")
	if got := do(post).StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("token in the query must not authorise a POST: got %d", got)
	}
}

func TestWebAPIRefusesInternalMethodsAndCrossSiteRequests(t *testing.T) {
	a, _ := newAPI(t)
	for _, m := range []string{"SetPromoConfig", "SetRandom", "SetFrameless", "Run", "Engine", "ScanWatchFolder"} {
		if _, code := a.call(m); code != http.StatusNotFound {
			t.Errorf("%s: got %d, want 404", m, code)
		}
	}
	req, _ := http.NewRequest(http.MethodPost, a.url+"/api/Links", bytes.NewReader([]byte("[]")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site call: got %d, want 403", resp.StatusCode)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Frame-Options") == "" {
		t.Fatal("security headers missing")
	}
}

func TestOpenFileRefusesProgramsButOpensDocuments(t *testing.T) {
	for _, bad := range []string{"/d/setup.exe", "/d/RUN.SH", "/d/x.desktop", "/d/a.AppImage", "/d/m.lnk"} {
		if checkOpenable(bad) == nil {
			t.Errorf("%s would be opened", bad)
		}
	}
	for _, ok := range []string{"/d/notes.txt", "/d/movie.mkv", "/d/book.pdf", "/d/a.zip"} {
		if err := checkOpenable(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
}
