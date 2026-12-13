package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func (s *Service) OpenFile(id int) error {
	dest, err := s.linkByID(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dest); err != nil {
		return errors.New("the file does not exist (yet)")
	}
	return s.open(dest)
}
