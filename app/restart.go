package app

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func currentExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(exe, " (deleted)")
}

func spawnLater(exe string, args []string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell", "-NoProfile", "-WindowStyle", "Hidden", "-Command", "Start-Sleep -Seconds 1; Start-Process -FilePath $args[0]", exe)
	} else {
		cmd = exec.Command("sh", append([]string{"-c", `sleep 1; exec "$0" "$@"`, exe}, args...)...)
	}
	detach(cmd)
	return cmd.Start()
}

// Restart starts the (possibly just updated) program again a second after this one has closed, then closes this one.
// It is only bound in the desktop window.
func (s *Service) Restart() error {
	if !s.isDesktop() {
		return errDesktopOnly
	}
	if s.quitter == nil {
		return errors.New("the application can only be restarted from its own window")
	}
	exe := s.exePath
	if exe == "" {
		exe = currentExe()
	}
	if exe == "" {
		return errors.New("cannot find the program to start again")
	}
	spawn := s.spawn
	if spawn == nil {
		spawn = spawnLater
	}
	if err := spawn(exe, nil); err != nil {
		return err
	}
	s.flushNotification()
	s.Flush()
	s.quitter()
	return nil
}

// SetRestartSpawner replaces the way the program starts itself again (used by tests).
func (s *Service) SetRestartSpawner(f func(exe string, args []string) error) { s.spawn = f }
