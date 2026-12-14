package engine

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestForEachLimitedRunsEverythingWithinTheLimit(t *testing.T) {
	var running, peak, done atomic.Int32
	forEachLimited(20, 4, func(int) {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		running.Add(-1)
		done.Add(1)
	})
	if done.Load() != 20 || peak.Load() > 4 || peak.Load() < 2 {
		t.Fatalf("done=%d peak=%d", done.Load(), peak.Load())
	}
	forEachLimited(0, 4, func(int) { t.Fatal("called") })
}
