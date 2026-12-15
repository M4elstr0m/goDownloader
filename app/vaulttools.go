package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"godownloader/engine"
	"godownloader/vault"
)

type FilePicker func(current string) (string, error)

func (s *Service) SetFilePicker(p FilePicker) { s.filePicker = p }

func (s *Service) PickFile(current string) (string, error) {
	if s.filePicker == nil {
		return "", errors.New("choosing a file is not available here")
	}
	return s.filePicker(current)
}

// EncryptPath encrypts any file or folder of this computer with a password, next to the original, under a random three word name.
// It is only bound in the desktop window, never to the remote interface.
func (s *Service) EncryptPath(path, password string, deleteOriginal bool) (string, error) {
	if !s.isDesktop() {
		return "", errDesktopOnly
	}
	path = filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(path) {
		return "", errors.New("enter the full path of the file or folder")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if err := vault.CheckPassword(password); err != nil {
		return "", err
	}
	parent := filepath.Dir(path)
	dst := vault.NewPath(parent)
	if info.IsDir() {
		var files []string
		err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				files = append(files, p)
			}
			return err
		})
		if err == nil && len(files) == 0 {
			err = errors.New("the folder has no files")
		}
		if err == nil {
			err = vault.EncryptBundle(path, files, filepath.Base(path), dst, password)
		}
	} else {
		err = vault.EncryptNamed(path, dst, password)
	}
	if err != nil {
		return "", err
	}
	if deleteOriginal {
		if info.IsDir() {
			err = os.RemoveAll(path)
		} else {
			err = os.Remove(path)
		}
		if err != nil {
			return dst, err
		}
	}
	return dst, nil
}

// DecryptPath opens an .age file next to itself and keeps the encrypted file.
func (s *Service) DecryptPath(path, password string) ([]string, error) {
	if !s.isDesktop() {
		return nil, errDesktopOnly
	}
	path = filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(path) {
		return nil, errors.New("enter the full path of the encrypted file")
	}
	if !vault.IsEncrypted(path) {
		return nil, errors.New("this is not an .age file")
	}
	return vault.DecryptTo(path, filepath.Dir(path), password)
}

func (s *Service) SetClipboardReader(read func() (string, bool)) { s.clipRead = read }

// ClipboardLinks returns the links found in the clipboard, one per line, for the Add New Links window.
// It is only bound in the desktop window, never to the remote interface.
func (s *Service) ClipboardLinks() string {
	if !s.isDesktop() || s.clipRead == nil {
		return ""
	}
	text, ok := s.clipRead()
	if !ok {
		return ""
	}
	links := engine.ExtractLinks(text)
	if len(links) > 200 {
		links = links[:200]
	}
	return strings.Join(links, "\n")
}
