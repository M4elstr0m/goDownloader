package captcha

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func solveAsync(b *Broker, ctx context.Context, c Challenge) chan result {
	out := make(chan result, 1)
	go func() {
		a, err := b.Solve(ctx, c)
		out <- result{a, err}
	}()
	return out
}

func waitPending(t *testing.T, b *Broker, n int) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if len(b.Pending()) == n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("pending never reached %d", n)
}

func TestAnswerAndSkip(t *testing.T) {
	b := NewBroker()
	events, unsub := b.Subscribe()
	defer unsub()
	r1 := solveAsync(b, context.Background(), Challenge{Host: "a.example", Kind: "image"})
	waitPending(t, b, 1)
	r2 := solveAsync(b, WithLink(context.Background(), "file.bin"), Challenge{Host: "b.example"})
	waitPending(t, b, 2)

	p := b.Pending()
	if p[0].ID >= p[1].ID || p[1].Link != "file.bin" {
		t.Fatalf("%+v", p)
	}
	if ev := <-events; ev.Kind != EventNew || ev.Challenge.Host != "a.example" {
		t.Fatalf("%+v", ev)
	}
	if err := b.Answer(p[0].ID, ""); err == nil {
		t.Fatal("empty answers are rejected")
	}
	if err := b.Answer(p[0].ID, "xk7"); err != nil {
		t.Fatal(err)
	}
	if r := <-r1; r.answer != "xk7" || r.err != nil {
		t.Fatalf("%+v", r)
	}
	if err := b.Skip(p[1].ID); err != nil {
		t.Fatal(err)
	}
	if r := <-r2; !errors.Is(r.err, ErrSkipped) {
		t.Fatalf("%+v", r)
	}
	if err := b.Answer(p[0].ID, "again"); !errors.Is(err, ErrUnknown) {
		t.Fatal("a challenge can only be answered once")
	}
	if len(b.Pending()) != 0 {
		t.Fatal("nothing should be pending")
	}
}

func TestCancelRemovesPending(t *testing.T) {
	b := NewBroker()
	ctx, cancel := context.WithCancel(context.Background())
	r := solveAsync(b, ctx, Challenge{Host: "x"})
	waitPending(t, b, 1)
	cancel()
	if got := <-r; !errors.Is(got.err, context.Canceled) {
		t.Fatalf("%+v", got)
	}
	waitPending(t, b, 0)
}

func TestContextSolver(t *testing.T) {
	if _, err := Solve(context.Background(), Challenge{}); !errors.Is(err, ErrNoSolver) {
		t.Fatalf("%v", err)
	}
	b := NewBroker()
	ctx := WithSolver(context.Background(), b)
	r := solveAsync(b, ctx, Challenge{Host: "h"})
	waitPending(t, b, 1)
	b.Answer(b.Pending()[0].ID, "ok")
	if got := <-r; got.answer != "ok" {
		t.Fatalf("%+v", got)
	}
	r = make(chan result, 1)
	go func() { a, err := Solve(ctx, Challenge{Host: "h"}); r <- result{a, err} }()
	waitPending(t, b, 1)
	b.Answer(b.Pending()[0].ID, "via-helper")
	if got := <-r; got.answer != "via-helper" {
		t.Fatalf("%+v", got)
	}
}

func TestTimeoutSolverFailsWithAReadableMessage(t *testing.T) {
	b := NewBroker()
	s := WithTimeout(b, 80*time.Millisecond)
	_, err := s.Solve(context.Background(), Challenge{Host: "h"})
	if err == nil || !strings.Contains(err.Error(), "no answer to the captcha within 80ms") {
		t.Fatalf("%v", err)
	}
	if len(b.Pending()) != 0 {
		t.Fatal("a timed out challenge must leave the queue")
	}
	if WithTimeout(b, 0) != Solver(b) {
		t.Fatal("zero means no timeout")
	}
}
