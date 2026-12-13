package xfs

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func yetiSite(t *testing.T) (*httptest.Server, *Yeti) {
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/Abc123xyz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><head><title>Download Report.pdf - Site</title></head><body>Size: 3.2 MB <script>dlTimer({"time":2,"link":"%s/Abc123xyz/page?pt=tok"});</script></body></html>`, srv.URL)
	})
	mux.HandleFunc("/Abc123xyz/page", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprintf(w, `<html><form method="POST" action="%s/Abc123xyz/page?pt=tok"><input type="hidden" name="submitted" value="1"><input type="hidden" name="d" value="1"><div class="g-recaptcha" data-sitekey="6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI"></div></form></html>`, srv.URL)
			return
		}
		r.ParseForm()
		if r.PostForm.Get("g-recaptcha-response") != "TOKEN-OK" || r.PostForm.Get("submitted") != "1" {
			fmt.Fprint(w, `<html>Wrong captcha</html>`)
			return
		}
		fmt.Fprintf(w, `<html><script>openUrl('%s/files/Report.pdf?download_token=T0k3n');</script></html>`, srv.URL)
	})
	mux.HandleFunc("/Gone123abc", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html>This file has been removed.</html>`)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	host, _ := url.Parse(srv.URL)
	return srv, &Yeti{Hosts: map[string]bool{host.Hostname(): true}}
}

func TestYetiShareFullFlow(t *testing.T) {
	srv, y := yetiSite(t)
	var waits []time.Duration
	y.Sleep = func(ctx context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	src := u(srv.URL + "/Abc123xyz")
	if !y.Matches(src) || y.Matches(u(srv.URL+"/login")) {
		t.Fatal("matching")
	}
	r, err := y.Resolve(context.Background(), http.DefaultClient, src)
	if err != nil || r.Name != "Report.pdf" || r.Size != int64(3.2*float64(1<<20)) {
		t.Fatalf("%+v %v", r, err)
	}
	sv := &solver{}
	out, err := y.Link(ctxWith(sv), http.DefaultClient, src, r)
	if err != nil || out.URL != srv.URL+"/files/Report.pdf?download_token=T0k3n" {
		t.Fatalf("%+v %v", out, err)
	}
	if len(waits) != 1 || waits[0] != 2*time.Second {
		t.Fatalf("%v", waits)
	}
	if len(sv.challenges) != 1 || sv.challenges[0].Kind != "recaptcha2" {
		t.Fatalf("%+v", sv.challenges)
	}
	if _, err := y.Resolve(context.Background(), http.DefaultClient, u(srv.URL+"/Gone123abc")); err == nil || !strings.Contains(err.Error(), "removed") {
		t.Fatalf("%v", err)
	}
}

func TestYetiGeneratedHosts(t *testing.T) {
	y := NewYeti()
	if len(yetiDomains) < 30 {
		t.Fatalf("host list looks truncated: %d", len(yetiDomains))
	}
	if !y.Matches(u("https://" + yetiDomains[0] + "/Abc123xyz")) {
		t.Fatal("generated hosts must match")
	}
}
