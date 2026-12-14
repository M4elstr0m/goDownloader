package transfer

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func init() { retryDelay = time.Millisecond }

func payload(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

type limitWriter struct {
	http.ResponseWriter
	budget *atomic.Int64
}

func (w limitWriter) Write(p []byte) (int, error) {
	if w.budget.Add(-int64(len(p))) < 0 {
		return 0, errors.New("simulated drop")
	}
	return w.ResponseWriter.Write(p)
}

type server struct {
	*httptest.Server
	data   atomic.Pointer[[]byte]
	etag   atomic.Pointer[string]
	budget atomic.Int64
	served atomic.Int64
}

func newServer(t *testing.T, data []byte) *server {
	s := &server{}
	s.data.Store(&data)
	e := `"v1"`
	s.etag.Store(&e)
	s.budget.Store(1 << 60)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.budget.Load() <= 0 {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		w.Header().Set("ETag", *s.etag.Load())
		cw := &countWriter{ResponseWriter: w, n: &s.served}
		http.ServeContent(limitWriter{cw, &s.budget}, r, "f.bin", time.Time{}, bytes.NewReader(*s.data.Load()))
	}))
	t.Cleanup(s.Close)
	return s
}

type countWriter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (w *countWriter) Write(p []byte) (int, error) {
	w.n.Add(int64(len(p)))
	return w.ResponseWriter.Write(p)
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestChunkedDownload(t *testing.T) {
	data := payload(t, 5<<20+123)
	s := newServer(t, data)
	dest := filepath.Join(t.TempDir(), "out.bin")
	err := Download(context.Background(), http.DefaultClient, Request{URL: s.URL, Dest: dest, Chunks: 4, SHA256: sum(data)})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
	if _, err := os.Stat(PartPath(dest)); !os.IsNotExist(err) {
		t.Fatal("part file left behind")
	}
}

func TestResumeUsesPartialData(t *testing.T) {
	data := payload(t, 4<<20)
	s := newServer(t, data)
	dest := filepath.Join(t.TempDir(), "out.bin")
	req := Request{URL: s.URL, Dest: dest, Chunks: 4}

	s.budget.Store(2 << 20)
	if err := Download(context.Background(), http.DefaultClient, req); err == nil {
		t.Fatal("expected failure while server drops")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("destination must not exist after failure")
	}
	if _, err := os.Stat(statePath(dest)); err != nil {
		t.Fatal("state sidecar missing:", err)
	}

	s.budget.Store(1 << 60)
	s.served.Store(0)
	req.SHA256 = sum(data)
	if err := Download(context.Background(), http.DefaultClient, req); err != nil {
		t.Fatal(err)
	}
	if s.served.Load() >= int64(len(data)) {
		t.Fatalf("resume re-downloaded everything: served %d of %d", s.served.Load(), len(data))
	}
}

func TestChangedRemoteRestarts(t *testing.T) {
	old := payload(t, 3<<20)
	s := newServer(t, old)
	dest := filepath.Join(t.TempDir(), "out.bin")
	req := Request{URL: s.URL, Dest: dest, Chunks: 3}

	s.budget.Store(1 << 20)
	if err := Download(context.Background(), http.DefaultClient, req); err == nil {
		t.Fatal("expected failure")
	}

	fresh := payload(t, 3<<20)
	s.data.Store(&fresh)
	e := `"v2"`
	s.etag.Store(&e)
	s.budget.Store(1 << 60)
	req.SHA256 = sum(fresh)
	if err := Download(context.Background(), http.DefaultClient, req); err != nil {
		t.Fatal(err)
	}
}

func TestServerWithoutRanges(t *testing.T) {
	data := payload(t, 700_000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "700000")
		w.Write(data)
	}))
	defer srv.Close()
	dest := filepath.Join(t.TempDir(), "sub", "plain.bin")
	if err := Download(context.Background(), http.DefaultClient, Request{URL: srv.URL, Dest: dest, Chunks: 8, SHA256: sum(data)}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
}

func TestChecksumMismatch(t *testing.T) {
	data := payload(t, 2<<20)
	s := newServer(t, data)
	dest := filepath.Join(t.TempDir(), "out.bin")
	err := Download(context.Background(), http.DefaultClient, Request{URL: s.URL, Dest: dest, Chunks: 2, SHA256: "00"})
	if !errors.Is(err, ErrChecksum) {
		t.Fatalf("want ErrChecksum, got %v", err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("bad file must not be published")
	}
	if _, err := os.Stat(PartPath(dest)); !os.IsNotExist(err) {
		t.Fatal("bad part must be removed")
	}
}

func TestEmptyFile(t *testing.T) {
	s := newServer(t, nil)
	dest := filepath.Join(t.TempDir(), "empty")
	if err := Download(context.Background(), http.DefaultClient, Request{URL: s.URL, Dest: dest}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dest); err != nil || fi.Size() != 0 {
		t.Fatal("empty file not created", err)
	}
}

func TestCancelKeepsResumableState(t *testing.T) {
	data := payload(t, 4<<20)
	s := newServer(t, data)
	dest := filepath.Join(t.TempDir(), "out.bin")
	ctx, cancel := context.WithCancel(context.Background())
	s.budget.Store(1 << 20)
	req := Request{URL: s.URL, Dest: dest, Chunks: 4, OnProgress: func(d, _ int64) {
		if d > 0 {
			cancel()
		}
	}}
	if err := Download(ctx, http.DefaultClient, req); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(statePath(dest)); err != nil {
		t.Fatal(err)
	}
}

func TestLimiterSlowsDownload(t *testing.T) {
	data := payload(t, 300<<10)
	s := newServer(t, data)
	lim := NewLimiter()
	lim.SetRate(200 << 10)
	dest := filepath.Join(t.TempDir(), "out.bin")
	start := time.Now()
	if err := Download(context.Background(), http.DefaultClient, Request{URL: s.URL, Dest: dest, Chunks: 1, Limiter: lim}); err != nil {
		t.Fatal(err)
	}
	if el := time.Since(start); el < 400*time.Millisecond {
		t.Fatalf("300KiB at 200KiB/s finished in %v", el)
	}
}

func TestStatusErrorClassification(t *testing.T) {
	for code, temporary := range map[int]bool{503: true, 429: true, 408: true, 404: false, 403: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "x", code)
		}))
		err := Download(context.Background(), http.DefaultClient, Request{URL: srv.URL, Dest: filepath.Join(t.TempDir(), "f")})
		srv.Close()
		var se *StatusError
		if !errors.As(err, &se) || se.Code != code || se.Temporary() != temporary {
			t.Errorf("%d: %v", code, err)
		}
	}
}

func TestStalledServerTimesOutAndRetries(t *testing.T) {
	old := stallTimeout
	stallTimeout = 300 * time.Millisecond
	defer func() { stallTimeout = old }()
	data := payload(t, 2<<20)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start, end int64
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end)
		if end >= int64(len(data)) {
			end = int64(len(data)) - 1
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		if start == 0 && end == 0 {
			w.Write(data[:1])
			return
		}
		if hits.Add(1) == 1 {
			w.Write(data[start : start+100_000])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.Write(data[start : end+1])
	}))
	defer srv.Close()
	dest := filepath.Join(t.TempDir(), "out.bin")
	begin := time.Now()
	if err := Download(context.Background(), http.DefaultClient, Request{URL: srv.URL, Dest: dest, Chunks: 1, SHA256: sum(data)}); err != nil {
		t.Fatal(err)
	}
	if time.Since(begin) > 10*time.Second {
		t.Fatal("stall detection too slow")
	}
}

func TestStalledSingleStreamFails(t *testing.T) {
	old := stallTimeout
	stallTimeout = 200 * time.Millisecond
	defer func() { stallTimeout = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	err := Download(context.Background(), http.DefaultClient, Request{URL: srv.URL, Dest: filepath.Join(t.TempDir(), "x")})
	if err == nil {
		t.Fatal("a stalled stream must fail instead of hanging forever")
	}
}

func FuzzContentRangeTotal(f *testing.F) {
	for _, s := range []string{"bytes 0-0/10", "bytes */5", "", "bytes 1-2/", "bytes 0-0/-4", "/", "bytes 0-0/99999999999999999999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if n, ok := parseContentRangeTotal(s); ok && n < 0 {
			t.Fatalf("negative total from %q", s)
		}
	})
}

func TestAnyChecksumTypeIsVerified(t *testing.T) {
	data := payload(t, 300_000)
	s := newServer(t, data)
	md5sum := md5.Sum(data)
	sha1sum := sha1.Sum(data)
	sha512sum := sha512.Sum512(data)
	for name, spec := range map[string]string{
		"md5":    "md5:" + hex.EncodeToString(md5sum[:]),
		"sha1":   "sha1:" + hex.EncodeToString(sha1sum[:]),
		"sha512": "sha512:" + hex.EncodeToString(sha512sum[:]),
	} {
		dest := filepath.Join(t.TempDir(), name+".bin")
		if err := Download(context.Background(), http.DefaultClient, Request{URL: s.URL, Dest: dest, Chunks: 2, Hash: spec}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	dest := filepath.Join(t.TempDir(), "bad.bin")
	err := Download(context.Background(), http.DefaultClient, Request{URL: s.URL, Dest: dest, Chunks: 2, Hash: "md5:" + strings.Repeat("0", 32)})
	if !errors.Is(err, ErrChecksum) {
		t.Fatalf("a wrong checksum must fail: %v", err)
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatal("a corrupt file must not be kept")
	}
	if got, ok := NormalizeHash("SHA-256", strings.Repeat("A", 64)); !ok || got != "sha256:"+strings.Repeat("a", 64) {
		t.Fatalf("%q %v", got, ok)
	}
	if _, ok := NormalizeHash("sha3-256", strings.Repeat("a", 64)); ok {
		t.Fatal("unsupported algorithm accepted")
	}
}
