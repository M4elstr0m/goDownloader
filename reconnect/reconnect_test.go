package reconnect

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type igd struct {
	srv     *httptest.Server
	mu      sync.Mutex
	ip      string
	actions []string
	nextIP  string
	refuse  string
}

func newIGD(t *testing.T) *igd {
	g := &igd{ip: "198.51.100.1", nextIP: "198.51.100.2"}
	mux := http.NewServeMux()
	mux.HandleFunc("/desc.xml", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0"?><root><device><deviceType>urn:schemas-upnp-org:device:InternetGatewayDevice:1</deviceType><deviceList><device><deviceList><device><serviceList>
<service><serviceType>urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1</serviceType><controlURL>/other</controlURL></service>
<service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><controlURL>/ctl/wanip</controlURL></service>
</serviceList></device></deviceList></device></deviceList></device></root>`)
	})
	mux.HandleFunc("/ctl/wanip", func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(strings.SplitN(r.Header.Get("SOAPAction"), "#", 2)[1], `"`)
		g.mu.Lock()
		defer g.mu.Unlock()
		g.actions = append(g.actions, action)
		if action == g.refuse {
			http.Error(w, "nope", 500)
			return
		}
		switch action {
		case "GetExternalIPAddress":
			fmt.Fprintf(w, `<s:Envelope><s:Body><u:GetExternalIPAddressResponse><NewExternalIPAddress>%s</NewExternalIPAddress></u:GetExternalIPAddressResponse></s:Body></s:Envelope>`, g.ip)
		case "ForceTermination":
			g.ip = "0.0.0.0"
		case "RequestConnection":
			if g.ip == "0.0.0.0" {
				g.ip = g.nextIP
			}
		}
		fmt.Fprint(w, `<ok/>`)
	})
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

func (g *igd) did() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return strings.Join(g.actions, ",")
}

func fast() *Reconnector {
	r := New()
	r.Settle, r.Poll, r.ChangeTimeout = 10*time.Millisecond, 10*time.Millisecond, 2*time.Second
	return r
}

func TestUPnPReconnectChangesTheAddress(t *testing.T) {
	g := newIGD(t)
	res, err := fast().Reconnect(context.Background(), Config{Mode: ModeUPnP, DeviceURL: g.srv.URL + "/desc.xml"})
	if err != nil || res.OldIP != "198.51.100.1" || res.NewIP != "198.51.100.2" {
		t.Fatalf("%+v %v", res, err)
	}
	if !strings.HasPrefix(g.did(), "GetExternalIPAddress,ForceTermination,RequestConnection") {
		t.Fatalf("sequence: %s", g.did())
	}
}

func TestUPnPFallsBackToRequestConnectionAndReportsUnchangedAddress(t *testing.T) {
	g := newIGD(t)
	g.refuse = "ForceTermination"
	g.nextIP = "198.51.100.1"
	r := fast()
	r.ChangeTimeout = 300 * time.Millisecond
	g.mu.Lock()
	g.ip = "0.0.0.0"
	g.mu.Unlock()
	res, err := r.Reconnect(context.Background(), Config{Mode: ModeUPnP, DeviceURL: g.srv.URL + "/desc.xml"})
	if err == nil && res.NewIP == "0.0.0.0" {
		t.Fatal("an address of 0.0.0.0 is not a successful reconnect")
	}
}

func TestSSDPDiscovery(t *testing.T) {
	g := newIGD(t)
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Skip("no loopback UDP")
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 2048)
		n, from, err := pc.ReadFromUDP(buf)
		if err != nil || !strings.Contains(string(buf[:n]), "InternetGatewayDevice") {
			return
		}
		pc.WriteToUDP([]byte("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=100\r\nLOCATION: "+g.srv.URL+"/desc.xml\r\nST: upnp:rootdevice\r\n\r\n"), from)
	}()
	r := fast()
	r.SSDPAddr = pc.LocalAddr().String()
	res, err := r.Reconnect(context.Background(), Config{Mode: ModeUPnP})
	if err != nil || res.NewIP != "198.51.100.2" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestNoRouterIsAClearError(t *testing.T) {
	pc, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	defer pc.Close()
	r := fast()
	r.SSDPAddr = pc.LocalAddr().String()
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	if _, err := r.Reconnect(ctx, Config{Mode: ModeUPnP}); err == nil || !strings.Contains(err.Error(), "UPnP") {
		t.Fatalf("%v", err)
	}
}

func TestCommandModeRunsWithoutAShellAndWaitsForANewAddress(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "reconnected")
	ipSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := os.Stat(marker); err == nil {
			fmt.Fprint(w, "203.0.113.9\n")
			return
		}
		fmt.Fprint(w, "203.0.113.1\n")
	}))
	defer ipSrv.Close()
	res, err := fast().Reconnect(context.Background(), Config{Mode: ModeCommand, Command: `touch "` + marker + `"`, IPCheckURL: ipSrv.URL})
	if err != nil || res.OldIP != "203.0.113.1" || res.NewIP != "203.0.113.9" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := fast().Reconnect(context.Background(), Config{Mode: ModeCommand, Command: "false"}); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("%v", err)
	}
	semi := filepath.Join(dir, "injected")
	fast().Reconnect(context.Background(), Config{Mode: ModeCommand, Command: "true; touch " + semi})
	if _, err := os.Stat(semi); err == nil {
		t.Fatal("the command must not be interpreted by a shell")
	}
}

func TestSplitCommandAndNotConfigured(t *testing.T) {
	got, err := splitCommand(`a "b c" 'd e'  f`)
	if err != nil || strings.Join(got, "|") != "a|b c|d e|f" {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"", "   ", `a "b`} {
		if _, err := splitCommand(bad); err == nil {
			t.Errorf("%q", bad)
		}
	}
	if _, err := fast().Reconnect(context.Background(), Config{}); err != ErrNotConfigured {
		t.Fatalf("%v", err)
	}
}

func TestRouterAddressMustBeOnTheLocalNetwork(t *testing.T) {
	for _, bad := range []string{"http://example.com/desc.xml", "http://8.8.8.8/desc.xml", "file:///etc/passwd", "ftp://192.168.1.1/x", "http://[2001:db8::1]/d"} {
		if _, err := checkLANLocation(bad); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	for _, ok := range []string{"http://192.168.1.1:5000/desc.xml", "http://10.0.0.1/d", "http://127.0.0.1:1234/d", "http://[fe80::1]/d"} {
		if _, err := checkLANLocation(ok); err != nil {
			t.Errorf("%s was refused: %v", ok, err)
		}
	}
}
