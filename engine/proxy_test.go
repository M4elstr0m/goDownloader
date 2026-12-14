package engine_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"godownloader/engine"
)

type recordingProxy struct {
	*httptest.Server
	mu    sync.Mutex
	seen  []string
	auths []string
}

func newProxy(t *testing.T, realTarget string, requireAuth bool) *recordingProxy {
	p := &recordingProxy{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.seen = append(p.seen, r.URL.Host)
		p.auths = append(p.auths, r.Header.Get("Proxy-Authorization"))
		p.mu.Unlock()
		if requireAuth && r.Header.Get("Proxy-Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte("pu:pp")) {
			w.Header().Set("Proxy-Authenticate", `Basic realm="p"`)
			http.Error(w, "auth", http.StatusProxyAuthRequired)
			return
		}
		out, _ := http.NewRequest(r.Method, realTarget+r.URL.Path, nil)
		out.Header = r.Header.Clone()
		out.Header.Del("Proxy-Authorization")
		resp, err := http.DefaultTransport.RoundTrip(out)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		defer resp.Body.Close()
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *recordingProxy) hosts() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.seen, ",")
}

type creds struct{}

func (creds) Credentials(host string) (string, string, bool) { return "pu", "pp", true }

func run(t *testing.T, s engine.Settings, accounts bool, rawURL string) (engine.Link, []byte) {
	cfg := engine.Config{Settings: s}
	if accounts {
		cfg.Accounts = creds{}
	}
	return runWith(t, cfg, rawURL)
}

func runWith(t *testing.T, cfg engine.Config, rawURL string) (engine.Link, []byte) {
	dir := t.TempDir()
	cfg.Settings.DownloadDir = dir
	cfg.Registry = directRegistry()
	cfg.RetryDelays = []time.Duration{time.Millisecond}
	e := engine.New(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	got := e.Grab(ctx, []string{rawURL}, engine.Options{})
	if !got[0].Online {
		return got[0], nil
	}
	e.Commit([]int{got[0].ID}, true)
	waitIdle(t, e)
	l := e.Links()[0]
	b, _ := os.ReadFile(filepath.Join(dir, l.Name))
	return l, b
}

func TestDownloadsGoThroughTheConfiguredProxy(t *testing.T) {
	data := randomBytes(200_000)
	real := rangeServer(data)
	defer real.Close()
	proxy := newProxy(t, real.URL, false)

	l, b := run(t, engine.Settings{ProxyMode: engine.ProxyCustom, ProxyURL: proxy.URL}, false, "http://files.invalid/via-proxy.bin")
	if l.State != engine.Finished || !bytes.Equal(b, data) {
		t.Fatalf("%+v", l)
	}
	if !strings.Contains(proxy.hosts(), "files.invalid") {
		t.Fatalf("requests did not pass the proxy: %q", proxy.hosts())
	}
}

func TestProxyCredentialsComeFromTheAccountManager(t *testing.T) {
	data := randomBytes(1000)
	real := rangeServer(data)
	defer real.Close()
	proxy := newProxy(t, real.URL, true)
	s := engine.Settings{ProxyMode: engine.ProxyCustom, ProxyURL: proxy.URL}

	if l, _ := run(t, s, false, "http://files.invalid/auth.bin"); l.Online {
		t.Fatal("without credentials the proxy must refuse")
	}
	l, b := run(t, s, true, "http://files.invalid/auth.bin")
	if l.State != engine.Finished || !bytes.Equal(b, data) {
		t.Fatalf("%+v", l)
	}
}

func TestBypassListAndNoProxyMode(t *testing.T) {
	data := randomBytes(1000)
	real := rangeServer(data)
	defer real.Close()
	proxy := newProxy(t, "http://127.0.0.1:1", false)
	host := strings.TrimPrefix(real.URL, "http://")
	hostname, _, _ := strings.Cut(host, ":")

	l, b := run(t, engine.Settings{ProxyMode: engine.ProxyCustom, ProxyURL: proxy.URL, ProxyBypass: hostname}, false, real.URL+"/direct.bin")
	if l.State != engine.Finished || !bytes.Equal(b, data) || proxy.hosts() != "" {
		t.Fatalf("bypassed hosts must connect directly: %+v proxy saw %q", l, proxy.hosts())
	}
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("http_proxy", proxy.URL)
	l, b = run(t, engine.Settings{ProxyMode: engine.ProxyNone}, false, real.URL+"/none.bin")
	if l.State != engine.Finished || !bytes.Equal(b, data) || proxy.hosts() != "" {
		t.Fatalf("mode none ignores the environment: %+v %q", l, proxy.hosts())
	}
}

func TestValidateProxy(t *testing.T) {
	good := []string{"http://p:3128", "socks5://127.0.0.1:1080", "https://proxy.example:8443"}
	for _, u := range good {
		if err := engine.ValidateProxy(engine.Settings{ProxyMode: engine.ProxyCustom, ProxyURL: u}); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	for _, u := range []string{"p:3128", "ftp://p:21", "http://user:secret@p:3128", "://x"} {
		if err := engine.ValidateProxy(engine.Settings{ProxyMode: engine.ProxyCustom, ProxyURL: u}); err == nil {
			t.Errorf("%q must be refused", u)
		}
	}
	if err := engine.ValidateProxy(engine.Settings{ProxyMode: engine.ProxySystem, ProxyURL: "garbage"}); err != nil {
		t.Error("the URL is ignored unless the mode is custom")
	}
	_ = url.Parse
}
