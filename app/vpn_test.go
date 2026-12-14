package app

import (
	"net"
	"testing"
)

func TestVPNGuardStopsDownloadsWhenTheInterfaceVanishesAndResumes(t *testing.T) {
	_, svc := newAPI(t)
	loop := ""
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 && i.Flags&net.FlagUp != 0 {
			loop = i.Name
		}
	}
	if loop == "" {
		t.Skip("no loopback interface")
	}
	svc.Start()
	if !svc.Running() {
		t.Fatal("engine should be running")
	}
	if _, err := svc.UpdateSettings(map[string]any{"bindInterface": "vpn-missing0", "vpnGuard": true}); err != nil {
		t.Fatal(err)
	}
	svc.vpnGuardTick()
	if svc.Running() || !svc.VPNStatus().Paused || svc.VPNStatus().Up {
		t.Fatalf("downloads must stop when the VPN interface is gone: %+v running=%v", svc.VPNStatus(), svc.Running())
	}
	if _, err := svc.UpdateSettings(map[string]any{"bindInterface": loop}); err != nil {
		t.Fatal(err)
	}
	svc.vpnGuardTick()
	if !svc.Running() || svc.VPNStatus().Paused || !svc.VPNStatus().Up {
		t.Fatalf("downloads must resume when it returns: %+v", svc.VPNStatus())
	}
	found := false
	for _, i := range svc.Interfaces() {
		found = found || (i.Name == loop && i.Loopback && i.Up)
	}
	if !found {
		t.Fatal("interfaces list misses the loopback")
	}
	if _, err := svc.UpdateSettings(map[string]any{"bindInterface": "x; y"}); err == nil {
		t.Fatal("an invalid interface name was accepted")
	}
}
