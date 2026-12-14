package rapidgator

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"godownloader/plugin"
)

type creds struct{ user, pass string }

func (c creds) Credentials(host string) (string, string, bool) {
	if host == "rapidgator.net" && c.user != "" {
		return c.user, c.pass, true
	}
	return "", "", false
}

func fake(t *testing.T) (*Hoster, *atomic.Int32, *atomic.Int32) {
	var logins, infos atomic.Int32
	validTok := "tok1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v2/user/login":
			if q.Get("login") != "me@example.org" || q.Get("password") != "pw" {
				w.Write([]byte(`{"response":null,"response_status":401,"response_details":"Error: Wrong e-mail or password."}`))
				return
			}
			n := logins.Add(1)
			validTok = map[int32]string{1: "tok1", 2: "tok2"}[n]
			w.Write([]byte(`{"response":{"token":"` + validTok + `"},"response_status":200}`))
		case "/api/v2/file/info":
			infos.Add(1)
			if q.Get("token") != validTok {
				w.Write([]byte(`{"response":null,"response_status":401,"response_details":"Error. Session doesn't exist"}`))
				return
			}
			if q.Get("file_id") == "gone123" {
				w.Write([]byte(`{"response":null,"response_status":404,"response_details":"Error: File not found"}`))
				return
			}
			w.Write([]byte(`{"response":{"file":{"name":"Big Movie.mkv","size":1234567,"hash":"d41d8cd98f00b204e9800998ecf8427e"}},"response_status":200}`))
		case "/api/v2/file/download":
			if q.Get("file_id") == "limit1" {
				w.Write([]byte(`{"response":null,"response_status":423,"response_details":"Error: Exceeded traffic"}`))
				return
			}
			w.Write([]byte(`{"response":{"download_url":"http://pr1.rapidgator.net/dl/abc"},"response_status":200}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &Hoster{API: srv.URL + "/api/v2/", sessions: map[string]session{}, Now: time.Now}, &logins, &infos
}

func ctx(user string) context.Context {
	return plugin.WithCredentials(context.Background(), creds{user, "pw"})
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatchesRapidgatorFileLinksOnly(t *testing.T) {
	h := New()
	for _, ok := range []string{"https://rapidgator.net/file/0123456789abcdef0123456789abcdef/movie.mkv.html", "http://rg.to/file/abcdef123456", "https://www.rapidgator.asia/file/abcdef123456"} {
		if !h.Matches(u(ok)) {
			t.Errorf("%s not matched", ok)
		}
	}
	for _, bad := range []string{"https://rapidgator.net/folder/123/x", "https://example.com/file/abcdef123456", "ftp://rapidgator.net/file/abcdef123456"} {
		if h.Matches(u(bad)) {
			t.Errorf("%s matched", bad)
		}
	}
}

func TestPremiumLinkIsResolvedWithHashAndFreshDownloadAddress(t *testing.T) {
	h, logins, _ := fake(t)
	src := u("https://rapidgator.net/file/abc123def/x.html")
	r, err := h.Resolve(ctx("me@example.org"), http.DefaultClient, src)
	if err != nil || r.Name != "Big Movie.mkv" || r.Size != 1234567 || r.Hash != "md5:d41d8cd98f00b204e9800998ecf8427e" {
		t.Fatalf("%+v %v", r, err)
	}
	l, err := h.Link(ctx("me@example.org"), http.DefaultClient, src, r)
	if err != nil || l.URL != "https://pr1.rapidgator.net/dl/abc" || l.Name != r.Name {
		t.Fatalf("%+v %v", l, err)
	}
	if logins.Load() != 1 {
		t.Fatalf("the session must be reused: %d logins", logins.Load())
	}
}

func TestErrorsAreClear(t *testing.T) {
	h, _, _ := fake(t)
	src := func(id string) *url.URL { return u("https://rapidgator.net/file/" + id + "/x.html") }
	if _, err := h.Resolve(context.Background(), http.DefaultClient, src("abc123def")); err == nil || !strings.Contains(err.Error(), "Account Manager") {
		t.Fatalf("without an account the user must be told where to add one: %v", err)
	}
	if _, err := h.Resolve(ctx("wrong@example.org"), http.DefaultClient, src("abc123def")); err == nil || !strings.Contains(err.Error(), "login failed") {
		t.Fatalf("%v", err)
	}
	if _, err := h.Resolve(ctx("me@example.org"), http.DefaultClient, src("gone123")); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("%v", err)
	}
	r, _ := h.Resolve(ctx("me@example.org"), http.DefaultClient, src("abc123def"))
	_, err := h.Link(ctx("me@example.org"), http.DefaultClient, src("limit1"), r)
	if err == nil || !errorsIs(err, plugin.ErrTemporary) {
		t.Fatalf("an exceeded traffic answer is temporary: %v", err)
	}
}

func errorsIs(err, target error) bool {
	for err != nil {
		if err == target {
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func TestExpiredSessionIsRenewedOnce(t *testing.T) {
	h, logins, _ := fake(t)
	src := u("https://rapidgator.net/file/abc123def/x.html")
	if _, err := h.Resolve(ctx("me@example.org"), http.DefaultClient, src); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.sessions["me@example.org"] = session{token: "stale", at: time.Now()}
	h.mu.Unlock()
	if _, err := h.Resolve(ctx("me@example.org"), http.DefaultClient, src); err != nil {
		t.Fatalf("a rejected session must be renewed: %v", err)
	}
	if logins.Load() != 2 {
		t.Fatalf("logins: %d", logins.Load())
	}
}
