package engine

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	sizeProbeWorkers = 6
	sizeProbeTimeout = 8 * time.Second
	sizeProbeLimit   = 400
)

func probeable(raw string) bool {
	low := strings.ToLower(raw)
	return (strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://")) && !strings.Contains(low, ".m3u8")
}

// probeSize asks the file server how big the file is, with a HEAD request and, if that tells nothing, a one byte range request.
func (e *Engine) probeSize(ctx context.Context, rawURL string, header http.Header) int64 {
	ctx, cancel := context.WithTimeout(ctx, sizeProbeTimeout)
	defer cancel()
	do := func(method string, extra func(*http.Request)) *http.Response {
		req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
		if err != nil {
			return nil
		}
		for k, vs := range header {
			req.Header[k] = vs
		}
		if extra != nil {
			extra(req)
		}
		resp, err := e.cfg.Client.Do(req)
		if err != nil {
			return nil
		}
		return resp
	}
	if resp := do(http.MethodHead, nil); resp != nil {
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && resp.ContentLength > 0 {
			return resp.ContentLength
		}
	}
	if resp := do(http.MethodGet, func(r *http.Request) { r.Header.Set("Range", "bytes=0-0") }); resp != nil {
		resp.Body.Close()
		if cr := resp.Header.Get("Content-Range"); resp.StatusCode == http.StatusPartialContent && strings.Contains(cr, "/") {
			if n, err := strconv.ParseInt(cr[strings.LastIndex(cr, "/")+1:], 10, 64); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

// fillSizes gives every resolved item without a size the size its server reports, a few at a time.
func (e *Engine) fillSizes(ctx context.Context, outcomes []grabOutcome) {
	var todo []*grabItem
	for i := range outcomes {
		for j := range outcomes[i].items {
			it := &outcomes[i].items[j]
			if it.err == nil && it.res != nil && it.res.Size <= 0 && probeable(it.res.URL) {
				todo = append(todo, it)
			}
		}
	}
	if len(todo) > sizeProbeLimit {
		todo = todo[:sizeProbeLimit]
	}
	forEachLimited(len(todo), sizeProbeWorkers, func(i int) {
		if n := e.probeSize(ctx, todo[i].res.URL, todo[i].res.Header); n > 0 {
			todo[i].res.Size = n
		}
	})
}
