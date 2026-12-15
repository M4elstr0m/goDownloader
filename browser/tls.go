// Package browser provides an http.Transport that mimics Chrome's TLS and
// navigation fingerprints, and a chromedp-based fallback for JS-rendered pages.
package browser

import (
	"context"
	"crypto/x509"
	"net"
	"net/http"

	utls "github.com/refraction-networking/utls"
)

// chromeSpecHTTP1 returns a fresh Chrome TLS spec with h2 removed from ALPN.
// A fresh copy is built each call because utls.ApplyPreset mutates the spec's
// extension objects in place, so sharing one spec across connections corrupts it.
// Go's http.Transport cannot handle h2 from a *utls.UConn (it only reads ALPN
// from *tls.Conn), so we limit negotiation to http/1.1. JA3 is unaffected: JA3
// hashes extension type numbers, not the values inside each extension.
func chromeSpecHTTP1() (*utls.ClientHelloSpec, error) {
	spec, err := utls.UTLSIdToSpec(utls.HelloChrome_Auto)
	if err != nil {
		return nil, err
	}
	for i, ext := range spec.Extensions {
		if alpn, ok := ext.(*utls.ALPNExtension); ok {
			alpn.AlpnProtocols = []string{"http/1.1"}
			spec.Extensions[i] = alpn
			break
		}
	}
	return &spec, nil
}

// WrapTransport replaces the TLS dialer of tr with Chrome's TLS ClientHello
// fingerprint (utls HelloChrome_Auto). tr.DialContext must already be set
// to the desired TCP dialer; tr.DialTLSContext must be nil.
//
// The existing tr.TLSClientConfig.RootCAs (if any) is preserved for
// certificate verification. For connections through a CONNECT proxy, the
// standard TLS path is used (Go does not expose the tunnel to DialTLSContext).
func WrapTransport(tr *http.Transport) {
	origDial := tr.DialContext
	var rootCAs *x509.CertPool
	if tr.TLSClientConfig != nil {
		rootCAs = tr.TLSClientConfig.RootCAs
	}
	tr.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		raw, err := origDial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		host, _, _ := net.SplitHostPort(addr)
		cfg := &utls.Config{
			ServerName:   host,
			OmitEmptyPsk: true,
		}
		if rootCAs != nil {
			cfg.RootCAs = rootCAs
		}
		var c *utls.UConn
		if spec, serr := chromeSpecHTTP1(); serr == nil {
			c = utls.UClient(raw, cfg, utls.HelloCustom)
			if err := c.ApplyPreset(spec); err != nil {
				raw.Close()
				return nil, err
			}
		} else {
			c = utls.UClient(raw, cfg, utls.HelloChrome_Auto)
		}
		if err := c.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, err
		}
		return c, nil
	}
}

// NavigationHeaders returns the HTTP headers Chrome sends when navigating to
// a page (address-bar or link click, same-origin). Set them on requests that
// fetch HTML pages to avoid bot-detection based on header absence.
func NavigationHeaders() http.Header {
	h := make(http.Header)
	h.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7")
	h.Set("Accept-Language", "en-US,en;q=0.9")
	h.Set("Sec-Fetch-Dest", "document")
	h.Set("Sec-Fetch-Mode", "navigate")
	h.Set("Sec-Fetch-Site", "none")
	h.Set("Sec-Fetch-User", "?1")
	h.Set("Upgrade-Insecure-Requests", "1")
	h.Set("Cache-Control", "max-age=0")
	h.Set("User-Agent", ChromeUA)
	return h
}

// ChromeUA is a recent Chrome user-agent string on Linux.
const ChromeUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
