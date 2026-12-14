package xfs

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"godownloader/captcha"
	"godownloader/plugin"
)

type site struct {
	srv       *httptest.Server
	mu        sync.Mutex
	posts     []url.Values
	wrongOnce bool
	mode      string
}

func newSite(t *testing.T, mode string) (*site, *Hoster) {
	s := &site{mode: mode, wrongOnce: true}
	mux := http.NewServeMux()
	mux.HandleFunc("/captchas/1.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("XY7Z2"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.Trim(r.URL.Path, "/")
		if r.Method == http.MethodGet {
			switch id {
			case "gone00000000":
				fmt.Fprint(w, `<html><body><h1>File Not Found</h1>The file you were looking for could not be found.</body></html>`)
			case "direct000000":
				fmt.Fprintf(w, `<html><h2 class="file-name">Direct Name.zip</h2>(2.5 MB)<a href="%s/d/abcdefghijabcdefghijabcdef/Direct%%20Name.zip" class="btn btn-dl">Download</a></html>`, s.srv.URL)
			case "premium00000":
				fmt.Fprint(w, `<html><input type="hidden" name="fname" value="P.zip"><form method="POST"><input type="hidden" name="op" value="download1"><input type="hidden" name="id" value="premium00000"><input type="submit" name="method_free" value="Free Download"></form></html>`)
			default:
				fmt.Fprintf(w, `<html><head><title>Download My File.zip - Host</title></head><body><input type="hidden" name="fname" value="My File.zip"><p>Size: 1.5 MB</p>
<form method="POST" action="/%s"><input type="hidden" name="op" value="download1"><input type="hidden" name="usr_login" value=""><input type="hidden" name="id" value="%s"><input type="hidden" name="fname" value="My File.zip"><input type="submit" name="method_free" value="Free Download"></form></body></html>`, id, id)
			}
			return
		}
		r.ParseForm()
		s.mu.Lock()
		s.posts = append(s.posts, r.PostForm)
		s.mu.Unlock()
		switch r.PostForm.Get("op") {
		case "download1":
			if id == "premium00000" {
				fmt.Fprint(w, `<html>This file is only for premium users.</html>`)
				return
			}
			if s.mode == "limit" {
				fmt.Fprint(w, `<html>You have reached the download limit. Wait 15 minutes before trying again.</html>`)
				return
			}
			captchaHTML := `<img src="/captchas/1.png"><input name="code">`
			if s.mode == "turnstile" {
				captchaHTML = `<div class="cf-turnstile" data-sitekey="0x4AAAAAAAAAAAAAAAAAAAAA"></div>`
			}
			if s.mode == "recaptcha" {
				captchaHTML = `<div class="g-recaptcha" data-sitekey="6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI"></div>`
			}
			fmt.Fprintf(w, `<html><span id="countdown_str">Wait <span class="seconds">3</span> seconds</span><form method="POST"><input type="hidden" name="op" value="download2"><input type="hidden" name="id" value="%s"><input type="hidden" name="rand" value="r4nd0m">%s<button name="btn">Create Download Link</button></form></html>`, id, captchaHTML)
		case "download2":
			if s.mode == "turnstile" && r.PostForm.Get("cf-turnstile-response") != "TOKEN-OK" {
				fmt.Fprint(w, `<html>Wrong captcha</html>`)
				return
			}
			if s.mode == "recaptcha" {
				if r.PostForm.Get("g-recaptcha-response") != "TOKEN-OK" {
					fmt.Fprint(w, `<html>Wrong captcha</html>`)
					return
				}
			} else if s.mode != "turnstile" {
				if s.wrongOnce && s.mode == "wrongfirst" {
					s.wrongOnce = false
					fmt.Fprintf(w, `<html>Wrong captcha<span id="countdown_str"><span>1</span></span><form method="POST"><input type="hidden" name="op" value="download2"><input type="hidden" name="id" value="%s"><img src="/captchas/1.png"></form></html>`, id)
					return
				}
				if r.PostForm.Get("code") != "XY7Z2" {
					fmt.Fprint(w, `<html>Wrong captcha</html>`)
					return
				}
			}
			fmt.Fprintf(w, `<html>Your link: <a href="%s/d/zzzzzzzzzzzzzzzzzzzzzzzzzzzzzz/My%%20File.zip">Direct Download</a></html>`, s.srv.URL)
		}
	})
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	host, _ := url.Parse(s.srv.URL)
	return s, &Hoster{Hosts: map[string]bool{host.Hostname(): true}, Scheme: "http"}
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

type solver struct {
	mu         sync.Mutex
	challenges []captcha.Challenge
}

func (s *solver) Solve(ctx context.Context, c captcha.Challenge) (string, error) {
	s.mu.Lock()
	s.challenges = append(s.challenges, c)
	s.mu.Unlock()
	if c.Kind == "image" {
		raw := strings.TrimPrefix(c.Image, "data:image/png;base64,")
		b, _ := base64.StdEncoding.DecodeString(raw)
		return string(b), nil
	}
	return "TOKEN-OK", nil
}

func ctxWith(s *solver) context.Context { return captcha.WithSolver(context.Background(), s) }

func TestMatchesGeneratedHostsAndPaths(t *testing.T) {
	h := New()
	if len(knownDomains) < 300 {
		t.Fatalf("host list looks truncated: %d", len(knownDomains))
	}
	d := knownDomains[0]
	for raw, want := range map[string]bool{
		"https://" + d + "/abcdefghijkl":                true,
		"https://" + d + "/abcdefghijkl/name.zip":       true,
		"https://www." + d + "/embed-abcdefghijkl.html": true,
		"https://" + d + "/d/abcdefghijkl":              true,
		"https://" + d + "/login":                       false,
		"https://" + d + "/":                            false,
		"https://example.invalid/abcdefghijkl":          false,
	} {
		if h.Matches(u(raw)) != want {
			t.Errorf("%s", raw)
		}
	}
}

func TestResolveReadsNameSizeAndDetectsOffline(t *testing.T) {
	s, h := newSite(t, "image")
	r, err := h.Resolve(context.Background(), http.DefaultClient, u(s.srv.URL+"/abcdefghijkl"))
	if err != nil || r.Name != "My File.zip" || r.Size != int64(1.5*(1<<20)) {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u(s.srv.URL+"/gone00000000")); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("%v", err)
	}
}

func TestFreeFlowWithWaitAndImageCaptcha(t *testing.T) {
	s, h := newSite(t, "image")
	var waits []time.Duration
	h.Sleep = func(ctx context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	sv := &solver{}
	src := u(s.srv.URL + "/abcdefghijkl")
	r, _ := h.Resolve(context.Background(), http.DefaultClient, src)
	out, err := h.Link(ctxWith(sv), http.DefaultClient, src, r)
	if err != nil || !strings.HasSuffix(out.URL, "/d/zzzzzzzzzzzzzzzzzzzzzzzzzzzzzz/My%20File.zip") {
		t.Fatalf("%+v %v", out, err)
	}
	if out.Header.Get("Referer") != s.srv.URL+"/abcdefghijkl" {
		t.Fatalf("the download needs the page as referer: %v", out.Header)
	}
	if len(waits) != 1 || waits[0] != 3*time.Second {
		t.Fatalf("the countdown must be honoured: %v", waits)
	}
	if len(sv.challenges) != 1 || sv.challenges[0].Kind != "image" || !strings.HasPrefix(sv.challenges[0].Image, "data:image/png;base64,") {
		t.Fatalf("%+v", sv.challenges)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.posts) != 2 || s.posts[0].Get("method_free") != "Free Download" || s.posts[1].Get("rand") != "r4nd0m" || s.posts[1].Get("code") != "XY7Z2" {
		t.Fatalf("form fields were not carried over: %v", s.posts)
	}
}

func TestWrongCaptchaIsRetried(t *testing.T) {
	s, h := newSite(t, "wrongfirst")
	h.Sleep = func(context.Context, time.Duration) error { return nil }
	sv := &solver{}
	src := u(s.srv.URL + "/abcdefghijkl")
	r, _ := h.Resolve(context.Background(), http.DefaultClient, src)
	if _, err := h.Link(ctxWith(sv), http.DefaultClient, src, r); err != nil {
		t.Fatal(err)
	}
	if len(sv.challenges) != 2 {
		t.Fatalf("a rejected captcha asks again: %d challenges", len(sv.challenges))
	}
}

func TestRecaptchaGoesThroughTheBroker(t *testing.T) {
	s, h := newSite(t, "recaptcha")
	h.Sleep = func(context.Context, time.Duration) error { return nil }
	sv := &solver{}
	src := u(s.srv.URL + "/abcdefghijkl")
	r, _ := h.Resolve(context.Background(), http.DefaultClient, src)
	if _, err := h.Link(ctxWith(sv), http.DefaultClient, src, r); err != nil {
		t.Fatal(err)
	}
	if len(sv.challenges) != 1 || sv.challenges[0].Kind != "recaptcha2" || sv.challenges[0].SiteKey != "6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI" {
		t.Fatalf("%+v", sv.challenges)
	}
}

func TestTurnstileGoesThroughTheBroker(t *testing.T) {
	s, h := newSite(t, "turnstile")
	h.Sleep = func(context.Context, time.Duration) error { return nil }
	sv := &solver{}
	src := u(s.srv.URL + "/abcdefghijkl")
	r, _ := h.Resolve(context.Background(), http.DefaultClient, src)
	if _, err := h.Link(ctxWith(sv), http.DefaultClient, src, r); err != nil {
		t.Fatal(err)
	}
	if len(sv.challenges) != 1 || sv.challenges[0].Kind != "turnstile" || sv.challenges[0].SiteKey != "0x4AAAAAAAAAAAAAAAAAAAAA" {
		t.Fatalf("%+v", sv.challenges)
	}
}

func TestDirectPageAndErrors(t *testing.T) {
	s, h := newSite(t, "limit")
	src := u(s.srv.URL + "/direct000000")
	r, err := h.Resolve(context.Background(), http.DefaultClient, src)
	if err != nil || r.Name != "Direct Name.zip" {
		t.Fatalf("%+v %v", r, err)
	}
	out, err := h.Link(context.Background(), http.DefaultClient, src, r)
	if err != nil || !strings.Contains(out.URL, "/d/abcdefghij") {
		t.Fatalf("pages that already show the link need no form: %+v %v", out, err)
	}
	lim := u(s.srv.URL + "/abcdefghijkl")
	rl, _ := h.Resolve(context.Background(), http.DefaultClient, lim)
	if _, err := h.Link(context.Background(), http.DefaultClient, lim, rl); err == nil || !strings.Contains(err.Error(), "temporarily") && !strings.Contains(err.Error(), "limit") {
		t.Fatalf("%v", err)
	} else if !isTemporary(err) {
		t.Fatal("waiting periods are temporary errors, not failures")
	}
	pre := u(s.srv.URL + "/premium00000")
	rp, _ := h.Resolve(context.Background(), http.DefaultClient, pre)
	if _, err := h.Link(context.Background(), http.DefaultClient, pre, rp); err == nil || !strings.Contains(err.Error(), "premium") {
		t.Fatalf("%v", err)
	}
}

func TestLongWaitIsATemporaryError(t *testing.T) {
	s, h := newSite(t, "image")
	h.MaxWait = time.Second
	src := u(s.srv.URL + "/abcdefghijkl")
	r, _ := h.Resolve(context.Background(), http.DefaultClient, src)
	if _, err := h.Link(ctxWith(&solver{}), http.DefaultClient, src, r); !isTemporary(err) {
		t.Fatalf("a wait above the limit is reported, not slept through: %v", err)
	}
}

func isTemporary(err error) bool {
	for e := err; e != nil; {
		if e == plugin.ErrTemporary {
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}
