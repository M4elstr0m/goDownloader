package transfer

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	minChunkSize = 1 << 20
	maxRetries   = 3
	userAgent    = "godownloader/0.1"
)

var (
	retryDelay   = 300 * time.Millisecond
	stallTimeout = 30 * time.Second
)

type StatusError struct {
	Code   int
	Status string
}

func (e *StatusError) Error() string { return "unexpected status " + e.Status }

func (e *StatusError) Temporary() bool {
	return e.Code >= 500 || e.Code == http.StatusTooManyRequests || e.Code == http.StatusRequestTimeout
}

var (
	ErrChecksum = errors.New("checksum mismatch")
	ErrSize     = errors.New("downloaded size does not match expected size")
	errChanged  = errors.New("remote file changed")
)

type Request struct {
	URL        string
	Header     http.Header
	Dest       string
	Chunks     int
	SHA256     string
	Hash       string
	Limiter    *Limiter
	OnProgress func(done, total int64)
}

type chunk struct {
	Done  int64 `json:"done"`
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

type state struct {
	URL          string   `json:"url"`
	Size         int64    `json:"size"`
	ETag         string   `json:"etag,omitempty"`
	LastModified string   `json:"last_modified,omitempty"`
	Chunks       []*chunk `json:"chunks"`
}

type probeResult struct {
	size         int64
	ranges       bool
	etag         string
	lastModified string
}

type stallGuard struct {
	timer  *time.Timer
	cancel context.CancelFunc
}

func newStallGuard(ctx context.Context) (context.Context, *stallGuard) {
	ctx, cancel := context.WithCancel(ctx)
	g := &stallGuard{cancel: cancel}
	g.timer = time.AfterFunc(stallTimeout, cancel)
	return ctx, g
}

func (g *stallGuard) touch() { g.timer.Reset(stallTimeout) }

func (g *stallGuard) stop() {
	g.timer.Stop()
	g.cancel()
}

func PartPath(dest string) string { return dest + ".part" }

func statePath(dest string) string { return PartPath(dest) + ".json" }

func Download(ctx context.Context, c *http.Client, r Request) error {
	if r.Chunks < 1 {
		r.Chunks = 1
	}
	if err := os.MkdirAll(filepath.Dir(r.Dest), 0o755); err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		err := run(ctx, c, r)
		if errors.Is(err, errChanged) {
			removeParts(r.Dest)
			continue
		}
		return err
	}
	return errChanged
}

func removeParts(dest string) {
	os.Remove(PartPath(dest))
	os.Remove(statePath(dest))
}

func newRequest(ctx context.Context, r Request) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range r.Header {
		req.Header[k] = append([]string(nil), v...)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", userAgent)
	}
	req.Header.Set("Accept-Encoding", "identity")
	return req, nil
}

func probe(ctx context.Context, c *http.Client, r Request) (probeResult, error) {
	req, err := newRequest(ctx, r)
	if err != nil {
		return probeResult{}, err
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := c.Do(req)
	if err != nil {
		return probeResult{}, err
	}
	defer resp.Body.Close()
	p := probeResult{etag: resp.Header.Get("ETag"), lastModified: resp.Header.Get("Last-Modified")}
	switch resp.StatusCode {
	case http.StatusPartialContent:
		total, ok := parseContentRangeTotal(resp.Header.Get("Content-Range"))
		if ok {
			p.size, p.ranges = total, true
		}
	case http.StatusOK:
		p.size = resp.ContentLength
	case http.StatusRequestedRangeNotSatisfiable:
		p.size = 0
	default:
		return p, &StatusError{resp.StatusCode, resp.Status}
	}
	return p, nil
}

func parseContentRangeTotal(h string) (int64, bool) {
	i := strings.LastIndex(h, "/")
	if i < 0 {
		return 0, false
	}
	n, err := strconv.ParseInt(h[i+1:], 10, 64)
	return n, err == nil && n >= 0
}

func run(ctx context.Context, c *http.Client, r Request) error {
	p, err := probe(ctx, c, r)
	if err != nil {
		return err
	}
	if !p.ranges || p.size <= 0 {
		removeParts(r.Dest)
		return single(ctx, c, r)
	}
	st := loadState(r.Dest)
	if st == nil || !st.matches(r.URL, p) {
		removeParts(r.Dest)
		st = newState(r.URL, p, r.Chunks)
	}
	f, err := os.OpenFile(PartPath(r.Dest), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Truncate(st.Size); err != nil {
		return err
	}
	d := &dl{c: c, r: r, st: st, f: f}
	for _, ch := range st.Chunks {
		d.done.Add(atomic.LoadInt64(&ch.Done))
	}
	if err := d.fetchAll(ctx); err != nil {
		st.save(r.Dest)
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return finish(r, st.Size)
}

func finish(r Request, expected int64) error {
	part := PartPath(r.Dest)
	fi, err := os.Stat(part)
	if err != nil {
		return err
	}
	if expected >= 0 && fi.Size() != expected {
		removeParts(r.Dest)
		return ErrSize
	}
	spec := r.Hash
	if spec == "" && r.SHA256 != "" {
		spec = "sha256:" + r.SHA256
	}
	if spec != "" {
		algo, want, _ := strings.Cut(spec, ":")
		sum, err := fileHash(part, algo)
		if err != nil {
			return err
		}
		if !strings.EqualFold(sum, want) {
			removeParts(r.Dest)
			return fmt.Errorf("%w: expected %s, got %s", ErrChecksum, want, sum)
		}
	}
	if err := os.Rename(part, r.Dest); err != nil {
		return err
	}
	os.Remove(statePath(r.Dest))
	return nil
}

func newHash(algo string) hash.Hash {
	switch algo {
	case "md5":
		return md5.New()
	case "sha1":
		return sha1.New()
	case "sha256":
		return sha256.New()
	case "sha512":
		return sha512.New()
	}
	return nil
}

// NormalizeHash turns "sha-256" and a hex digest into "sha256:hex", ok is false for algorithms that cannot be checked.
func NormalizeHash(algo, hexSum string) (string, bool) {
	a := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(algo)), "-", "")
	h := strings.ToLower(strings.TrimSpace(hexSum))
	if newHash(a) == nil || h == "" || len(h) != newHash(a).Size()*2 {
		return "", false
	}
	if _, err := hex.DecodeString(h); err != nil {
		return "", false
	}
	return a + ":" + h, true
}

func fileHash(path, algo string) (string, error) {
	h := newHash(algo)
	if h == nil {
		return "", fmt.Errorf("unsupported checksum type %q", algo)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func single(parent context.Context, c *http.Client, r Request) error {
	ctx, guard := newStallGuard(parent)
	defer guard.stop()
	req, err := newRequest(ctx, r)
	if err != nil {
		return err
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &StatusError{resp.StatusCode, resp.Status}
	}
	f, err := os.Create(PartPath(r.Dest))
	if err != nil {
		return err
	}
	defer f.Close()
	total := resp.ContentLength
	var written int64
	buf := make([]byte, 32<<10)
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			guard.touch()
			if err := r.Limiter.WaitN(ctx, n); err != nil {
				return err
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			written += int64(n)
			if r.OnProgress != nil && time.Since(last) > 200*time.Millisecond {
				r.OnProgress(written, total)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if r.OnProgress != nil {
		r.OnProgress(written, total)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return finish(r, total)
}

func newState(url string, p probeResult, want int) *state {
	n := int((p.size + minChunkSize - 1) / minChunkSize)
	if n > want {
		n = want
	}
	if n < 1 {
		n = 1
	}
	size := p.size / int64(n)
	st := &state{URL: url, Size: p.size, ETag: p.etag, LastModified: p.lastModified}
	var start int64
	for i := 0; i < n; i++ {
		end := start + size - 1
		if i == n-1 {
			end = p.size - 1
		}
		st.Chunks = append(st.Chunks, &chunk{Start: start, End: end})
		start = end + 1
	}
	return st
}

func (s *state) matches(url string, p probeResult) bool {
	if s.URL != url || s.Size != p.size {
		return false
	}
	if s.ETag != "" && p.etag != "" && s.ETag != p.etag {
		return false
	}
	if s.LastModified != "" && p.lastModified != "" && s.LastModified != p.lastModified {
		return false
	}
	for _, ch := range s.Chunks {
		if ch.Done < 0 || ch.Start+ch.Done > ch.End+1 {
			return false
		}
	}
	return true
}

func loadState(dest string) *state {
	b, err := os.ReadFile(statePath(dest))
	if err != nil {
		return nil
	}
	var s state
	if json.Unmarshal(b, &s) != nil || len(s.Chunks) == 0 {
		return nil
	}
	if _, err := os.Stat(PartPath(dest)); err != nil {
		return nil
	}
	return &s
}

func (s *state) save(dest string) {
	snap := state{URL: s.URL, Size: s.Size, ETag: s.ETag, LastModified: s.LastModified}
	for _, ch := range s.Chunks {
		snap.Chunks = append(snap.Chunks, &chunk{Start: ch.Start, End: ch.End, Done: atomic.LoadInt64(&ch.Done)})
	}
	b, err := json.Marshal(&snap)
	if err != nil {
		return
	}
	tmp := statePath(dest) + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, statePath(dest))
	}
}

type dl struct {
	c    *http.Client
	r    Request
	st   *state
	f    *os.File
	done atomic.Int64
}

func (d *dl) fetchAll(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	stop := make(chan struct{})
	var ticker sync.WaitGroup
	ticker.Add(1)
	go func() {
		defer ticker.Done()
		t := time.NewTicker(200 * time.Millisecond)
		defer t.Stop()
		saves := 0
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if d.r.OnProgress != nil {
					d.r.OnProgress(d.done.Load(), d.st.Size)
				}
				if saves++; saves%5 == 0 {
					d.st.save(d.r.Dest)
				}
			}
		}
	}()

	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	for _, ch := range d.st.Chunks {
		wg.Add(1)
		go func(ch *chunk) {
			defer wg.Done()
			if err := d.fetchChunk(ctx, ch); err != nil {
				once.Do(func() { firstErr = err; cancel() })
			}
		}(ch)
	}
	wg.Wait()
	close(stop)
	ticker.Wait()
	if firstErr != nil {
		return firstErr
	}
	if d.r.OnProgress != nil {
		d.r.OnProgress(d.done.Load(), d.st.Size)
	}
	return nil
}

func (d *dl) fetchChunk(ctx context.Context, ch *chunk) error {
	for attempt := 0; ; attempt++ {
		err := d.fetchOnce(ctx, ch)
		if err == nil || errors.Is(err, errChanged) || ctx.Err() != nil || attempt >= maxRetries {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * retryDelay):
		}
	}
}

func (d *dl) fetchOnce(parent context.Context, ch *chunk) error {
	start := ch.Start + atomic.LoadInt64(&ch.Done)
	if start > ch.End {
		return nil
	}
	ctx, guard := newStallGuard(parent)
	defer guard.stop()
	req, err := newRequest(ctx, d.r)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, ch.End))
	if d.st.ETag != "" {
		req.Header.Set("If-Range", d.st.ETag)
	} else if d.st.LastModified != "" {
		req.Header.Set("If-Range", d.st.LastModified)
	}
	resp, err := d.c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return errChanged
	}
	if resp.StatusCode != http.StatusPartialContent {
		return &StatusError{resp.StatusCode, resp.Status}
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", start)) {
		return fmt.Errorf("unexpected Content-Range %q", resp.Header.Get("Content-Range"))
	}
	buf := make([]byte, 64<<10)
	pos := start
	for pos <= ch.End {
		want := buf
		if remain := ch.End - pos + 1; remain < int64(len(want)) {
			want = want[:remain]
		}
		n, rerr := resp.Body.Read(want)
		if n > 0 {
			guard.touch()
			if err := d.r.Limiter.WaitN(ctx, n); err != nil {
				return err
			}
			if _, werr := d.f.WriteAt(want[:n], pos); werr != nil {
				return werr
			}
			pos += int64(n)
			atomic.AddInt64(&ch.Done, int64(n))
			d.done.Add(int64(n))
			guard.touch()
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if pos <= ch.End {
		return io.ErrUnexpectedEOF
	}
	return nil
}
