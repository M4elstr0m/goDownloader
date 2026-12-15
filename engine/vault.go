package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"godownloader/vault"
)

const (
	EncryptFile   = "file"
	EncryptBundle = "bundle"
)

// SetEncryption marks links to be encrypted with a password as soon as they are finished (now, when they already are).
// The password lives in memory only and is forgotten when the program ends.
func (e *Engine) SetEncryption(ids []int, mode, password string) error {
	if mode != "" && mode != EncryptFile && mode != EncryptBundle {
		return fmt.Errorf("unknown encryption mode %q", mode)
	}
	if mode != "" {
		if err := vault.CheckPassword(password); err != nil {
			return err
		}
	}
	e.mu.Lock()
	var ready []int
	for _, id := range ids {
		l := e.find(id)
		if l == nil || vault.IsEncrypted(l.Name) {
			continue
		}
		l.Encrypt = mode
		l.Encrypted = ""
		if mode != "" {
			if e.vaultPass == nil {
				e.vaultPass = map[string]string{}
			}
			e.vaultPass[l.Package] = password
			if l.State == Finished {
				ready = append(ready, l.ID)
			}
		}
		e.emitLocked(EventState, l)
	}
	e.forgetUnusedPasswordsLocked()
	e.saveLocked()
	e.mu.Unlock()
	for _, id := range ready {
		go e.encryptAfter(id)
	}
	return nil
}

func (e *Engine) forgetUnusedPasswordsLocked() {
	for pkg := range e.vaultPass {
		used := false
		for _, l := range e.links {
			if l.Package == pkg && l.Encrypt != "" {
				used = true
				break
			}
		}
		if !used {
			delete(e.vaultPass, pkg)
		}
	}
}

func (e *Engine) encryptAfter(id int) {
	e.mu.Lock()
	l := e.find(id)
	if l == nil || l.Encrypt == "" || l.State != Finished {
		e.mu.Unlock()
		return
	}
	pass := e.vaultPass[l.Package]
	if pass == "" {
		l.Encrypted = "waiting for the password"
		e.emitLocked(EventState, l)
		e.mu.Unlock()
		return
	}
	if l.Encrypt == EncryptBundle {
		e.bundleLocked(l, pass)
		return
	}
	l.Encrypt = ""
	l.Encrypted = "encrypting"
	e.emitLocked(EventState, l)
	src := l.Dest
	e.mu.Unlock()

	err := vault.EncryptFile(src, src+vault.Extension, pass)
	if err == nil {
		os.Remove(src)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	l = e.find(id)
	if l == nil {
		os.Remove(src + vault.Extension)
		return
	}
	if err != nil {
		l.Encrypted = "failed: " + err.Error()
		e.logLocked("encryption failed: %s: %v", l.Name, err)
	} else {
		l.Dest += vault.Extension
		l.Name += vault.Extension
		if fi, serr := os.Stat(l.Dest); serr == nil {
			l.Size, l.Done = fi.Size(), fi.Size()
		}
		l.Encrypted = "encrypted"
		e.logLocked("encrypted: %s", l.Name)
	}
	e.emitLocked(EventState, l)
	e.forgetUnusedPasswordsLocked()
	e.saveLocked()
}

// bundleLocked is called with the lock held and releases it. It waits until nothing of the package is still on its way.
func (e *Engine) bundleLocked(trigger *Link, pass string) {
	var mine []*Link
	for _, o := range e.links {
		if o.Package != trigger.Package || o.Disabled {
			continue
		}
		switch o.State {
		case Queued, Downloading, Paused, Grabbed:
			e.mu.Unlock()
			return
		}
		if o.Encrypt == EncryptBundle && o.State == Finished {
			mine = append(mine, o)
		}
	}
	if len(mine) == 0 {
		e.mu.Unlock()
		return
	}
	var files []string
	ids := make([]int, 0, len(mine))
	for _, o := range mine {
		o.Encrypt = ""
		o.Encrypted = "encrypting"
		files = append(files, o.Dest)
		ids = append(ids, o.ID)
		e.emitLocked(EventState, o)
	}
	pkg := trigger.Package
	root := filepath.Dir(mine[0].Dest)
	dst := filepath.Join(root, vault.Sanitized(pkg)+vault.ArchiveSuffix)
	e.mu.Unlock()

	err := vault.EncryptFiles(root, files, dst, pass)
	if err == nil {
		for _, f := range files {
			os.Remove(f)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil {
		for _, id := range ids {
			if l := e.find(id); l != nil {
				l.Encrypted = "failed: " + err.Error()
				e.emitLocked(EventState, l)
			}
		}
		e.logLocked("encryption failed: %s: %v", pkg, err)
		return
	}
	var keep *Link
	for _, id := range ids {
		l := e.find(id)
		if l == nil {
			continue
		}
		if keep == nil {
			keep = l
			continue
		}
		e.removeLocked(id)
	}
	if keep == nil {
		os.Remove(dst)
		return
	}
	keep.Name = filepath.Base(dst)
	keep.Dest = dst
	keep.Kind = ""
	keep.Encrypted = "encrypted"
	if fi, serr := os.Stat(dst); serr == nil {
		keep.Size, keep.Done = fi.Size(), fi.Size()
	}
	e.logLocked("encrypted: %s", keep.Name)
	e.emitLocked(EventState, keep)
	e.forgetUnusedPasswordsLocked()
	e.saveLocked()
}

// Decrypt opens encrypted links next to their encrypted file and keeps the encrypted file.
func (e *Engine) Decrypt(ids []int, password string) ([]string, error) {
	type job struct{ name, dest string }
	var jobs []job
	e.mu.Lock()
	for _, id := range ids {
		if l := e.find(id); l != nil && l.State == Finished && vault.IsEncrypted(l.Name) {
			jobs = append(jobs, job{l.Name, l.Dest})
		}
	}
	e.mu.Unlock()
	if len(jobs) == 0 {
		return nil, fmt.Errorf("none of the selected downloads is an encrypted file")
	}
	var out []string
	for _, j := range jobs {
		var target string
		var err error
		if vault.IsArchive(j.name) {
			target = strings.TrimSuffix(j.dest, vault.ArchiveSuffix)
			err = vault.DecryptFolder(j.dest, target, password)
		} else {
			target = strings.TrimSuffix(j.dest, vault.Extension)
			if _, serr := os.Stat(target); serr == nil {
				return out, fmt.Errorf("%s already exists, move it away first", filepath.Base(target))
			}
			err = vault.DecryptFile(j.dest, target, password)
		}
		if err != nil {
			return out, err
		}
		out = append(out, target)
	}
	return out, nil
}
