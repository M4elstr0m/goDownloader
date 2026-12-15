package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"godownloader/plugin"
	"godownloader/transfer"
)

func (e *Engine) SetPriority(ids []int, priority int) {
	if priority < -1 {
		priority = -1
	}
	if priority > 3 {
		priority = 3
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		if l := e.find(id); l != nil {
			l.Priority = priority
			e.emitLocked(EventState, l)
		}
	}
	e.saveLocked()
	e.cond.Broadcast()
}

func (e *Engine) SetEnabled(ids []int, enabled bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		l := e.find(id)
		if l == nil {
			continue
		}
		l.Disabled = !enabled
		if !enabled && l.State == Downloading {
			e.paused[id] = true
			if cancel := e.cancels[id]; cancel != nil {
				cancel()
			}
		}
		e.emitLocked(EventState, l)
	}
	e.saveLocked()
	e.cond.Broadcast()
}

func (e *Engine) SetPassword(ids []int, password string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		if l := e.find(id); l != nil {
			l.Password = strings.TrimSpace(password)
			e.emitLocked(EventState, l)
		}
	}
	e.saveLocked()
}

func (e *Engine) Rename(id int, name string) error {
	name = plugin.Sanitize(strings.TrimSpace(name))
	if name == "" {
		return errors.New("enter a file name")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.find(id)
	if l == nil {
		return fmt.Errorf("no link %d", id)
	}
	if l.State == Downloading {
		return errors.New("stop the download before renaming it")
	}
	if l.Dest != "" {
		target := filepath.Join(filepath.Dir(l.Dest), name)
		if target != l.Dest {
			if fileExists(target) {
				return fmt.Errorf("%s already exists", name)
			}
			if fileExists(l.Dest) {
				if err := os.Rename(l.Dest, target); err != nil {
					return err
				}
			}
			for _, side := range []string{".part", ".part.json"} {
				if fileExists(l.Dest + side) {
					os.Rename(l.Dest+side, target+side)
				}
			}
			l.Dest = target
		}
	}
	l.Name = name
	e.emitLocked(EventState, l)
	e.saveLocked()
	return nil
}

func (e *Engine) SetPackage(ids []int, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("enter a package name")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		if l := e.find(id); l != nil {
			l.Package = name
			e.emitLocked(EventState, l)
		}
	}
	e.saveLocked()
	e.publishLocked(Event{Kind: EventOrder})
	return nil
}

func (e *Engine) SetFolder(ids []int, dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errors.New("enter a folder")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(e.settings.DownloadDir, dir)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		l := e.find(id)
		if l == nil {
			continue
		}
		if l.State == Downloading || l.State == Finished || fileExists(transfer.PartPath(l.Dest)) {
			return fmt.Errorf("%s was already started, only waiting links can change folder", l.Name)
		}
	}
	for _, id := range ids {
		if l := e.find(id); l != nil {
			l.Dest = filepath.Join(dir, filepath.Base(l.Dest))
			e.emitLocked(EventState, l)
		}
	}
	e.saveLocked()
	return nil
}

func (e *Engine) Recheck(ctx context.Context, ids []int) int {
	type target struct {
		id  int
		url string
	}
	var targets []target
	e.mu.Lock()
	for _, id := range ids {
		if l := e.find(id); l != nil && l.State != Downloading && l.State != Finished {
			targets = append(targets, target{id, l.URL})
		}
	}
	e.mu.Unlock()
	var online atomic.Int32
	forEachLimited(len(targets), resolveWorkers, func(i int) {
		t := targets[i]
		o := e.resolveOne(ctx, t.url, 0)
		e.fillSizes(ctx, []grabOutcome{o})
		var found *grabItem
		var firstErr error
		for i := range o.items {
			it := &o.items[i]
			if it.err != nil {
				if firstErr == nil {
					firstErr = it.err
				}
				continue
			}
			if it.raw == t.url || found == nil {
				found = it
			}
		}
		e.mu.Lock()
		if l := e.find(t.id); l != nil {
			if found != nil {
				l.Online = true
				l.Error = ""
				l.Plugin = found.h.Name()
				l.Direct = found.res.URL
				l.Header = found.res.Header
				l.Kind = found.res.Kind
				l.Hash = found.res.Hash
				if name := plugin.Sanitize(found.res.Name); name != "" && l.State == Grabbed {
					dir := filepath.Dir(l.Dest)
					if l.Dest == "" {
						_, dir = e.packagizeLocked(l, e.settings.DownloadDir, true)
					}
					l.Name = name
					l.Dest = filepath.Join(dir, name)
				}
				if found.res.Size > 0 {
					l.Size = found.res.Size
				}
				online.Add(1)
			} else {
				l.Online = false
				if firstErr != nil {
					l.Error = firstErr.Error()
				}
			}
			e.emitLocked(EventState, l)
		}
		e.mu.Unlock()
	})
	e.mu.Lock()
	e.saveLocked()
	e.mu.Unlock()
	return int(online.Load())
}

func (e *Engine) SetComment(ids []int, comment string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		if l := e.find(id); l != nil {
			l.Comment = strings.TrimSpace(comment)
			e.emitLocked(EventState, l)
		}
	}
	e.saveLocked()
}
