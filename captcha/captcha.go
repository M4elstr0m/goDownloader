package captcha

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrSkipped = errors.New("captcha skipped by the user")
	ErrUnknown = errors.New("no such captcha challenge")
)

type Challenge struct {
	ID      int       `json:"id"`
	Host    string    `json:"host"`
	Link    string    `json:"link"`
	Kind    string    `json:"kind"`
	Prompt  string    `json:"prompt"`
	Image   string    `json:"image"`
	SiteKey string    `json:"sitekey,omitempty"`
	Page    string    `json:"page,omitempty"`
	Created time.Time `json:"created"`
}

type Solver interface {
	Solve(ctx context.Context, c Challenge) (string, error)
}

type EventKind string

const (
	EventNew  EventKind = "new"
	EventDone EventKind = "done"
)

type Event struct {
	Kind      EventKind
	Challenge Challenge
}

type result struct {
	answer string
	err    error
}

type entry struct {
	c    Challenge
	done chan result
}

type Broker struct {
	mu      sync.Mutex
	next    int
	pending map[int]*entry
	subs    map[int]chan Event
	nextSub int
}

func NewBroker() *Broker {
	return &Broker{next: 1, pending: map[int]*entry{}, subs: map[int]chan Event{}}
}

func (b *Broker) Subscribe() (<-chan Event, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.nextSub
	b.nextSub++
	ch := make(chan Event, 64)
	b.subs[id] = ch
	return ch, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if c, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(c)
		}
	}
}

func (b *Broker) publishLocked(ev Event) {
	for _, ch := range b.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (b *Broker) Solve(ctx context.Context, c Challenge) (string, error) {
	if c.Link == "" {
		c.Link = LinkFrom(ctx)
	}
	b.mu.Lock()
	c.ID = b.next
	b.next++
	c.Created = time.Now()
	e := &entry{c: c, done: make(chan result, 1)}
	b.pending[c.ID] = e
	b.publishLocked(Event{Kind: EventNew, Challenge: c})
	b.mu.Unlock()

	select {
	case r := <-e.done:
		return r.answer, r.err
	case <-ctx.Done():
		b.finish(c.ID)
		return "", ctx.Err()
	}
}

func (b *Broker) finish(id int) *entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.pending[id]
	if e == nil {
		return nil
	}
	delete(b.pending, id)
	b.publishLocked(Event{Kind: EventDone, Challenge: e.c})
	return e
}

func (b *Broker) Answer(id int, answer string) error {
	if answer == "" {
		return fmt.Errorf("empty answer")
	}
	e := b.finish(id)
	if e == nil {
		return ErrUnknown
	}
	e.done <- result{answer: answer}
	return nil
}

func (b *Broker) Skip(id int) error {
	e := b.finish(id)
	if e == nil {
		return ErrUnknown
	}
	e.done <- result{err: ErrSkipped}
	return nil
}

func (b *Broker) Pending() []Challenge {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Challenge, 0, len(b.pending))
	for _, e := range b.pending {
		out = append(out, e.c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type ctxKey int

const (
	solverKey ctxKey = iota
	linkKey
)

func WithSolver(ctx context.Context, s Solver) context.Context {
	return context.WithValue(ctx, solverKey, s)
}

func WithLink(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, linkKey, name)
}

func LinkFrom(ctx context.Context) string {
	s, _ := ctx.Value(linkKey).(string)
	return s
}

var ErrNoSolver = errors.New("this link needs a captcha but no solver is available")

func Solve(ctx context.Context, c Challenge) (string, error) {
	s, _ := ctx.Value(solverKey).(Solver)
	if s == nil {
		return "", ErrNoSolver
	}
	return s.Solve(ctx, c)
}

type timeoutSolver struct {
	inner Solver
	d     time.Duration
}

func (t timeoutSolver) Solve(ctx context.Context, c Challenge) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, t.d)
	defer cancel()
	a, err := t.inner.Solve(ctx, c)
	if errors.Is(err, context.DeadlineExceeded) {
		return "", fmt.Errorf("no answer to the captcha within %s", t.d)
	}
	return a, err
}

func WithTimeout(s Solver, d time.Duration) Solver {
	if d <= 0 {
		return s
	}
	return timeoutSolver{inner: s, d: d}
}
