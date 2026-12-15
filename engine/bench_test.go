package engine_test

import (
	"context"
	"fmt"
	"testing"

	"godownloader/engine"
)

func bigEngine(b *testing.B, n int) (*engine.Engine, []int) {
	dir := b.TempDir()
	e := newEngine(&testing.T{}, dir)
	ctx := context.Background()
	var urls []string
	for i := 0; i < n; i++ {
		urls = append(urls, fmt.Sprintf("http://127.0.0.1:1/file%05d.bin", i))
	}
	got := e.Grab(ctx, urls, engine.Options{})
	ids := make([]int, len(got))
	for i, l := range got {
		ids[i] = l.ID
	}
	return e, ids
}

func BenchmarkStateChangeWith5000Links(b *testing.B) {
	e, ids := bigEngine(b, 5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.SetPriority(ids[i%len(ids):i%len(ids)+1], i%3)
	}
}

func BenchmarkLinksSnapshotWith5000Links(b *testing.B) {
	e, _ := bigEngine(b, 5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = e.Links()
	}
}

func BenchmarkBulkPriorityOf5000Links(b *testing.B) {
	e, ids := bigEngine(b, 5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.SetPriority(ids, i%3)
	}
}

func BenchmarkBulkRemoveAndReaddOf2000Links(b *testing.B) {
	e, ids := bigEngine(b, 2000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.Remove(ids[:500])
		e.SetPriority(ids[500:], 1)
	}
}
