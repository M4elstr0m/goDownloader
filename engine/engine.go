package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"godownloader/plugin"
	"godownloader/transfer"
)

type State string

const (
	Queued      State = "queued"
	Downloading State = "downloading"
	Paused      State = "paused"
	Finished    State = "finished"
	Failed      State = "failed"
)

type Link struct {
	ID     int         `json:"id"`
	URL    string      `json:"url"`
	Plugin string      `json:"plugin"`
	Direct string      `json:"direct"`
	Header http.Header `json:"header,omitempty"`
	Name   string      `json:"name"`
	Dest   string      `json:"dest"`
	Size   int64       `json:"size"`
	Done   int64       `json:"done"`
	SHA256 string      `json:"sha256,omitempty"`
	State  State       `json:"state"`
	Error  string      `json:"error,omitempty"`
}

type EventKind string

const (
	EventAdded    EventKind = "added"
	EventState    EventKind = "state"
	EventProgress EventKind = "progress"
	EventRemoved  EventKind = "removed"
)

type Event struct {
	Kind EventKind
	Link Link
}

type Config struct {
	Dir         string
	MaxParallel int
	Chunks      int
	Registry    *plugin.Registry
	Client      *http.Client
	StatePath   string
}

type Options struct {
	SHA256 string
}

type Engine struct {
	cfg Config

	mu      sync.Mutex
	cond    *sync.Cond
	links   []*Link
	nextID  int
	cancels map[int]context.CancelFunc
	paused  map[int]bool
	subs    map[int]chan Event
	nextSub int
}

func New(cfg Config) *Engine {
	if cfg.MaxParallel < 1 {
		cfg.MaxParallel = 3
	}
	if cfg.Chunks < 1 {
		cfg.Chunks = 4
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{}
	}
	if cfg.Registry == nil {
		cfg.Registry = &plugin.Registry{}
	}
	e := &Engine{
		cfg:     cfg,
		nextID:  1,
		cancels: map[int]context.CancelFunc{},
		paused:  map[int]bool{},
		subs:    map[int]chan Event{},
	}
	e.cond = sync.NewCond(&e.mu)
	return e
}

func (e *Engine) Subscribe() (<-chan Event, func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	id := e.nextSub
	e.nextSub++
	ch := make(chan Event, 256)
	e.subs[id] = ch
	return ch, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if c, ok := e.subs[id]; ok {
			delete(e.subs, id)
			close(c)
		}
	}
}

func (e *Engine) emitLocked(kind EventKind, l *Link) {
	ev := Event{Kind: kind, Link: *l}
	for _, ch := range e.subs {
		select {
		case ch <- ev:
		default:
			if kind != EventProgress {
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- ev:
				default:
				}
			}
		}
	}
}

func (e *Engine) Add(ctx context.Context, rawURL string, opts Options) (Link, error) {
	h, u, err := e.cfg.Registry.Find(rawURL)
	if err != nil {
		return Link{}, fmt.Errorf("%s: %w", rawURL, err)
	}
	res, err := h.Resolve(ctx, e.cfg.Client, u)
	if err != nil {
		return Link{}, fmt.Errorf("resolve %s: %w", rawURL, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	name := plugin.Sanitize(res.Name)
	if name == "" {
		name = "download"
	}
	l := &Link{
		ID:     e.nextID,
		URL:    strings.TrimSpace(rawURL),
		Plugin: h.Name(),
		Direct: res.URL,
		Header: res.Header,
		Name:   name,
		Dest:   e.uniqueDestLocked(name),
		Size:   res.Size,
		SHA256: opts.SHA256,
		State:  Queued,
	}
	e.nextID++
	e.links = append(e.links, l)
	e.emitLocked(EventAdded, l)
	e.saveLocked()
	e.cond.Broadcast()
	return *l, nil
}

func (e *Engine) uniqueDestLocked(name string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 0; ; i++ {
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		dest := filepath.Join(e.cfg.Dir, cand)
		if !e.destTakenLocked(dest) {
			return dest
		}
	}
}

func (e *Engine) destTakenLocked(dest string) bool {
	for _, l := range e.links {
		if l.Dest == dest {
			return true
		}
	}
	for _, p := range []string{dest, transfer.PartPath(dest)} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func (e *Engine) Start(ctx context.Context) {
	go func() {
		<-ctx.Done()
		e.mu.Lock()
		e.cond.Broadcast()
		e.mu.Unlock()
	}()
	for i := 0; i < e.cfg.MaxParallel; i++ {
		go e.worker(ctx)
	}
}

func (e *Engine) worker(ctx context.Context) {
	for {
		e.mu.Lock()
		var l *Link
		for {
			if ctx.Err() != nil {
				e.mu.Unlock()
				return
			}
			if l = e.nextQueuedLocked(); l != nil {
				break
			}
			e.cond.Wait()
		}
		lctx, cancel := context.WithCancel(ctx)
		e.cancels[l.ID] = cancel
		l.State = Downloading
		l.Error = ""
		e.emitLocked(EventState, l)
		e.saveLocked()
		snapshot := *l
		e.mu.Unlock()

		err := transfer.Download(lctx, e.cfg.Client, transfer.Request{
			URL:    snapshot.Direct,
			Header: snapshot.Header,
			Dest:   snapshot.Dest,
			Chunks: e.cfg.Chunks,
			SHA256: snapshot.SHA256,
			OnProgress: func(done, total int64) {
				e.mu.Lock()
				l.Done = done
				if total > 0 {
					l.Size = total
				}
				e.emitLocked(EventProgress, l)
				e.mu.Unlock()
			},
		})
		cancel()
		e.finish(ctx, l, err)
	}
}

func (e *Engine) nextQueuedLocked() *Link {
	for _, l := range e.links {
		if l.State == Queued {
			return l
		}
	}
	return nil
}

func (e *Engine) finish(ctx context.Context, l *Link, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.cancels, l.ID)
	switch {
	case err == nil:
		l.State = Finished
		l.Done = l.Size
	case e.paused[l.ID]:
		l.State = Paused
	case errors.Is(err, context.Canceled) && ctx.Err() != nil:
		l.State = Queued
	default:
		l.State = Failed
		l.Error = err.Error()
	}
	delete(e.paused, l.ID)
	e.emitLocked(EventState, l)
	e.saveLocked()
	e.cond.Broadcast()
}

func (e *Engine) find(id int) *Link {
	for _, l := range e.links {
		if l.ID == id {
			return l
		}
	}
	return nil
}

func (e *Engine) Pause(id int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.find(id)
	if l == nil {
		return fmt.Errorf("no link %d", id)
	}
	switch l.State {
	case Queued:
		l.State = Paused
		e.emitLocked(EventState, l)
		e.saveLocked()
	case Downloading:
		e.paused[id] = true
		if cancel := e.cancels[id]; cancel != nil {
			cancel()
		}
	}
	return nil
}

func (e *Engine) Resume(id int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.find(id)
	if l == nil {
		return fmt.Errorf("no link %d", id)
	}
	if l.State == Paused || l.State == Failed {
		l.State = Queued
		l.Error = ""
		e.emitLocked(EventState, l)
		e.saveLocked()
		e.cond.Broadcast()
	}
	return nil
}

func (e *Engine) Remove(id int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, l := range e.links {
		if l.ID != id {
			continue
		}
		if cancel := e.cancels[id]; cancel != nil {
			e.paused[id] = true
			cancel()
		}
		e.links = append(e.links[:i], e.links[i+1:]...)
		e.emitLocked(EventRemoved, l)
		e.saveLocked()
		return nil
	}
	return fmt.Errorf("no link %d", id)
}

func (e *Engine) Links() []Link {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Link, len(e.links))
	for i, l := range e.links {
		out[i] = *l
	}
	return out
}

func (e *Engine) WaitIdle(ctx context.Context) error {
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for {
		if e.idle() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

func (e *Engine) idle() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, l := range e.links {
		if l.State == Queued || l.State == Downloading {
			return false
		}
	}
	return true
}

func (e *Engine) saveLocked() {
	if e.cfg.StatePath == "" {
		return
	}
	b, err := json.MarshalIndent(e.links, "", "  ")
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(e.cfg.StatePath), 0o755) != nil {
		return
	}
	tmp := e.cfg.StatePath + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, e.cfg.StatePath)
	}
}

func (e *Engine) Load() error {
	if e.cfg.StatePath == "" {
		return nil
	}
	b, err := os.ReadFile(e.cfg.StatePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var links []*Link
	if err := json.Unmarshal(b, &links); err != nil {
		return fmt.Errorf("read queue: %w", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, l := range links {
		if l.State == Downloading {
			l.State = Queued
		}
		if l.ID >= e.nextID {
			e.nextID = l.ID + 1
		}
	}
	e.links = links
	e.cond.Broadcast()
	return nil
}
