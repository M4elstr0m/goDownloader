package nzb

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"godownloader/plugin"
	"godownloader/transfer"
)

type Server struct {
	Host        string
	Port        int
	TLS         bool
	Connections int
}

type Hoster struct {
	Server func() Server
}

func New(server func() Server) *Hoster { return &Hoster{Server: server} }

func (*Hoster) Name() string { return "nzb" }

func (*Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && strings.HasSuffix(strings.ToLower(u.Path), ".nzb")
}

type segment struct {
	Bytes  int64  `xml:"bytes,attr"`
	Number int    `xml:"number,attr"`
	ID     string `xml:",chardata"`
}

type file struct {
	Subject  string    `xml:"subject,attr"`
	Segments []segment `xml:"segments>segment"`
}

type document struct {
	Files []file `xml:"file"`
}

var trailer = regexp.MustCompile(`(?i)\s*-?\s*yEnc.*$`)

var quoted = regexp.MustCompile(`"([^"]+)"`)

func fileName(subject string) string {
	if m := quoted.FindStringSubmatch(subject); m != nil {
		return m[1]
	}
	s := strings.TrimSpace(trailer.ReplaceAllString(subject, ""))
	if i := strings.LastIndex(s, " - "); i >= 0 {
		s = s[i+3:]
	}
	return strings.TrimSpace(s)
}

func (h *Hoster) Resolve(context.Context, *http.Client, *url.URL) (*plugin.Resolved, error) {
	return nil, errors.New("nzb files are expanded, not resolved")
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	var doc document
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("not a valid NZB file: %w", err)
	}
	exp := &plugin.Expansion{Package: plugin.Sanitize(strings.TrimSuffix(filepath.Base(u.Path), filepath.Ext(u.Path)))}
	for i, f := range doc.Files {
		if len(f.Segments) == 0 {
			continue
		}
		var size int64
		ids := make([]string, 0, len(f.Segments))
		segs := append([]segment(nil), f.Segments...)
		for a := 1; a < len(segs); a++ {
			for b := a; b > 0 && segs[b].Number < segs[b-1].Number; b-- {
				segs[b], segs[b-1] = segs[b-1], segs[b]
			}
		}
		for _, s := range segs {
			size += s.Bytes
			ids = append(ids, strings.TrimSpace(s.ID))
		}
		exp.Items = append(exp.Items, &plugin.Resolved{
			Source: fmt.Sprintf("%s#file=%d", u.String(), i),
			Name:   plugin.Sanitize(fileName(f.Subject)),
			Size:   -1,
			URL:    "nzb://" + strings.Join(ids, ","),
		})
		_ = size
	}
	if len(exp.Items) == 0 {
		return nil, errors.New("the NZB file lists no files")
	}
	return exp, nil
}

type nntp struct {
	conn net.Conn
	text *textproto.Conn
}

func (h *Hoster) dial(ctx context.Context, srv Server, user, pass string) (*nntp, error) {
	addr := net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port))
	d := net.Dialer{Timeout: 20 * time.Second}
	var conn net.Conn
	var err error
	if srv.TLS {
		conn, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: srv.Host}}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	n := &nntp{conn: conn, text: textproto.NewConn(conn)}
	if _, _, err := n.text.ReadResponse(200); err != nil {
		if code := codeOf(err); code != 201 {
			conn.Close()
			return nil, err
		}
	}
	if user != "" {
		if _, _, err := n.cmd(381, 281, "AUTHINFO USER %s", user); err != nil {
			code := codeOf(err)
			if code != 281 {
				conn.Close()
				return nil, err
			}
		} else if code, _, err := n.cmd(0, 0, "AUTHINFO PASS %s", pass); err != nil || code != 281 {
			conn.Close()
			return nil, errors.New("usenet login failed")
		}
	}
	return n, nil
}

func codeOf(err error) int {
	var pe *textproto.Error
	if errors.As(err, &pe) {
		return pe.Code
	}
	return 0
}

func (n *nntp) cmd(want1, want2 int, format string, args ...any) (int, string, error) {
	if _, err := n.text.Cmd(format, args...); err != nil {
		return 0, "", err
	}
	code, msg, err := n.text.ReadResponse(0)
	var pe *textproto.Error
	if err != nil && !errors.As(err, &pe) {
		return 0, "", err
	}
	if want1 != 0 && code != want1 && code != want2 {
		return code, msg, &textproto.Error{Code: code, Msg: msg}
	}
	return code, msg, nil
}

func (n *nntp) body(id string) ([]byte, error) {
	code, msg, err := n.cmd(0, 0, "BODY <%s>", strings.Trim(id, "<>"))
	if err != nil {
		return nil, err
	}
	switch code {
	case 222:
	case 430:
		return nil, fmt.Errorf("article %s is no longer available on the server", id)
	default:
		return nil, fmt.Errorf("nntp %d %s", code, msg)
	}
	var buf bytes.Buffer
	r := n.text.DotReader()
	if _, err := io.Copy(&buf, io.LimitReader(r, 64<<20)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (n *nntp) close() {
	n.text.Cmd("QUIT")
	n.conn.Close()
}

type decoded struct {
	data   []byte
	begin  int64
	total  int64
	name   string
	crc    uint32
	hasCRC bool
}

func yenc(body []byte) (*decoded, error) {
	lines := bytes.Split(body, []byte("\n"))
	d := &decoded{begin: 1}
	var out bytes.Buffer
	inData := false
	for _, ln := range lines {
		ln = bytes.TrimRight(ln, "\r")
		switch {
		case bytes.HasPrefix(ln, []byte("=ybegin ")):
			d.total = attrInt(ln, "size")
			d.name = attrStr(ln, "name")
			inData = true
		case bytes.HasPrefix(ln, []byte("=ypart ")):
			d.begin = attrInt(ln, "begin")
		case bytes.HasPrefix(ln, []byte("=yend ")):
			if v := attrStr(ln, "pcrc32"); v != "" {
				if c, err := strconv.ParseUint(v, 16, 32); err == nil {
					d.crc, d.hasCRC = uint32(c), true
				}
			} else if v := attrStr(ln, "crc32"); v != "" {
				if c, err := strconv.ParseUint(v, 16, 32); err == nil {
					d.crc, d.hasCRC = uint32(c), true
				}
			}
			inData = false
		case inData:
			for i := 0; i < len(ln); i++ {
				c := ln[i]
				if c == '=' && i+1 < len(ln) {
					i++
					c = ln[i] - 64
				}
				out.WriteByte(c - 42)
			}
		}
	}
	if out.Len() == 0 {
		return nil, errors.New("the article has no yEnc data")
	}
	d.data = out.Bytes()
	if d.hasCRC && crc32.ChecksumIEEE(d.data) != d.crc {
		return nil, errors.New("yEnc checksum mismatch, the article is damaged")
	}
	return d, nil
}

func attrStr(line []byte, key string) string {
	s := string(line)
	i := strings.Index(s, key+"=")
	if i < 0 {
		return ""
	}
	rest := s[i+len(key)+1:]
	if key == "name" {
		return strings.TrimSpace(rest)
	}
	if j := strings.IndexByte(rest, ' '); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func attrInt(line []byte, key string) int64 {
	v, _ := strconv.ParseInt(attrStr(line, key), 10, 64)
	return v
}

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	srv := h.Server()
	if srv.Host == "" {
		return errors.New("no Usenet server is configured (Settings, Usenet)")
	}
	if srv.Port == 0 {
		srv.Port = 563
		if !srv.TLS {
			srv.Port = 119
		}
	}
	ids := strings.Split(strings.TrimPrefix(r.URL, "nzb://"), ",")
	user, pass, _ := plugin.CredentialsFor(ctx, srv.Host)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	part := transfer.PartPath(dest)
	f, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	conns := srv.Connections
	if conns < 1 {
		conns = 2
	}
	if conns > len(ids) {
		conns = len(ids)
	}
	jobs := make(chan int)
	var done atomic.Int64
	var total atomic.Int64
	var progressMu sync.Mutex
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fail := func(err error) { once.Do(func() { firstErr = err; cancel() }) }
	for w := 0; w < conns; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := h.dial(ctx, srv, user, pass)
			if err != nil {
				fail(err)
				return
			}
			defer conn.close()
			for i := range jobs {
				body, err := conn.body(ids[i])
				if err != nil {
					fail(err)
					return
				}
				d, err := yenc(body)
				if err != nil {
					fail(fmt.Errorf("segment %d: %w", i+1, err))
					return
				}
				if err := limiter.WaitN(ctx, len(d.data)); err != nil {
					fail(err)
					return
				}
				if _, err := f.WriteAt(d.data, d.begin-1); err != nil {
					fail(err)
					return
				}
				if d.total > 0 {
					total.Store(d.total)
				}
				progressMu.Lock()
				progress(done.Add(int64(len(d.data))), total.Load())
				progressMu.Unlock()
			}
		}()
	}
feed:
	for i := range ids {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if t := total.Load(); t > 0 {
		if fi, err := os.Stat(part); err == nil && fi.Size() != t {
			return fmt.Errorf("the file has %d bytes but %d were expected", fi.Size(), t)
		}
	}
	return os.Rename(part, dest)
}

var _ = bufio.NewReader
