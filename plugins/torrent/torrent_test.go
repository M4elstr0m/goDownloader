package torrent

import (
	"bytes"
	"context"
	"crypto/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	at "github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"godownloader/plugin"
)

func seeder(t *testing.T, files map[string][]byte) (magnet string, peer string, remotes func() []string) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "pack")
	for name, data := range files {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, data, 0o644)
	}
	info := metainfo.Info{PieceLength: 16384}
	if err := info.BuildFromFilePath(root); err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{}
	mi.InfoBytes, _ = bencode.Marshal(info)
	cfg := at.NewDefaultClientConfig()
	cfg.DataDir = dir
	cfg.NoDHT = true
	cfg.DisableTrackers = true
	cfg.Seed = true
	cfg.DisableIPv6 = true
	var seenMu sync.Mutex
	var seen []string
	cfg.Callbacks.PeerConnAdded = append(cfg.Callbacks.PeerConnAdded, func(pc *at.PeerConn) {
		seenMu.Lock()
		seen = append(seen, pc.RemoteAddr.String())
		seenMu.Unlock()
	})
	cfg.DisableUTP = true
	cfg.NoDefaultPortForwarding = true
	cfg.SetListenAddr("127.0.0.1:0")
	cl, err := at.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	tor, err := cl.AddTorrent(&mi)
	if err != nil {
		t.Fatal(err)
	}
	<-tor.GotInfo()
	tor.VerifyData()
	port := cl.LocalPort()
	peer = net.JoinHostPort("127.0.0.1", itoa(port))
	m := metainfo.Magnet{InfoHash: mi.HashInfoBytes(), DisplayName: "pack"}
	return m.String() + "&x.pe=" + peer, peer, func() []string {
		seenMu.Lock()
		defer seenMu.Unlock()
		return append([]string(nil), seen...)
	}
}

func itoa(n int) string {
	return strings.TrimSpace(strings.Replace(string(rune('0'+0)), "0", "", 1)) + intToStr(n)
}

func intToStr(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func payload(n int) []byte { b := make([]byte, n); rand.Read(b); return b }

func hoster(t *testing.T) *Hoster {
	h := New(func() string { return t.TempDir() })
	h.NoDHT = true
	t.Cleanup(h.Close)
	return h
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatches(t *testing.T) {
	h := New(nil)
	for _, ok := range []string{"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=x", "https://example.org/a/file.torrent"} {
		if !h.Matches(u(ok)) {
			t.Errorf("%s", ok)
		}
	}
	for _, bad := range []string{"magnet:?dn=x", "https://example.org/file.zip", "ftp://x/y.torrent"} {
		if h.Matches(u(bad)) {
			t.Errorf("%s", bad)
		}
	}
}

func TestExpandAndDownloadOneFileOfAMultiFileTorrent(t *testing.T) {
	a, b := payload(70_000), payload(40_000)
	magnet, _, _ := seeder(t, map[string][]byte{"a.bin": a, "sub/b.bin": b})
	h := hoster(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	exp, err := h.Expand(ctx, http.DefaultClient, u(magnet))
	if err != nil || len(exp.Items) != 2 {
		t.Fatalf("%v %+v", err, exp)
	}
	var item *plugin.Resolved
	for _, it := range exp.Items {
		if it.Name == "b.bin" {
			item = it
		}
	}
	if item == nil || item.Size != int64(len(b)) || !strings.Contains(item.URL, "so=") {
		t.Fatalf("%+v", exp.Items)
	}
	dest := filepath.Join(t.TempDir(), "out", "b.bin")
	var last int64
	if err := h.Download(ctx, http.DefaultClient, item, dest, nil, func(done, total int64) { last = done }); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, b) || last != int64(len(b)) {
		t.Fatalf("content differs (%d bytes, progress %d)", len(got), last)
	}
}

func TestOutgoingConnectionsUseTheBoundAddress(t *testing.T) {
	data := payload(50_000)
	magnet, _, remotes := seeder(t, map[string][]byte{"only.bin": data})
	h := hoster(t)
	ctx, cancel := context.WithTimeout(plugin.WithOption(context.Background(), "bind-ip", "127.0.0.2"), 60*time.Second)
	defer cancel()
	exp, err := h.Expand(ctx, http.DefaultClient, u(magnet))
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "only.bin")
	var seen []string
	if err := h.Download(ctx, http.DefaultClient, exp.Items[0], dest, nil, func(int64, int64) { seen = append(seen, remotes()...) }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
	seen = append(seen, remotes()...)
	if len(seen) == 0 {
		t.Fatal("the seeder never listed the peer")
	}
	for _, r := range seen {
		if !strings.HasPrefix(r, "127.0.0.2:") {
			t.Fatalf("the seeder saw a peer that is not the bound address: %v", seen)
		}
	}
}

func TestNothingConnectsWhenTheBoundInterfaceIsGone(t *testing.T) {
	h := hoster(t)
	ctx := plugin.WithOption(context.Background(), "bind-error", "network interface wg0 is down, refusing to connect outside of it")
	if _, err := h.Expand(ctx, http.DefaultClient, u("magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567")); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Fatalf("%v", err)
	}
	if h.client != nil {
		t.Fatal("a client was started although the interface is missing")
	}
}
