package engine

import "sync"

func forEachLimited(n, limit int, fn func(i int)) {
	if n == 0 {
		return
	}
	workers := min(n, max(limit, 1))
	idx := make(chan int)
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for i := range idx {
				fn(i)
			}
		}()
	}
	for i := 0; i < n; i++ {
		idx <- i
	}
	close(idx)
	wg.Wait()
}
