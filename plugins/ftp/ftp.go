package ftp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"godownloader/plugin"
	"godownloader/transfer"
)

type Hoster struct {
	Timeout time.Duration
}

func (Hoster) Name() string { return "ftp" }

func (Hoster) Matches(u *url.URL) bool { return u.Scheme == "ftp" && u.Host != "" }

func (h Hoster) timeout() time.Duration {
	if h.Timeout > 0 {
		return h.Timeout
	}
	return 30 * time.Second
}

type conn struct {
	c    net.Conn
	text *textproto.Conn
	host string
}

func (h Hoster) dial(ctx context.Context, u *url.URL) (*conn, error) {
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "21")
	}
	d := net.Dialer{Timeout: h.timeout()}
	c, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	cn := &conn{c: c, text: textproto.NewConn(c), host: u.Hostname()}
	if _, _, err := cn.text.ReadResponse(220); err != nil {
		c.Close()
		return nil, err
	}
	user, pass := "anonymous", "godownloader@example.invalid"
	if cu, cp, ok := plugin.CredentialsFor(ctx, u.Hostname()); ok && u.User == nil {
		user, pass = cu, cp
	}
	if u.User != nil {
		user = u.User.Username()
		if p, ok := u.User.Password(); ok {
			pass = p
		}
	}
	if _, _, err := cn.cmd(331, 230, "USER %s", user); err != nil {
		c.Close()
		return nil, err
	}
	if code, _, _ := cn.cmd(0, 0, "PASS %s", pass); code != 230 && code != 202 {
		c.Close()
		return nil, errors.New("login failed")
	}
	if _, _, err := cn.cmd(200, 200, "TYPE I"); err != nil {
		c.Close()
		return nil, err
	}
	return cn, nil
}

func (c *conn) cmd(want1, want2 int, format string, args ...any) (int, string, error) {
	if _, err := c.text.Cmd(format, args...); err != nil {
		return 0, "", err
	}
	code, msg, err := c.text.ReadResponse(0)
	var perr *textproto.Error
	if err != nil && !errors.As(err, &perr) {
		return 0, "", err
	}
	if want1 != 0 && code != want1 && code != want2 {
		return code, msg, fmt.Errorf("ftp %d %s", code, msg)
	}
	return code, msg, nil
}

func (c *conn) close() {
	c.text.Cmd("QUIT")
	c.c.Close()
}

func (c *conn) dataConn(ctx context.Context, timeout time.Duration) (net.Conn, error) {
	code, msg, err := c.cmd(0, 0, "EPSV")
	if err == nil && code == 229 {
		if i := strings.Index(msg, "|||"); i >= 0 {
			if j := strings.Index(msg[i+3:], "|"); j > 0 {
				port := msg[i+3 : i+3+j]
				d := net.Dialer{Timeout: timeout}
				return d.DialContext(ctx, "tcp", net.JoinHostPort(c.host, port))
			}
		}
	}
	code, msg, err = c.cmd(227, 227, "PASV")
	if err != nil {
		return nil, err
	}
	open, closeP := strings.Index(msg, "("), strings.Index(msg, ")")
	if open < 0 || closeP < open {
		return nil, fmt.Errorf("unexpected PASV reply %q", msg)
	}
	parts := strings.Split(msg[open+1:closeP], ",")
	if len(parts) != 6 {
		return nil, fmt.Errorf("unexpected PASV reply %q", msg)
	}
	p1, _ := strconv.Atoi(strings.TrimSpace(parts[4]))
	p2, _ := strconv.Atoi(strings.TrimSpace(parts[5]))
	d := net.Dialer{Timeout: timeout}
	return d.DialContext(ctx, "tcp", net.JoinHostPort(c.host, strconv.Itoa(p1*256+p2)))
}

func remotePath(u *url.URL) string {
	p := u.Path
	if p == "" {
		p = "/"
	}
	return p
}

func (h Hoster) Resolve(ctx context.Context, _ *http.Client, u *url.URL) (*plugin.Resolved, error) {
	if strings.HasSuffix(u.Path, "/") || u.Path == "" {
		return nil, errors.New("this is a directory, not a file")
	}
	cn, err := h.dial(ctx, u)
	if err != nil {
		return nil, err
	}
	defer cn.close()
	size := int64(-1)
	code, msg, err := cn.cmd(0, 0, "SIZE %s", remotePath(u))
	if err != nil {
		return nil, err
	}
	switch code {
	case 213:
		size, _ = strconv.ParseInt(strings.TrimSpace(msg), 10, 64)
	case 550:
		return nil, fmt.Errorf("550 file not found: %s", strings.TrimSpace(msg))
	}
	name, _ := url.PathUnescape(path.Base(u.Path))
	return &plugin.Resolved{Name: name, Size: size, URL: u.String()}, nil
}

func (h Hoster) Download(ctx context.Context, _ *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	u, err := url.Parse(r.URL)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(path.Dir(dest), 0o755); err != nil {
		return err
	}
	part := transfer.PartPath(dest)
	var offset int64
	if fi, err := os.Stat(part); err == nil && (r.Size < 0 || fi.Size() < r.Size) {
		offset = fi.Size()
	}
	cn, err := h.dial(ctx, u)
	if err != nil {
		return err
	}
	defer cn.close()
	if offset > 0 {
		if code, _, err := cn.cmd(0, 0, "REST %d", offset); err != nil || code != 350 {
			offset = 0
		}
	}
	data, err := cn.dataConn(ctx, h.timeout())
	if err != nil {
		return err
	}
	defer data.Close()
	if code, msg, err := cn.cmd(0, 0, "RETR %s", remotePath(u)); err != nil || (code != 150 && code != 125) {
		if err != nil {
			return err
		}
		return fmt.Errorf("ftp %d %s", code, strings.TrimSpace(msg))
	}
	flags := os.O_CREATE | os.O_WRONLY
	if offset > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	stop := context.AfterFunc(ctx, func() { data.Close() })
	defer stop()
	done := offset
	buf := make([]byte, 64<<10)
	br := bufio.NewReaderSize(data, 256<<10)
	for {
		n, rerr := br.Read(buf)
		if n > 0 {
			if err := limiter.WaitN(ctx, n); err != nil {
				return err
			}
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			progress(done, r.Size)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return rerr
		}
	}
	data.Close()
	if code, msg, err := cn.cmd(0, 0, "NOOP"); err == nil && code >= 400 {
		return fmt.Errorf("ftp %d %s", code, msg)
	}
	if r.Size >= 0 && done != r.Size {
		return fmt.Errorf("transfer ended early: %d of %d bytes", done, r.Size)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(part, dest)
}
