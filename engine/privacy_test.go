package engine_test

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"godownloader/engine"
)

func loopbackName(t *testing.T) string {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 && i.Flags&net.FlagUp != 0 {
			return i.Name
		}
	}
	t.Skip("no loopback interface")
	return ""
}

func TestProxyRulesPickAProxyPerHost(t *testing.T) {
	data := randomBytes(5000)
	real := rangeServer(data)
	defer real.Close()
	proxy := newProxy(t, real.URL, false)
	s := engine.Settings{ProxyMode: engine.ProxyNone, ProxyRules: []engine.ProxyRule{{Host: "*.vpnonly.invalid", Proxy: proxy.URL}}}

	l, b := run(t, s, false, "http://cdn.vpnonly.invalid/a.bin")
	if l.State != engine.Finished || !bytes.Equal(b, data) || !strings.Contains(proxy.hosts(), "cdn.vpnonly.invalid") {
		t.Fatalf("the rule must send this host through the proxy: %+v %q", l, proxy.hosts())
	}

	hostname, _, _ := net.SplitHostPort(strings.TrimPrefix(real.URL, "http://"))
	s = engine.Settings{ProxyMode: engine.ProxyCustom, ProxyURL: proxy.URL, ProxyRules: []engine.ProxyRule{{Host: hostname, Proxy: "direct"}}}
	before := proxy.hosts()
	l, b = run(t, s, false, real.URL+"/direct.bin")
	if l.State != engine.Finished || !bytes.Equal(b, data) || proxy.hosts() != before {
		t.Fatalf("a direct rule must bypass the configured proxy: %+v", l)
	}
}

func TestBindingToAnInterfaceFailsClosed(t *testing.T) {
	data := randomBytes(3000)
	real := rangeServer(data)
	defer real.Close()

	l, b := run(t, engine.Settings{BindInterface: loopbackName(t)}, false, real.URL+"/bound.bin")
	if l.State != engine.Finished || !bytes.Equal(b, data) {
		t.Fatalf("download through the bound interface failed: %+v", l)
	}
	l, _ = run(t, engine.Settings{BindInterface: "vpn-missing0"}, false, real.URL+"/leak.bin")
	if l.Online || !strings.Contains(l.Error, "refusing to connect") {
		t.Fatalf("with the VPN interface missing nothing may connect: %+v", l)
	}
}

func TestDNSOverHTTPSResolvesNames(t *testing.T) {
	data := randomBytes(4000)
	real := rangeServer(data)
	defer real.Close()
	var mu sync.Mutex
	var asked []string
	doh := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var q dnsmessage.Message
		if err := q.Unpack(body); err != nil || len(q.Questions) != 1 {
			http.Error(w, "bad", 400)
			return
		}
		mu.Lock()
		asked = append(asked, q.Questions[0].Name.String())
		mu.Unlock()
		resp := dnsmessage.Message{Header: dnsmessage.Header{ID: q.ID, Response: true}, Questions: q.Questions}
		if q.Questions[0].Type == dnsmessage.TypeA {
			resp.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60}, Body: &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}}}}
		}
		out, _ := resp.Pack()
		w.Header().Set("Content-Type", "application/dns-message")
		w.Write(out)
	}))
	defer doh.Close()

	_, port, _ := net.SplitHostPort(strings.TrimPrefix(real.URL, "http://"))
	s := engine.Settings{DohURL: doh.URL + "/dns-query"}
	cfg := engine.Config{Settings: s, DoHClient: doh.Client()}
	l, b := runWith(t, cfg, "http://only-via-doh.test:"+port+"/doh.bin")
	if l.State != engine.Finished || !bytes.Equal(b, data) {
		t.Fatalf("%+v", l)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) == 0 || asked[0] != "only-via-doh.test." {
		t.Fatalf("the name was not resolved over HTTPS: %v", asked)
	}
}

func TestUserAgentRuleIsApplied(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.Header.Get("User-Agent")] = true
		mu.Unlock()
		http.ServeContent(w, r, "ua.bin", time.Time{}, bytes.NewReader(randomBytes(100)))
	}))
	defer srv.Close()
	host, _, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	run(t, engine.Settings{UARules: []engine.UARule{{Host: host, UserAgent: "MyOwnAgent/1.0"}}}, false, srv.URL+"/ua.bin")
	mu.Lock()
	defer mu.Unlock()
	if !seen["MyOwnAgent/1.0"] {
		t.Fatalf("user agents seen: %v", seen)
	}
}

func TestPrivacySettingsAreValidated(t *testing.T) {
	bad := []engine.Settings{
		{ProxyRules: []engine.ProxyRule{{Host: "", Proxy: "direct"}}},
		{ProxyRules: []engine.ProxyRule{{Host: "a.com", Proxy: "ftp://x:1"}}},
		{ProxyRules: []engine.ProxyRule{{Host: "a.com", Proxy: "http://u:p@x:1"}}},
		{UARules: []engine.UARule{{Host: "a.com", UserAgent: "x\r\nInjected: 1"}}},
		{DohURL: "http://insecure.example/dns"},
		{BindInterface: "eth0; rm -rf"},
	}
	for i, s := range bad {
		if engine.ValidatePrivacy(s) == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	good := engine.Settings{BindInterface: "wg0", DohURL: "https://dns.example/dns-query", ProxyRules: []engine.ProxyRule{{Host: ".a.com", Proxy: "socks5://127.0.0.1:1080"}, {Host: "b.com", Proxy: "direct"}}, UARules: []engine.UARule{{Host: "a.com", UserAgent: "X/1"}}}
	if err := engine.ValidatePrivacy(good); err != nil {
		t.Fatal(err)
	}
}

func TestCookieRuleIsSentToMatchingHostsOnly(t *testing.T) {
	var mu sync.Mutex
	var cookies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		cookies = append(cookies, r.Header.Get("Cookie"))
		mu.Unlock()
		http.ServeContent(w, r, "c.bin", time.Time{}, bytes.NewReader(randomBytes(100)))
	}))
	defer srv.Close()
	host, _, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	run(t, engine.Settings{CookieRules: []engine.CookieRule{{Host: host, Cookie: "clearance=abc; other=1"}, {Host: "elsewhere.example", Cookie: "no=1"}}}, false, srv.URL+"/c.bin")
	mu.Lock()
	defer mu.Unlock()
	if len(cookies) == 0 {
		t.Fatal("no request")
	}
	for _, c := range cookies {
		if c != "clearance=abc; other=1" {
			t.Fatalf("cookie header %q", c)
		}
	}
}

func TestBrowserCheckPagesGiveAClearMessage(t *testing.T) {
	for name, hdr := range map[string][2]string{"bunny": {"Cdn-Challenge", "true"}, "cloudflare": {"Cf-Mitigated", "challenge"}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(hdr[0], hdr[1])
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte("Establishing a secure connection"))
		}))
		link, _ := run(t, engine.Settings{}, false, srv.URL+"/x.bin")
		srv.Close()
		if link.Online || !strings.Contains(link.Error, "browser check") {
			t.Errorf("%s: %+v", name, link)
		}
	}
}

func TestCookieRulesAreValidated(t *testing.T) {
	for i, s := range []engine.Settings{
		{CookieRules: []engine.CookieRule{{Host: "", Cookie: "a=b"}}},
		{CookieRules: []engine.CookieRule{{Host: "a.com", Cookie: ""}}},
		{CookieRules: []engine.CookieRule{{Host: "a.com", Cookie: "a=b\r\nInjected: 1"}}},
	} {
		if engine.ValidatePrivacy(s) == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}
