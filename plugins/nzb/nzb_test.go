package nzb

import (
	"bytes"
	"context"
	"fmt"
	"hash/crc32"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"godownloader/plugin"
)

func encode(name string, part int, begin int64, total int64, data []byte, corrupt bool) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "=ybegin part=%d total=2 line=128 size=%d name=%s\r\n", part, total, name)
	fmt.Fprintf(&b, "=ypart begin=%d end=%d\r\n", begin, begin+int64(len(data))-1)
	col := 0
	for _, c := range data {
		o := c + 42
		if o == 0 || o == '\n' || o == '\r' || o == '=' || o == '.' && col == 0 {
			b.WriteByte('=')
			o += 64
			col++
		}
		b.WriteByte(o)
		col++
		if col >= 128 {
			b.WriteString("\r\n")
			col = 0
		}
	}
	if col > 0 {
		b.WriteString("\r\n")
	}
	crc := crc32.ChecksumIEEE(data)
	if corrupt {
		crc ^= 1
	}
	fmt.Fprintf(&b, "=yend size=%d part=%d pcrc32=%08x\r\n", len(data), part, crc)
	return b.Bytes()
}

type fakeNNTP struct {
	ln       net.Listener
	articles map[string][]byte
	mu       sync.Mutex
	logins   int
	maxConns int
	cur      int
}

func startNNTP(t *testing.T, articles map[string][]byte) *fakeNNTP {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeNNTP{ln: ln, articles: articles}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *fakeNNTP) serve(c net.Conn) {
	defer c.Close()
	s.mu.Lock()
	s.cur++
	if s.cur > s.maxConns {
		s.maxConns = s.cur
	}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.cur--; s.mu.Unlock() }()
	fmt.Fprint(c, "200 welcome\r\n")
	buf := make([]byte, 1024)
	pending := ""
	authed := false
	for {
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		pending += string(buf[:n])
		for {
			i := strings.Index(pending, "\r\n")
			if i < 0 {
				break
			}
			line := pending[:i]
			pending = pending[i+2:]
			cmd, arg, _ := strings.Cut(line, " ")
			switch strings.ToUpper(cmd) {
			case "AUTHINFO":
				if strings.HasPrefix(strings.ToUpper(arg), "USER") {
					fmt.Fprint(c, "381 password\r\n")
				} else if strings.HasSuffix(arg, " secret") {
					authed = true
					s.mu.Lock()
					s.logins++
					s.mu.Unlock()
					fmt.Fprint(c, "281 ok\r\n")
				} else {
					fmt.Fprint(c, "481 bad\r\n")
				}
			case "BODY":
				if !authed {
					fmt.Fprint(c, "480 authentication required\r\n")
					continue
				}
				id := strings.Trim(arg, "<>")
				art, ok := s.articles[id]
				if !ok {
					fmt.Fprint(c, "430 no such article\r\n")
					continue
				}
				fmt.Fprint(c, "222 0 <"+id+">\r\n")
				for _, ln := range strings.Split(strings.TrimRight(string(art), "\r\n"), "\r\n") {
					if strings.HasPrefix(ln, ".") {
						ln = "." + ln
					}
					fmt.Fprint(c, ln+"\r\n")
				}
				fmt.Fprint(c, ".\r\n")
			case "QUIT":
				fmt.Fprint(c, "205 bye\r\n")
				return
			}
		}
	}
}

type creds struct{}

func (creds) Credentials(host string) (string, string, bool) { return "user", "secret", true }

func nzbServer(t *testing.T, doc string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(doc)) }))
	t.Cleanup(srv.Close)
	return srv
}

const nzbDoc = `<?xml version="1.0"?><nzb><file subject="[1/2] - &quot;movie.bin&quot; yEnc (1/2)"><segments>
<segment bytes="500" number="2">seg2@x</segment><segment bytes="500" number="1">seg1@x</segment></segments></file>
<file subject="Post - plain.txt - yEnc (1/1)"><segments><segment bytes="10" number="1">only@x</segment></segments></file></nzb>`

func TestNZBExpandsFilesAndDownloadsSegmentsInOrder(t *testing.T) {
	rnd := rand.New(rand.NewSource(3))
	data := make([]byte, 6000)
	rnd.Read(data)
	for i := 0; i < 40; i++ {
		data[i*100] = '='
		data[i*100+1] = 0xD6
		data[i*100+2] = 0xE0
		data[i*100+3] = 0xE3
	}
	half := 3000
	nntp := startNNTP(t, map[string][]byte{
		"seg1@x": encode("movie.bin", 1, 1, 6000, data[:half], false),
		"seg2@x": encode("movie.bin", 2, int64(half)+1, 6000, data[half:], false),
		"only@x": encode("plain.txt", 1, 1, 5, []byte("hello"), false),
	})
	srv := nzbServer(t, nzbDoc)
	host, port, _ := net.SplitHostPort(nntp.ln.Addr().String())
	var p int
	fmt.Sscan(port, &p)
	h := New(func() Server { return Server{Host: host, Port: p, Connections: 2} })
	u, _ := url.Parse(srv.URL + "/My Release.nzb")
	if !h.Matches(u) {
		t.Fatal("matches .nzb")
	}
	exp, err := h.Expand(context.Background(), http.DefaultClient, u)
	if err != nil || len(exp.Items) != 2 || exp.Items[0].Name != "movie.bin" || exp.Items[1].Name != "plain.txt" || exp.Package != "My Release" {
		t.Fatalf("%+v %v", exp, err)
	}
	if exp.Items[0].URL != "nzb://seg1@x,seg2@x" {
		t.Fatalf("segments must be sorted by number: %s", exp.Items[0].URL)
	}
	ctx := plugin.WithCredentials(context.Background(), creds{})
	dest := filepath.Join(t.TempDir(), "movie.bin")
	var last int64
	if err := h.Download(ctx, http.DefaultClient, exp.Items[0], dest, nil, func(d, _ int64) { last = d }); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, data) || last != 6000 {
		t.Fatalf("decoded content differs (%d bytes, progress %d)", len(got), last)
	}
	if nntp.logins < 1 || nntp.maxConns > 2 {
		t.Fatalf("logins=%d max connections=%d", nntp.logins, nntp.maxConns)
	}
}

func TestMissingCorruptAndUnauthenticatedArticles(t *testing.T) {
	data := []byte(strings.Repeat("abcdef", 50))
	nntp := startNNTP(t, map[string][]byte{
		"good@x": encode("a.bin", 1, 1, 300, data, false),
		"bad@x":  encode("a.bin", 1, 1, 300, data, true),
	})
	host, port, _ := net.SplitHostPort(nntp.ln.Addr().String())
	var p int
	fmt.Sscan(port, &p)
	h := New(func() Server { return Server{Host: host, Port: p, Connections: 1} })
	ctx := plugin.WithCredentials(context.Background(), creds{})
	run := func(ctx context.Context, ids string) error {
		return h.Download(ctx, http.DefaultClient, &plugin.Resolved{URL: "nzb://" + ids}, filepath.Join(t.TempDir(), "x.bin"), nil, func(int64, int64) {})
	}
	if err := run(ctx, "good@x"); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, "gone@x"); err == nil || !strings.Contains(err.Error(), "no longer available") {
		t.Fatalf("%v", err)
	}
	if err := run(ctx, "bad@x"); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("%v", err)
	}
	if err := run(context.Background(), "good@x"); err == nil {
		t.Fatal("without an account the server asks for authentication")
	}
	empty := New(func() Server { return Server{} })
	if err := empty.Download(ctx, http.DefaultClient, &plugin.Resolved{URL: "nzb://a"}, filepath.Join(t.TempDir(), "x"), nil, func(int64, int64) {}); err == nil || !strings.Contains(err.Error(), "no Usenet server") {
		t.Fatalf("%v", err)
	}
}

func TestInvalidNZBIsReported(t *testing.T) {
	srv := nzbServer(t, "this is not xml")
	h := New(func() Server { return Server{} })
	u, _ := url.Parse(srv.URL + "/x.nzb")
	if _, err := h.Expand(context.Background(), http.DefaultClient, u); err == nil {
		t.Fatal("invalid xml")
	}
	srv2 := nzbServer(t, `<nzb></nzb>`)
	u2, _ := url.Parse(srv2.URL + "/y.nzb")
	if _, err := h.Expand(context.Background(), http.DefaultClient, u2); err == nil || !strings.Contains(err.Error(), "no files") {
		t.Fatalf("%v", err)
	}
}
