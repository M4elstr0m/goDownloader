package browser_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"godownloader/browser"
)

// selfSignedTLSConfig returns a TLS config with a self-signed certificate for
// the given host, and a matching root pool for the client.
func selfSignedTLSConfig(t *testing.T, host string) (server *tls.Config, clientPool *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyDER, _ := x509.MarshalECPrivateKey(key)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	server = &tls.Config{Certificates: []tls.Certificate{tlsCert}}
	clientPool = x509.NewCertPool()
	clientPool.AddCert(cert)
	return server, clientPool
}

func TestWrapTransport_HTTPS(t *testing.T) {
	serverTLS, clientPool := selfSignedTLSConfig(t, "localhost")

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	srv.TLS = serverTLS
	srv.StartTLS()
	defer srv.Close()

	tr := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: clientPool},
		DialContext:     (&net.Dialer{}).DialContext,
	}
	browser.WrapTransport(tr)
	c := &http.Client{Transport: tr}

	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "ok" {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestNavigationHeaders(t *testing.T) {
	h := browser.NavigationHeaders()
	for _, required := range []string{
		"Accept", "Accept-Language", "Sec-Fetch-Dest",
		"Sec-Fetch-Mode", "Sec-Fetch-Site", "User-Agent",
	} {
		if h.Get(required) == "" {
			t.Errorf("NavigationHeaders missing %s", required)
		}
	}
	if ua := h.Get("User-Agent"); ua != browser.ChromeUA {
		t.Errorf("User-Agent = %q, want %q", ua, browser.ChromeUA)
	}
}
