package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"godownloader/automation"
	"godownloader/engine"
)

type autoState struct {
	mu      sync.Mutex
	loaded  bool
	desktop bool
	hooks   automation.Config
	notify  automation.NotifyConfig
	last    map[int]engine.State
	busy    bool
	batch   int
	queue   chan func()
	started sync.Once
}

var errDesktopOnly = errors.New("this can only be changed in the desktop application, or by editing the file in the configuration folder")

func (s *Service) hooksPath() string  { return filepath.Join(filepath.Dir(s.themeDir), "hooks.json") }
func (s *Service) notifyPath() string { return filepath.Join(filepath.Dir(s.themeDir), "notify.json") }

func (s *Service) SetDesktop(v bool) {
	s.auto.mu.Lock()
	s.auto.desktop = v
	s.auto.mu.Unlock()
}

func (s *Service) autoLoad() {
	if s.auto.loaded {
		return
	}
	s.auto.loaded = true
	s.auto.last = map[int]engine.State{}
	if c, err := automation.Load(s.hooksPath()); err == nil {
		s.auto.hooks = c
	} else {
		s.eng.Logf("hooks file ignored: %v", err)
	}
	if c, err := automation.LoadNotify(s.notifyPath()); err == nil {
		s.auto.notify = c
	}
}

func (s *Service) runAutoWorker() {
	s.auto.started.Do(func() {
		s.auto.queue = make(chan func(), 64)
		go func() {
			for job := range s.auto.queue {
				job()
			}
		}()
	})
}

func (s *Service) enqueue(job func()) {
	s.runAutoWorker()
	select {
	case s.auto.queue <- job:
	default:
		s.eng.Logf("automation queue is full, an action was dropped")
	}
}

func (s *Service) Hooks() automation.Config {
	s.auto.mu.Lock()
	defer s.auto.mu.Unlock()
	s.autoLoad()
	return s.auto.hooks
}

func (s *Service) isDesktop() bool {
	s.auto.mu.Lock()
	defer s.auto.mu.Unlock()
	return s.auto.desktop
}

func (s *Service) SetHooks(c automation.Config) (automation.Config, error) {
	if !s.isDesktop() {
		return automation.Config{}, errDesktopOnly
	}
	dl := s.eng.Settings().DownloadDir
	if err := automation.Validate(c, dl); err != nil {
		return automation.Config{}, err
	}
	pinned, err := automation.Pin(c, dl)
	if err != nil {
		return automation.Config{}, err
	}
	if err := automation.Save(s.hooksPath(), pinned); err != nil {
		return automation.Config{}, err
	}
	s.auto.mu.Lock()
	s.autoLoad()
	s.auto.hooks = pinned
	s.auto.mu.Unlock()
	for _, h := range pinned.Hooks {
		s.eng.Logf("hook saved: %s %v on %s", h.Program, h.Args, h.Event)
	}
	return pinned, nil
}

func (s *Service) TestHook(ctx context.Context, index int) (string, error) {
	if !s.isDesktop() {
		return "", errDesktopOnly
	}
	cfg := s.Hooks()
	if index < 0 || index >= len(cfg.Hooks) {
		return "", errors.New("no such hook")
	}
	dl := s.eng.Settings().DownloadDir
	v := automation.Values{Dir: dl, File: filepath.Join(dl, "example.mkv"), Name: "example.mkv", Package: "Example", Host: "example.org", Size: 1234, Count: 1}
	h := cfg.Hooks[index]
	h.Match = ""
	r := automation.Run(ctx, h, v, dl)
	s.eng.Logf("hook test: %s %v: %s", h.Program, h.Args, resultText(r))
	return r.Output, r.Err
}

func resultText(r automation.Result) string {
	if r.Err != nil {
		return "failed: " + r.Err.Error()
	}
	if r.Output == "" {
		return "ok"
	}
	return "ok: " + r.Output
}

func (s *Service) runHooks(event string, v automation.Values) {
	cfg := s.Hooks()
	dl := s.eng.Settings().DownloadDir
	for _, h := range cfg.Hooks {
		if !h.Enabled || h.Event != event {
			continue
		}
		s.enqueue(func() {
			r := automation.Run(context.Background(), h, v, dl)
			if r.Err != nil || r.Output != "" {
				s.eng.Logf("hook %s %v: %s", h.Program, h.Args, resultText(r))
			}
		})
	}
}

func (s *Service) Notifications() automation.NotifyConfig {
	s.auto.mu.Lock()
	defer s.auto.mu.Unlock()
	s.autoLoad()
	out := automation.NotifyConfig{}
	for _, t := range s.auto.notify.Targets {
		out.Targets = append(out.Targets, t.Masked())
	}
	return out
}

func (s *Service) saveNotify() error { return automation.SaveNotify(s.notifyPath(), s.auto.notify) }

func (s *Service) AddNotifyTarget(t automation.Target) error {
	if !s.isDesktop() {
		return errDesktopOnly
	}
	t.URL = strings.TrimSpace(t.URL)
	if err := automation.ValidateTarget(t); err != nil {
		return err
	}
	s.auto.mu.Lock()
	defer s.auto.mu.Unlock()
	s.autoLoad()
	if len(s.auto.notify.Targets) >= 10 {
		return errors.New("at most 10 targets")
	}
	t.ID = automation.NewTargetID()
	if len(t.Events) == 0 {
		t.Events = []string{"idle", "failed"}
	}
	s.auto.notify.Targets = append(s.auto.notify.Targets, t)
	return s.saveNotify()
}

func (s *Service) mutateTarget(id string, fn func(*automation.Target) bool) error {
	if !s.isDesktop() {
		return errDesktopOnly
	}
	s.auto.mu.Lock()
	defer s.auto.mu.Unlock()
	s.autoLoad()
	list := s.auto.notify.Targets
	for i := range list {
		if list[i].ID == id {
			if !fn(&list[i]) {
				s.auto.notify.Targets = append(list[:i:i], list[i+1:]...)
			}
			return s.saveNotify()
		}
	}
	return errors.New("no such target")
}

func (s *Service) RemoveNotifyTarget(id string) error {
	return s.mutateTarget(id, func(*automation.Target) bool { return false })
}

func (s *Service) EnableNotifyTarget(id string, enabled bool) error {
	return s.mutateTarget(id, func(t *automation.Target) bool { t.Enabled = enabled; return true })
}

func (s *Service) TestNotifyTarget(ctx context.Context, id string) error {
	if !s.isDesktop() {
		return errDesktopOnly
	}
	s.auto.mu.Lock()
	s.autoLoad()
	var found *automation.Target
	for i := range s.auto.notify.Targets {
		if s.auto.notify.Targets[i].ID == id {
			t := s.auto.notify.Targets[i]
			found = &t
		}
	}
	s.auto.mu.Unlock()
	if found == nil {
		return errors.New("no such target")
	}
	return automation.Send(ctx, s.eng.Client(), *found, automation.Message{Event: "test", Text: "goDownloader test message"})
}

func (s *Service) emitNotify(event string, m automation.Message) {
	s.auto.mu.Lock()
	s.autoLoad()
	targets := append([]automation.Target(nil), s.auto.notify.Targets...)
	s.auto.mu.Unlock()
	m.Event = event
	for _, t := range targets {
		if !t.Wants(event) {
			continue
		}
		s.enqueue(func() {
			if err := automation.Send(context.Background(), s.eng.Client(), t, m); err != nil {
				s.eng.Logf("notification to %s failed: %v", t.Masked().URL, err)
			}
		})
	}
}

func (s *Service) automate(ev engine.Event) {
	if ev.Kind != engine.EventState {
		return
	}
	l := ev.Link
	s.auto.mu.Lock()
	s.autoLoad()
	prev := s.auto.last[l.ID]
	s.auto.last[l.ID] = l.State
	if l.State == engine.Downloading {
		s.auto.busy = true
	}
	finished := l.State == engine.Finished && prev != engine.Finished
	failed := l.State == engine.Failed && prev != engine.Failed
	if finished {
		s.auto.batch++
	}
	idle := false
	if (finished || failed) && s.auto.busy && s.eng.Idle() {
		s.auto.busy = false
		idle = true
	}
	count := s.auto.batch
	if idle {
		s.auto.batch = 0
	}
	s.auto.mu.Unlock()

	if finished {
		s.recordHistory(l.Host, l.Size, time.Now())
		s.runHooks(automation.EventFinish, automation.Values{File: l.Dest, Dir: filepath.Dir(l.Dest), Name: l.Name, Package: l.Package, Host: l.Host, Size: l.Size, Count: 1})
		s.emitNotify("finish", automation.Message{Name: l.Name, Package: l.Package, Host: l.Host, Size: l.Size, Text: fmt.Sprintf("Finished: %s (%s)", l.Name, l.Host)})
	}
	if failed {
		s.emitNotify("failed", automation.Message{Name: l.Name, Package: l.Package, Host: l.Host, Text: fmt.Sprintf("Failed: %s: %s", l.Name, l.Error)})
	}
	if idle {
		dl := s.eng.Settings().DownloadDir
		s.runHooks(automation.EventIdle, automation.Values{Dir: dl, Count: count})
		s.emitNotify("idle", automation.Message{Text: fmt.Sprintf("All downloads are done (%d finished)", count)})
	}
}

// ExposeDesktopOnlyForTests lets the browser based UI tests reach the methods that are otherwise only bound in the desktop window.
func (s *Service) ExposeDesktopOnlyForTests() { s.exposeDesktopOnly = true }
