package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"godownloader/plugin"
)

type ProxyRule struct {
	Host  string `json:"host"`
	Proxy string `json:"proxy"`
}

type CookieRule struct {
	Host   string `json:"host"`
	Cookie string `json:"cookie"`
}

var ErrBrowserCheck = errors.New("the site asks for a browser check that goDownloader does not solve. Pass the check in your normal browser, then add that browser's cookies and user agent for this host in Settings, Privacy")

type UARule struct {
	Host      string `json:"host"`
	UserAgent string `json:"userAgent"`
}

const maxRules = 100

func hostMatches(host, pattern string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if pattern == "" {
		return false
	}
	pattern = strings.TrimPrefix(pattern, "*")
	if strings.HasPrefix(pattern, ".") {
		return host == pattern[1:] || strings.HasSuffix(host, pattern)
	}
	return host == pattern
}

func ValidatePrivacy(s Settings) error {
	if len(s.ProxyRules) > maxRules || len(s.UARules) > maxRules {
		return errors.New("too many rules")
	}
	for i, r := range s.ProxyRules {
		if strings.TrimSpace(r.Host) == "" {
			return fmt.Errorf("proxy rule %d needs a host", i+1)
		}
		if strings.EqualFold(strings.TrimSpace(r.Proxy), "direct") {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(r.Proxy))
		if err != nil || u.Host == "" {
			return fmt.Errorf("proxy rule %d: enter scheme://host:port or direct", i+1)
		}
		switch u.Scheme {
		case "http", "https", "socks5", "socks5h":
		default:
			return fmt.Errorf("proxy rule %d: scheme must be http, https, socks5 or socks5h", i+1)
		}
		if _, has := u.User.Password(); has {
			return fmt.Errorf("proxy rule %d: add the proxy password as an account for the proxy host, not in the URL", i+1)
		}
	}
	for i, r := range s.UARules {
		if strings.TrimSpace(r.Host) == "" || strings.TrimSpace(r.UserAgent) == "" {
			return fmt.Errorf("user agent rule %d needs a host and a value", i+1)
		}
		if strings.ContainsAny(r.UserAgent, "\r\n\x00") || len(r.UserAgent) > 300 {
			return fmt.Errorf("user agent rule %d has invalid characters", i+1)
		}
	}
	if len(s.CookieRules) > maxRules {
		return errors.New("too many rules")
	}
	for i, r := range s.CookieRules {
		if strings.TrimSpace(r.Host) == "" || strings.TrimSpace(r.Cookie) == "" {
			return fmt.Errorf("cookie rule %d needs a host and a value", i+1)
		}
		if strings.ContainsAny(r.Cookie, "\r\n\x00") || len(r.Cookie) > 8192 {
			return fmt.Errorf("cookie rule %d has invalid characters", i+1)
		}
	}
	if s.DohURL != "" {
		u, err := url.Parse(s.DohURL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return errors.New("the DNS over HTTPS address must start with https://")
		}
	}
	if s.BindInterface != "" && !interfaceName.MatchString(s.BindInterface) {
		return errors.New("invalid network interface name")
	}
	return nil
}

func InterfaceAddr(name string) (net.IP, error) {
	ifc, err := net.InterfaceByName(name)
	if err != nil {
		return nil, fmt.Errorf("network interface %q does not exist, refusing to connect outside of it", name)
	}
	if ifc.Flags&net.FlagUp == 0 {
		return nil, fmt.Errorf("network interface %q is down, refusing to connect outside of it", name)
	}
	addrs, _ := ifc.Addrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			if v4 := ipn.IP.To4(); v4 != nil && !v4.IsLinkLocalUnicast() {
				return v4, nil
			}
		}
	}
	return nil, fmt.Errorf("network interface %q has no IPv4 address, refusing to connect outside of it", name)
}

func (e *Engine) dialer(s Settings) (*net.Dialer, error) {
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	if s.BindInterface != "" {
		ip, err := InterfaceAddr(s.BindInterface)
		if err != nil {
			return nil, err
		}
		d.LocalAddr = &net.TCPAddr{IP: ip}
		d.Control = bindDevice(s.BindInterface)
	}
	return d, nil
}

func (e *Engine) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	e.mu.Lock()
	s := e.settings
	e.mu.Unlock()
	d, err := e.dialer(s)
	if err != nil {
		return nil, err
	}
	if s.DohURL != "" {
		host, port, err := net.SplitHostPort(addr)
		if err == nil && net.ParseIP(host) == nil {
			ips, err := e.doh(s).lookup(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("DNS over HTTPS lookup of %s failed: %w", host, err)
			}
			var last error
			for _, ip := range ips {
				if d.LocalAddr != nil && ip.To4() == nil {
					continue
				}
				c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return c, nil
				}
				last = err
			}
			if last == nil {
				last = errors.New("no usable address")
			}
			return nil, last
		}
	}
	return d.DialContext(ctx, network, addr)
}

type uaTransport struct {
	base http.RoundTripper
	e    *Engine
}

func (t *uaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.e.mu.Lock()
	uaRules, cookieRules := t.e.settings.UARules, t.e.settings.CookieRules
	t.e.mu.Unlock()
	host := req.URL.Hostname()
	for _, r := range uaRules {
		if hostMatches(host, r.Host) {
			req = req.Clone(req.Context())
			req.Header.Set("User-Agent", r.UserAgent)
			break
		}
	}
	for _, r := range cookieRules {
		if hostMatches(host, r.Host) {
			req = req.Clone(req.Context())
			if have := req.Header.Get("Cookie"); have != "" {
				req.Header.Set("Cookie", have+"; "+r.Cookie)
			} else {
				req.Header.Set("Cookie", r.Cookie)
			}
			break
		}
	}
	resp, err := t.base.RoundTrip(req)
	if err == nil && resp.StatusCode == http.StatusForbidden && (resp.Header.Get("Cdn-Challenge") == "true" || strings.EqualFold(resp.Header.Get("Cf-Mitigated"), "challenge")) {
		resp.Body.Close()
		return nil, ErrBrowserCheck
	}
	return resp, err
}

// withBind tells plugins that open their own sockets (torrent peers) which address they must use.
func (e *Engine) withBind(ctx context.Context) context.Context {
	e.mu.Lock()
	name := e.settings.BindInterface
	e.mu.Unlock()
	if name == "" {
		return ctx
	}
	ip, err := InterfaceAddr(name)
	if err != nil {
		return plugin.WithOption(ctx, "bind-error", err.Error())
	}
	return plugin.WithOption(ctx, "bind-ip", ip.String())
}
