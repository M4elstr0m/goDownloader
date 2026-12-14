package k2s

import (
	"errors"
	"time"

	"context"
	"encoding/json"
	"godownloader/captcha"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"godownloader/plugin"
)

type creds struct{}

func (creds) Credentials(host string) (string, string, bool) {
	if host == "k2s.cc" {
		return "me", "pw", true
	}
	return "", "", false
}

func fake(t *testing.T) (*Hoster, *atomic.Int32) {
	var logins atomic.Int32
	valid := ""
	srvURL := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		switch r.URL.Path {
		case "/api/v2/login":
			if in["username"] != "me" || in["password"] != "pw" {
				w.WriteHeader(403)
				w.Write([]byte(`{"status":"error","code":403,"message":"Invalid login or password"}`))
				return
			}
			n := logins.Add(1)
			valid = map[int32]string{1: "T1", 2: "T2"}[n]
			w.Write([]byte(`{"status":"success","code":200,"auth_token":"` + valid + `"}`))
		case "/api/v2/getfilesinfo":
			w.Write([]byte(`{"status":"success","code":200,"files":[{"id":"abcd1234","name":"Movie.mkv","size":"5000","md5":"d41d8cd98f00b204e9800998ecf8427e","is_available":true},{"id":"gone5678","is_available":false,"name":"x"}]}`))
		case "/api/v2/requestcaptcha":
			w.Write([]byte(`{"status":"success","code":200,"challenge":"ch1","captcha_url":"` + srvURL + `/pic.jpg"}`))
		case "/pic.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("\xff\xd8fakejpeg"))
		case "/api/v2/geturl":
			if in["captcha_challenge"] == "ch1" {
				if in["captcha_response"] != "abc12" {
					w.WriteHeader(406)
					w.Write([]byte(`{"status":"error","code":406,"message":"Invalid captcha"}`))
					return
				}
				w.Write([]byte(`{"status":"success","code":200,"free_download_key":"key9","time_wait":30}`))
				return
			}
			if in["free_download_key"] == "key9" {
				w.Write([]byte(`{"status":"success","code":200,"url":"https://free.k2s.cc/get/free1"}`))
				return
			}
			if in["auth_token"] != valid {
				w.WriteHeader(401)
				w.Write([]byte(`{"status":"error","code":401,"message":"Unauthorized"}`))
				return
			}
			if in["file_id"] == "capt1234" {
				w.Write([]byte(`{"status":"success","code":200,"free_download_key":"k","time_wait":30}`))
				return
			}
			w.Write([]byte(`{"status":"success","code":200,"url":"https://dl.k2s.cc/get/zzz"}`))
		}
	}))
	srvURL = srv.URL
	t.Cleanup(srv.Close)
	return &Hoster{APIBase: func(string) string { return srv.URL + "/api/v2" }, sessions: map[string]session{}, Wait: func(context.Context, time.Duration) error { return nil }}, &logins
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatchesTheWholeFamily(t *testing.T) {
	h := New()
	for _, ok := range []string{"https://k2s.cc/file/abcd1234/Movie.mkv", "https://keep2share.cc/file/abcd1234", "https://fboom.me/file/abcd1234/x", "https://tezfiles.com/file/abcd1234", "https://www.fileboom.me/file/abcd1234"} {
		if !h.Matches(u(ok)) {
			t.Errorf("%s", ok)
		}
	}
	for _, bad := range []string{"https://k2s.cc/folder/abc", "https://example.com/file/abcd1234", "https://k2s.cc/"} {
		if h.Matches(u(bad)) {
			t.Errorf("%s", bad)
		}
	}
}

func TestInfoNeedsNoAccountAndDownloadNeedsPremium(t *testing.T) {
	h, logins := fake(t)
	src := u("https://k2s.cc/file/abcd1234/Movie.mkv")
	r, err := h.Resolve(context.Background(), http.DefaultClient, src)
	if err != nil || r.Name != "Movie.mkv" || r.Size != 5000 || r.Hash != "md5:d41d8cd98f00b204e9800998ecf8427e" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u("https://k2s.cc/file/gone5678")); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("%v", err)
	}
	ctx := plugin.WithCredentials(context.Background(), creds{})
	l, err := h.Link(ctx, http.DefaultClient, src, r)
	if err != nil || l.URL != "https://dl.k2s.cc/get/zzz" {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := h.Link(ctx, http.DefaultClient, u("https://k2s.cc/file/capt1234"), r); err == nil || !strings.Contains(err.Error(), "premium") {
		t.Fatalf("a free-download answer means no premium: %v", err)
	}
	if logins.Load() != 1 {
		t.Fatalf("session must be reused: %d", logins.Load())
	}
}

func TestRejectedSessionIsRenewedOnce(t *testing.T) {
	h, logins := fake(t)
	ctx := plugin.WithCredentials(context.Background(), creds{})
	src := u("https://k2s.cc/file/abcd1234/Movie.mkv")
	r := &plugin.Resolved{Name: "x"}
	if _, err := h.Link(ctx, http.DefaultClient, src, r); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.sessions["k2s.cc|me"] = session{"stale", h.sessions["k2s.cc|me"].at}
	h.mu.Unlock()
	if _, err := h.Link(ctx, http.DefaultClient, src, r); err != nil || logins.Load() != 2 {
		t.Fatalf("%v logins=%d", err, logins.Load())
	}
}

type fixedSolver struct{ answer string }

func (f fixedSolver) Solve(ctx context.Context, c captcha.Challenge) (string, error) {
	if c.Kind != "image" || !strings.HasPrefix(c.Image, "data:image/jpeg;base64,") {
		return "", errors.New("unexpected challenge")
	}
	return f.answer, nil
}

func TestFreeDownloadUsesTheCaptchaWindowAndTheWait(t *testing.T) {
	h, _ := fake(t)
	src := u("https://k2s.cc/file/abcd1234/Movie.mkv")
	r := &plugin.Resolved{Name: "Movie.mkv"}
	waited := time.Duration(0)
	h.Wait = func(_ context.Context, d time.Duration) error { waited = d; return nil }
	l, err := h.Link(captcha.WithSolver(context.Background(), fixedSolver{"abc12"}), http.DefaultClient, src, r)
	if err != nil || l.URL != "https://free.k2s.cc/get/free1" || waited != 30*time.Second {
		t.Fatalf("%+v %v waited %v", l, err, waited)
	}
	_, err = h.Link(captcha.WithSolver(context.Background(), fixedSolver{"wrong"}), http.DefaultClient, src, r)
	if !errors.Is(err, plugin.ErrTemporary) {
		t.Fatalf("a wrong captcha is retried later: %v", err)
	}
	if _, err := h.Link(context.Background(), http.DefaultClient, src, r); err == nil {
		t.Fatal("without any solver the free download cannot continue")
	}
}
