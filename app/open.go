package app

import (
	"context"
	"errors"
	"godownloader/engine"
	"godownloader/updater"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func systemOpen(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func (s *Service) SetOpener(f func(path string) error) { s.opener = f }

func (s *Service) open(path string) error {
	f := s.opener
	if f == nil {
		f = systemOpen
	}
	return f(path)
}

func (s *Service) linkByID(id int) (dest string, err error) {
	for _, l := range s.eng.Links() {
		if l.ID == id {
			if l.Dest == "" {
				return "", errors.New("this link has no destination yet")
			}
			return l.Dest, nil
		}
	}
	return "", errors.New("no such link")
}

func (s *Service) OpenFolder(id int) error {
	dest, err := s.linkByID(id)
	if err != nil {
		return err
	}
	dir := filepath.Dir(dest)
	if _, err := os.Stat(dir); err != nil {
		return errors.New("the folder does not exist yet")
	}
	return s.open(dir)
}

var runnableExt = map[string]bool{
	".exe": true, ".msi": true, ".bat": true, ".cmd": true, ".com": true, ".scr": true, ".ps1": true, ".vbs": true, ".vbe": true,
	".js": true, ".jse": true, ".wsf": true, ".lnk": true, ".reg": true, ".jar": true, ".sh": true, ".run": true, ".desktop": true,
	".appimage": true, ".command": true, ".app": true, ".pif": true, ".hta": true, ".cpl": true, ".msc": true, ".dll": true,
}

func checkOpenable(dest string) error {
	if runnableExt[strings.ToLower(filepath.Ext(dest))] {
		return errors.New("this kind of file can run programs, open the folder and start it yourself if you trust it")
	}
	return nil
}

func (s *Service) OpenFile(id int) error {
	dest, err := s.linkByID(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dest); err != nil {
		return errors.New("the file does not exist (yet)")
	}
	if err := checkOpenable(dest); err != nil {
		return err
	}
	return s.open(dest)
}

func (s *Service) SetQuitter(f func()) { s.quitter = f }

func (s *Service) checkAfterDownloads(ev engine.Event) {
	if ev.Kind != engine.EventState || s.quitter == nil {
		return
	}
	if ev.Link.State != engine.Finished && ev.Link.State != engine.Failed {
		return
	}
	mode := s.eng.Settings().AfterDownloads
	if mode == "" || !s.eng.Running() || !s.eng.Idle() {
		return
	}
	s.quitOnce.Do(func() {
		s.flushNotification()
		switch mode {
		case "quit":
			s.quitter()
		case "shutdown", "suspend":
			f := s.power
			if f == nil {
				f = systemPower
			}
			if err := f(mode); err != nil {
				s.eng.Logf("after downloads: %v", err)
			}
		}
	})
}

func (s *Service) Quit() error {
	if s.quitter == nil {
		return errors.New("the application can only be closed from its own window in this mode")
	}
	s.flushNotification()
	s.quitter()
	return nil
}

func (s *Service) SetPower(f func(mode string) error) { s.power = f }

func systemPower(mode string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		if mode == "shutdown" {
			cmd = exec.Command("systemctl", "poweroff")
		} else {
			cmd = exec.Command("systemctl", "suspend")
		}
	case "darwin":
		if mode == "shutdown" {
			cmd = exec.Command("osascript", "-e", `tell app "System Events" to shut down`)
		} else {
			cmd = exec.Command("pmset", "sleepnow")
		}
	case "windows":
		if mode == "shutdown" {
			cmd = exec.Command("shutdown", "/s", "/t", "30")
		} else {
			cmd = exec.Command("rundll32.exe", "powrprof.dll,SetSuspendState", "0,1,0")
		}
	default:
		return errors.New("not supported on this system")
	}
	return cmd.Start()
}

func (s *Service) RefreshUpdate(ctx context.Context) { s.autoUpdate(ctx) }

func (s *Service) PendingUpdate() updater.Info {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	if s.pendingUpdate == nil {
		return updater.Info{}
	}
	return *s.pendingUpdate
}

func (s *Service) setPendingUpdate(info *updater.Info) (isNew bool) {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	isNew = info != nil && (s.pendingUpdate == nil || s.pendingUpdate.Latest != info.Latest)
	s.pendingUpdate = info
	return isNew
}

func (s *Service) updateLoop(ctx context.Context, every time.Duration) {
	s.autoUpdate(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.autoUpdate(ctx)
		}
	}
}

func (s *Service) autoUpdate(ctx context.Context) {
	st := s.eng.Settings()
	if !st.AutoUpdate || s.updater() == nil {
		return
	}
	info, err := s.CheckUpdate(ctx)
	if err != nil || !info.Available {
		s.setPendingUpdate(nil)
		return
	}
	if st.AutoInstall {
		if _, err := s.ApplyUpdate(ctx); err != nil {
			s.eng.Logf("auto update failed: %v", err)
			s.setPendingUpdate(&info)
			return
		}
		s.setPendingUpdate(nil)
		s.notifyUpdate("Update installed", "goDownloader "+info.Latest+" will be used at the next start.")
		return
	}
	if s.setPendingUpdate(&info) {
		s.notifyUpdate("Update available", "goDownloader "+info.Latest+" is available.")
	}
}

func (s *Service) notifyUpdate(title, body string) {
	s.cfgMu.Lock()
	f := s.notify
	s.cfgMu.Unlock()
	if f != nil {
		f(title, body)
	}
}
