package app

import (
	"context"
	"net"
	"sort"
	"time"

	"godownloader/automation"
	"godownloader/engine"
)

type IfaceInfo struct {
	Name     string `json:"name"`
	Up       bool   `json:"up"`
	Addr     string `json:"addr"`
	Loopback bool   `json:"loopback"`
}

type VPNStatus struct {
	Interface string `json:"interface"`
	Up        bool   `json:"up"`
	Guard     bool   `json:"guard"`
	Paused    bool   `json:"paused"`
}

func (s *Service) Interfaces() []IfaceInfo {
	ifs, _ := net.Interfaces()
	out := make([]IfaceInfo, 0, len(ifs))
	for _, i := range ifs {
		info := IfaceInfo{Name: i.Name, Up: i.Flags&net.FlagUp != 0, Loopback: i.Flags&net.FlagLoopback != 0}
		if ip, err := engine.InterfaceAddr(i.Name); err == nil {
			info.Addr = ip.String()
		}
		out = append(out, info)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

func (s *Service) VPNStatus() VPNStatus {
	st := s.eng.Settings()
	v := VPNStatus{Interface: st.BindInterface, Guard: st.VPNGuard}
	if st.BindInterface != "" {
		_, err := engine.InterfaceAddr(st.BindInterface)
		v.Up = err == nil
	}
	s.cfgMu.Lock()
	v.Paused = s.vpnPaused
	s.cfgMu.Unlock()
	return v
}

func (s *Service) vpnGuardTick() {
	st := s.eng.Settings()
	s.cfgMu.Lock()
	paused := s.vpnPaused
	s.cfgMu.Unlock()
	if st.BindInterface == "" || !st.VPNGuard {
		if paused {
			s.setVPNPaused(false)
		}
		return
	}
	_, err := engine.InterfaceAddr(st.BindInterface)
	switch {
	case err != nil && !paused && s.eng.Running():
		s.setVPNPaused(true)
		s.eng.StopAll()
		s.eng.Logf("VPN guard: %v, downloads stopped", err)
		s.notifyUpdate("VPN connection lost", "Downloads were stopped because "+st.BindInterface+" is not available.")
		s.emitNotify("vpn", automation.Message{Text: "VPN interface " + st.BindInterface + " is not available, downloads were stopped"})
	case err == nil && paused:
		s.setVPNPaused(false)
		s.eng.StartAll()
		s.eng.Logf("VPN guard: %s is back, downloads resumed", st.BindInterface)
		s.notifyUpdate("VPN connection restored", "Downloads resumed.")
	}
}

func (s *Service) setVPNPaused(v bool) {
	s.cfgMu.Lock()
	s.vpnPaused = v
	s.cfgMu.Unlock()
}

func (s *Service) runVPNGuard(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.vpnGuardTick()
		}
	}
}
