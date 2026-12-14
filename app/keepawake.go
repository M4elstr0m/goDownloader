package app

import (
	"errors"
	"os/exec"
	"runtime"
	"sync"
)

type Inhibitor func() (release func(), err error)

func systemInhibitor() (func(), error) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("systemd-inhibit", "--what=sleep:idle", "--who=goDownloader", "--why=Downloads are running", "--mode=block", "sleep", "infinity")
	case "darwin":
		cmd = exec.Command("caffeinate", "-i")
	case "windows":
		return windowsInhibit()
	default:
		return nil, errors.New("keeping the computer awake is not supported on this system")
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	return func() {
		cmd.Process.Kill()
		<-done
	}, nil
}

type awakeState struct {
	mu      sync.Mutex
	release func()
	warned  bool
}

func (s *Service) SetInhibitor(f Inhibitor) { s.inhibit = f }

func (s *Service) updateKeepAwake() {
	want := s.eng.Settings().KeepAwake && s.eng.Running() && !s.eng.Idle()
	s.awake.mu.Lock()
	defer s.awake.mu.Unlock()
	switch {
	case want && s.awake.release == nil:
		f := s.inhibit
		if f == nil {
			f = systemInhibitor
		}
		release, err := f()
		if err != nil {
			if !s.awake.warned {
				s.awake.warned = true
				s.eng.Logf("keep awake: %v", err)
			}
			return
		}
		s.awake.release = release
	case !want && s.awake.release != nil:
		s.awake.release()
		s.awake.release = nil
	}
}
