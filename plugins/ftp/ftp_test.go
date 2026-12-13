package ftp

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"godownloader/plugin"
	"godownloader/transfer"
)

type server struct {
	ln       net.Listener
	files    map[string][]byte
	user     string
	pass     string
	mu       sync.Mutex
	rests    []int64
	pasvOnly bool
	cutAfter int
}

func newServer(t *testing.T, files map[string][]byte) *server {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{ln: ln, files: files}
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

func (s *server) addr() string { return s.ln.Addr().String() }

func (s *server) serve(c net.Conn) {
	defer c.Close()
	say := func(f string, a ...any) { fmt.Fprintf(c, f+"\r\n", a...) }
	say("220 ready")
	var data net.Listener
	var rest int64
	var user string
	buf := make([]byte, 4096)
	pending := ""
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
			case "USER":
				user = arg
				say("331 password please")
			case "PASS":
				if (s.user == "" && user == "anonymous") || (user == s.user && arg == s.pass) {
					say("230 welcome")
				} else {
					say("530 login incorrect")
				}
			case "TYPE":
				say("200 binary")
			case "SIZE":
				if b, ok := s.files[arg]; ok {
					say("213 %d", len(b))
				} else {
					say("550 no such file")
				}
			case "EPSV", "PASV":
				if strings.ToUpper(cmd) == "EPSV" && s.pasvOnly {
					say("500 unknown")
					continue
				}
				data, _ = net.Listen("tcp", "127.0.0.1:0")
				port := data.Addr().(*net.TCPAddr).Port
				if strings.ToUpper(cmd) == "EPSV" {
					say("229 Entering Extended Passive Mode (|||%d|)", port)
				} else {
					say("227 Entering Passive Mode (127,0,0,1,%d,%d)", port/256, port%256)
				}
			case "REST":
				rest, _ = strconv.ParseInt(arg, 10, 64)
				s.mu.Lock()
				s.rests = append(s.rests, rest)
				s.mu.Unlock()
				say("350 restarting at %d", rest)
			case "RETR":
				b, ok := s.files[arg]
				if !ok || data == nil {
					say("550 no such file")
					continue
				}
				say("150 opening data connection")
				dc, _ := data.Accept()
				out := b[rest:]
				if s.cutAfter > 0 && len(out) > s.cutAfter {
					out = out[:s.cutAfter]
					dc.Write(out)
					dc.Close()
					data.Close()
					return
				}
				dc.Write(out)
				dc.Close()
				data.Close()
				data = nil
				rest = 0
				say("226 done")
			case "NOOP":
				say("200 ok")
			case "QUIT":
				say("221 bye")
				return
			default:
				say("502 not implemented")
			}
		}
	}
}

func bigData(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return b
}

func parse(s string) *url.URL { u, _ := url.Parse(s); return u }

func TestResolveAndDownloadWithAnonymousLogin(t *testing.T) {
	data := bigData(300_000)
	s := newServer(t, map[string][]byte{"/pub/some file.bin": data})
	u := parse("ftp://" + s.addr() + "/pub/some%20file.bin")
	u.Path = "/pub/some file.bin"
	if !(Hoster{}).Matches(u) {
		t.Fatal("must match ftp")
	}
	r, err := Hoster{}.Resolve(context.Background(), nil, u)
	if err != nil || r.Name != "some file.bin" || r.Size != int64(len(data)) {
		t.Fatalf("%+v %v", r, err)
	}
	dest := filepath.Join(t.TempDir(), "out.bin")
	var last int64
	if err := (Hoster{}).Download(context.Background(), nil, r, dest, nil, func(d, tot int64) { last = d }); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, data) || last != int64(len(data)) {
		t.Fatal("content or progress wrong")
	}
	if _, err := os.Stat(transfer.PartPath(dest)); err == nil {
		t.Fatal("part file left behind")
	}
}

func TestLoginAndErrors(t *testing.T) {
	s := newServer(t, map[string][]byte{"/secret.bin": []byte("data")})
	s.user, s.pass = "bob", "pw"
	if _, err := (Hoster{}).Resolve(context.Background(), nil, parse("ftp://"+s.addr()+"/secret.bin")); err == nil || !strings.Contains(err.Error(), "login") {
		t.Fatalf("anonymous must be refused: %v", err)
	}
	if _, err := (Hoster{}).Resolve(context.Background(), nil, parse("ftp://bob:wrong@"+s.addr()+"/secret.bin")); err == nil {
		t.Fatal("wrong password")
	}
	r, err := Hoster{}.Resolve(context.Background(), nil, parse("ftp://bob:pw@"+s.addr()+"/secret.bin"))
	if err != nil || r.Size != 4 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := (Hoster{}).Resolve(context.Background(), nil, parse("ftp://bob:pw@"+s.addr()+"/missing.bin")); err == nil || !strings.Contains(err.Error(), "550") {
		t.Fatalf("%v", err)
	}
	if _, err := (Hoster{}).Resolve(context.Background(), nil, parse("ftp://bob:pw@"+s.addr()+"/dir/")); err == nil {
		t.Fatal("directories are not files")
	}
}

func TestPassiveFallbackAndResumeFromPartialFile(t *testing.T) {
	data := bigData(500_000)
	s := newServer(t, map[string][]byte{"/big.bin": data})
	s.pasvOnly = true
	u := parse("ftp://" + s.addr() + "/big.bin")
	r, err := Hoster{}.Resolve(context.Background(), nil, u)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "big.bin")

	s.cutAfter = 120_000
	err = Hoster{}.Download(context.Background(), nil, r, dest, nil, func(int64, int64) {})
	if err == nil {
		t.Fatal("a cut connection must be an error")
	}
	fi, serr := os.Stat(transfer.PartPath(dest))
	if serr != nil || fi.Size() != 120_000 {
		t.Fatalf("partial data must be kept: %v %v", fi, serr)
	}
	s.cutAfter = 0
	if err := (Hoster{}).Download(context.Background(), nil, r, dest, nil, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, data) {
		t.Fatal("resumed content differs")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.rests) == 0 || s.rests[len(s.rests)-1] != 120_000 {
		t.Fatalf("REST offsets: %v", s.rests)
	}
}

func TestCancelStopsTheTransfer(t *testing.T) {
	s := newServer(t, map[string][]byte{"/big.bin": bigData(2_000_000)})
	r, err := Hoster{}.Resolve(context.Background(), nil, parse("ftp://"+s.addr()+"/big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	lim := transfer.NewLimiter()
	lim.SetRate(50_000)
	dest := filepath.Join(t.TempDir(), "x")
	err = Hoster{}.Download(ctx, nil, r, dest, lim, func(d, _ int64) {
		if d > 10_000 {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("cancel must return an error")
	}
	if _, err := os.Stat(transfer.PartPath(dest)); err != nil {
		t.Fatal("partial file is kept for resume")
	}
}

type creds struct{}

func (creds) Credentials(host string) (string, string, bool) { return "bob", "pw", true }

func TestStoredAccountIsUsedWhenTheURLHasNoLogin(t *testing.T) {
	s := newServer(t, map[string][]byte{"/secret.bin": []byte("data")})
	s.user, s.pass = "bob", "pw"
	ctx := plugin.WithCredentials(context.Background(), creds{})
	r, err := Hoster{}.Resolve(ctx, nil, parse("ftp://"+s.addr()+"/secret.bin"))
	if err != nil || r.Size != 4 {
		t.Fatalf("%+v %v", r, err)
	}
	dest := filepath.Join(t.TempDir(), "s.bin")
	if err := (Hoster{}).Download(ctx, nil, r, dest, nil, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
}
