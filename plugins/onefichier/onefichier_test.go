package onefichier

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"godownloader/plugin"
)

type creds map[string]string

func (c creds) Credentials(host string) (string, string, bool) {
	t, ok := c[host]
	return "", t, ok
}

func fake(t *testing.T, mode string) (*Hoster, *httptest.Server) {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/check_links.pl", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		link := r.PostForm.Get("links[]")
		switch {
		case strings.HasSuffix(link, "?abcde12345"):
			w.Write([]byte(link + ";report.zip;2048\n"))
		case strings.HasSuffix(link, "?private1234"):
			w.Write([]byte(link + ";;;PRIVATE\n"))
		default:
			w.Write([]byte(link + ";;;NOT FOUND\n"))
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery == "abcde12345" && r.Method == http.MethodGet {
			switch mode {
			case "hotlink":
				w.Header().Set("Content-Type", "application/zip")
				w.Header().Set("Content-Disposition", `attachment; filename="report.zip"`)
				w.Write([]byte("PK"))
			case "wait":
				w.Write([]byte(`<html>You must wait 12 minutes between each downloads</html>`))
			default:
				w.Write([]byte(`<html><form action="/?abcde12345" method="post"><input type="hidden" name="t" value="tok"><input type="checkbox" name="save" value="1"><input type="submit" value="Free Download"></form></html>`))
			}
			return
		}
		if r.Method == http.MethodPost {
			r.ParseForm()
			if r.PostForm.Get("t") != "tok" || r.PostForm.Get("did") != "1" || r.PostForm.Has("save") {
				http.Error(w, "bad form", 400)
				return
			}
			if mode == "slots" {
				w.Write([]byte(`<html>No free slots available</html>`))
				return
			}
			w.Write([]byte(`<html><a href="` + srv.URL + `/dl/xyz?x=1&amp;y=2" class="ok">Click here to download the file</a></html>`))
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/v1/download/get_token.cgi", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer KEY" {
			w.WriteHeader(403)
			w.Write([]byte(`{"status":"KO","message":"Invalid API key"}`))
			return
		}
		w.Write([]byte(`{"status":"OK","url":"https://a-1.1fichier.com/c123456"}`))
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Hoster{Site: srv.URL, API: srv.URL + "/v1"}, srv
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatchesRealHostsAndIDs(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://1fichier.com/?abcde12345":    true,
		"http://www.1fichier.com/?abcde12345": true,
		"https://alterupload.com/?abcde12345": true,
		"https://1fichier.com/":               false,
		"https://1fichier.com/?ab":            false,
		"https://example.com/?abcde12345":     false,
		"ftp://1fichier.com/?abcde12345":      false,
	} {
		if got := h.Matches(u(raw)); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}

func TestResolveUsesTheLinkCheckEndpoint(t *testing.T) {
	h, _ := fake(t, "")
	r, err := h.Resolve(context.Background(), http.DefaultClient, u("https://1fichier.com/?abcde12345"))
	if err != nil || r.Name != "report.zip" || r.Size != 2048 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err := h.Resolve(context.Background(), http.DefaultClient, u("https://1fichier.com/?private1234")); err != nil || r.Name != "private1234" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u("https://1fichier.com/?gone123456")); err == nil {
		t.Fatal("deleted file resolved")
	}
}

func TestFreeFlowPostsTheFormAndFindsTheLink(t *testing.T) {
	h, srv := fake(t, "")
	r, err := h.Link(context.Background(), http.DefaultClient, u("https://1fichier.com/?abcde12345"), &plugin.Resolved{Name: "report.zip", Size: 2048})
	if err != nil || r.URL != srv.URL+"/dl/xyz?x=1&y=2" || r.Name != "report.zip" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestHotlinkedFilesNeedNoForm(t *testing.T) {
	h, srv := fake(t, "hotlink")
	r, err := h.Link(context.Background(), http.DefaultClient, u("https://1fichier.com/?abcde12345"), &plugin.Resolved{})
	if err != nil || r.URL != srv.URL+"/?abcde12345" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestWaitsAndSlotsAreTemporaryErrors(t *testing.T) {
	h, _ := fake(t, "wait")
	_, err := h.Link(context.Background(), http.DefaultClient, u("https://1fichier.com/?abcde12345"), &plugin.Resolved{})
	if err == nil || !strings.Contains(err.Error(), "12 minutes") || !isIPBlocked(err) {
		t.Fatalf("%v", err)
	}
	h2, _ := fake(t, "slots")
	_, err = h2.Link(context.Background(), http.DefaultClient, u("https://1fichier.com/?abcde12345"), &plugin.Resolved{})
	if err == nil || !isTemp(err) {
		t.Fatalf("%v", err)
	}
}

func TestAccountUsesTheAPIToken(t *testing.T) {
	h, _ := fake(t, "")
	ctx := plugin.WithCredentials(context.Background(), creds{"1fichier.com": "KEY"})
	r, err := h.Link(ctx, http.DefaultClient, u("https://1fichier.com/?abcde12345"), &plugin.Resolved{Name: "report.zip"})
	if err != nil || r.URL != "https://a-1.1fichier.com/c123456" {
		t.Fatalf("%+v %v", r, err)
	}
	bad := plugin.WithCredentials(context.Background(), creds{"1fichier.com": "NOPE"})
	if _, err := h.Link(bad, http.DefaultClient, u("https://1fichier.com/?abcde12345"), &plugin.Resolved{}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("%v", err)
	}
}

func unwrap(err error, target error) bool {
	for e := err; e != nil; {
		if e == target {
			return true
		}
		x, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = x.Unwrap()
	}
	return false
}

func isTemp(err error) bool      { return unwrap(err, plugin.ErrTemporary) }
func isIPBlocked(err error) bool { return unwrap(err, plugin.ErrIPBlocked) }
