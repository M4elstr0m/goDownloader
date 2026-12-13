package debrid

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"godownloader/plugin"
)

type creds map[string]string

func (c creds) Credentials(host string) (string, string, bool) {
	t, ok := c[host]
	return "", t, ok
}

func server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/rd/hosts/domains", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`["1fichier.com","rapidgator.net"]`)) })
	mux.HandleFunc("/rd/unrestrict/link", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":"bad_token","error_code":8}`))
			return
		}
		r.ParseForm()
		if r.PostForm.Get("link") == "https://rapidgator.net/file/gone" {
			w.WriteHeader(503)
			w.Write([]byte(`{"error":"hoster_unavailable","error_code":28}`))
			return
		}
		w.Write([]byte(`{"download":"https://dl.example/f.bin","filename":"f.bin","filesize":42}`))
	})
	mux.HandleFunc("/ad/hosts/domains", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"success","data":{"hosts":{"uptobox":{"domain":"uptobox.com","domains":["uptobox.com","uptostream.com"]}}}}`))
	})
	mux.HandleFunc("/ad/link/unlock", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("link") == "https://uptobox.com/limited" {
			w.Write([]byte(`{"status":"error","error":{"code":"LINK_HOST_LIMIT_REACHED","message":"limit"}}`))
			return
		}
		w.Write([]byte(`{"status":"success","data":{"link":"https://dl.example/a.zip","filename":"a.zip","filesize":7}}`))
	})
	mux.HandleFunc("/pm/services/list", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"directdl":["mega.nz"]}`)) })
	mux.HandleFunc("/pm/transfer/directdl", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"success","location":"https://dl.example/p.iso","filename":"p.iso","filesize":"99"}`))
	})
	return httptest.NewServer(mux)
}

func newHoster(t *testing.T, srv *httptest.Server, have ...string) *Hoster {
	has := map[string]bool{}
	for _, h := range have {
		has[h] = true
	}
	h := New(func(host string) bool { return has[host] })
	h.WithAPI("Real-Debrid", srv.URL+"/rd")
	h.WithAPI("AllDebrid", srv.URL+"/ad")
	h.WithAPI("Premiumize", srv.URL+"/pm")
	return h
}

func TestMatchesOnlyWithAccountAndSupportedHost(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	u := func(s string) *url.URL { x, _ := url.Parse(s); return x }
	none := newHoster(t, srv)
	if none.Matches(u("https://rapidgator.net/file/1")) {
		t.Fatal("matched without an account")
	}
	rd := newHoster(t, srv, "real-debrid.com")
	if !rd.Matches(u("https://rapidgator.net/file/1")) || !rd.Matches(u("https://www.1fichier.com/?x")) {
		t.Fatal("supported host not matched")
	}
	if rd.Matches(u("https://unknown.example/f")) || rd.Matches(u("ftp://rapidgator.net/f")) {
		t.Fatal("matched an unsupported host or scheme")
	}
	ad := newHoster(t, srv, "alldebrid.com")
	if !ad.Matches(u("https://uptostream.com/x")) || ad.Matches(u("https://rapidgator.net/file/1")) {
		t.Fatal("alldebrid host list not used")
	}
}

func TestUnlockThroughEachProvider(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	ctx := plugin.WithCredentials(context.Background(), creds{"real-debrid.com": "tok", "alldebrid.com": "tok", "premiumize.me": "tok"})
	h := newHoster(t, srv, "real-debrid.com", "alldebrid.com", "premiumize.me")
	for link, want := range map[string]plugin.Resolved{
		"https://rapidgator.net/file/1": {URL: "https://dl.example/f.bin", Name: "f.bin", Size: 42},
		"https://uptobox.com/x":         {URL: "https://dl.example/a.zip", Name: "a.zip", Size: 7},
		"https://mega.nz/file/abc":      {URL: "https://dl.example/p.iso", Name: "p.iso", Size: 99},
	} {
		u, _ := url.Parse(link)
		r, err := h.Resolve(ctx, http.DefaultClient, u)
		if err != nil || r.URL != want.URL || r.Name != want.Name || r.Size != want.Size || r.Source != link {
			t.Errorf("%s: %+v %v", link, r, err)
		}
	}
}

func TestErrorsAreClassified(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	ctx := plugin.WithCredentials(context.Background(), creds{"real-debrid.com": "tok", "alldebrid.com": "tok"})
	h := newHoster(t, srv, "real-debrid.com", "alldebrid.com")
	u, _ := url.Parse("https://rapidgator.net/file/gone")
	if _, err := h.Resolve(ctx, http.DefaultClient, u); err == nil {
		t.Fatal("no error")
	}
	u, _ = url.Parse("https://uptobox.com/limited")
	h2 := newHoster(t, srv, "alldebrid.com")
	if _, err := h2.Resolve(ctx, http.DefaultClient, u); err == nil || !isTemp(err) {
		t.Fatalf("limit should be temporary: %v", err)
	}
	bad := plugin.WithCredentials(context.Background(), creds{"real-debrid.com": "wrong"})
	u, _ = url.Parse("https://1fichier.com/?a")
	if _, err := h.Resolve(bad, http.DefaultClient, u); err == nil {
		t.Fatal("bad token accepted")
	}
	noTok := context.Background()
	if _, err := h.Resolve(noTok, http.DefaultClient, u); err == nil {
		t.Fatal("missing token accepted")
	}
}

func isTemp(err error) bool {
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
