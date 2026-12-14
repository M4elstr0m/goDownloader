package torrent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	at "github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"

	"godownloader/plugin"
	"godownloader/transfer"
)

const (
	metadataTimeout = 2 * time.Minute
	maxTorrentFile  = 8 << 20
)

type Hoster struct {
	DataDir  func() string
	NoDHT    bool
	mu       sync.Mutex
	client   *at.Client
	bindIP   string
	active   map[string]int
	metaDirs map[string]string
}

func New(dataDir func() string) *Hoster { return &Hoster{DataDir: dataDir} }

func (*Hoster) Name() string { return "torrent" }

func isMagnet(u *url.URL) bool {
	return u.Scheme == "magnet" && strings.Contains(strings.ToLower(u.RawQuery), "xt=urn:btih:")
}

func (*Hoster) Matches(u *url.URL) bool {
	if isMagnet(u) {
		return true
	}
	return (u.Scheme == "http" || u.Scheme == "https") && strings.HasSuffix(strings.ToLower(u.Path), ".torrent")
}

func (h *Hoster) dir() string {
	if h.DataDir != nil {
		if d := h.DataDir(); d != "" {
			return d
		}
	}
	if base, err := os.UserCacheDir(); err == nil {
		return filepath.Join(base, "godownloader", "torrents")
	}
	return filepath.Join(os.TempDir(), "godl-torrents")
}

func (h *Hoster) getClient(ctx context.Context) (*at.Client, error) {
	if msg := plugin.Option(ctx, "bind-error"); msg != "" {
		return nil, errors.New(msg)
	}
	bindIP := plugin.Option(ctx, "bind-ip")
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.client != nil && h.bindIP == bindIP {
		return h.client, nil
	}
	if h.client != nil {
		h.client.Close()
		h.client = nil
	}
	cfg := at.NewDefaultClientConfig()
	cfg.DataDir = filepath.Join(h.dir(), "data")
	cfg.Seed = false
	cfg.NoDHT = h.NoDHT
	cfg.ListenPort = 0
	cfg.DisableIPv6 = true
	cfg.NoDefaultPortForwarding = true
	if bindIP != "" {
		cfg.SetListenAddr(net.JoinHostPort(bindIP, "0"))
		dialer := &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(bindIP)}, Timeout: 15 * time.Second}
		cfg.HTTPDialContext = dialer.DialContext
		cfg.TrackerDialContext = dialer.DialContext
		listen := func(string, string) (net.PacketConn, error) {
			return net.ListenPacket("udp4", net.JoinHostPort(bindIP, "0"))
		}
		cfg.TrackerListenPacket = listen
		cfg.ListenPacket = listen
		cfg.DialForPeerConns = false
	}
	c, err := at.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	if bindIP != "" {
		peerDialer := &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(bindIP)}, Timeout: 20 * time.Second}
		c.AddDialer(at.NetworkDialer{Network: "tcp4", Dialer: peerDialer})
	}
	h.client, h.bindIP = c, bindIP
	if h.active == nil {
		h.active = map[string]int{}
	}
	return c, nil
}

func (h *Hoster) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.client != nil {
		h.client.Close()
		h.client = nil
	}
}

func fetchTorrent(ctx context.Context, c *http.Client, u *url.URL) (*metainfo.MetaInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", resp.Status)
	}
	return metainfo.Load(io.LimitReader(resp.Body, maxTorrentFile))
}

func magnetFor(mi *metainfo.MetaInfo, info *metainfo.Info, index int, peers []string) string {
	m := metainfo.Magnet{InfoHash: mi.HashInfoBytes(), DisplayName: info.Name, Trackers: mi.UpvertedAnnounceList().DistinctValues()}
	v := m.String()
	for _, p := range peers {
		v += "&x.pe=" + url.QueryEscape(p)
	}
	return v + "&so=" + strconv.Itoa(index)
}

func (h *Hoster) metaPath(hash string) string { return filepath.Join(h.dir(), "meta", hash+".torrent") }

func (h *Hoster) saveMeta(mi *metainfo.MetaInfo) {
	hash := mi.HashInfoBytes().HexString()
	os.MkdirAll(filepath.Dir(h.metaPath(hash)), 0o700)
	if f, err := os.Create(h.metaPath(hash)); err == nil {
		mi.Write(f)
		f.Close()
	}
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	name := "torrent"
	if isMagnet(u) {
		if m, err := metainfo.ParseMagnetUri(u.String()); err == nil && m.DisplayName != "" {
			name = m.DisplayName
		}
	}
	return &plugin.Resolved{Name: plugin.Sanitize(name), Size: -1, URL: u.String()}, nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	cl, err := h.getClient(ctx)
	if err != nil {
		return nil, err
	}
	var t *at.Torrent
	if isMagnet(u) {
		t, err = cl.AddMagnet(u.String())
	} else {
		var mi *metainfo.MetaInfo
		if mi, err = fetchTorrent(ctx, c, u); err != nil {
			return nil, err
		}
		h.saveMeta(mi)
		t, err = cl.AddTorrent(mi)
	}
	if err != nil {
		return nil, err
	}
	hash := t.InfoHash().HexString()
	defer h.release(hash)
	h.hold(hash)
	select {
	case <-t.GotInfo():
	case <-time.After(metadataTimeout):
		return nil, errors.New("no peer delivered the torrent description in time")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	mi := t.Metainfo()
	h.saveMeta(&mi)
	info := t.Info()
	var peers []string
	if isMagnet(u) {
		peers = u.Query()["x.pe"]
	}
	exp := &plugin.Expansion{Package: plugin.Sanitize(info.Name)}
	for i, f := range t.Files() {
		name := plugin.Sanitize(filepath.Base(f.DisplayPath()))
		if name == "" {
			name = fmt.Sprintf("file%d", i)
		}
		link := magnetFor(&mi, info, i, peers)
		exp.Items = append(exp.Items, &plugin.Resolved{Source: link, URL: link, Name: name, Size: f.Length()})
	}
	if len(exp.Items) == 0 {
		return nil, errors.New("the torrent has no files")
	}
	return exp, nil
}

func (h *Hoster) hold(hash string) {
	h.mu.Lock()
	h.active[hash]++
	h.mu.Unlock()
}

func (h *Hoster) release(hash string) {
	h.mu.Lock()
	h.active[hash]--
	n := h.active[hash]
	cl := h.client
	h.mu.Unlock()
	if n > 0 || cl == nil {
		return
	}
	for _, t := range cl.Torrents() {
		if t.InfoHash().HexString() == hash {
			t.Drop()
		}
	}
}

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	m, err := metainfo.ParseMagnetUri(r.URL)
	if err != nil {
		return fmt.Errorf("bad magnet link: %w", err)
	}
	index := -1
	if u, err := url.Parse(r.URL); err == nil {
		if n, err := strconv.Atoi(u.Query().Get("so")); err == nil {
			index = n
		}
	}
	cl, err := h.getClient(ctx)
	if err != nil {
		return err
	}
	hash := m.InfoHash.HexString()
	var t *at.Torrent
	if f, err := os.Open(h.metaPath(hash)); err == nil {
		mi, lerr := metainfo.Load(f)
		f.Close()
		if lerr == nil {
			t, err = cl.AddTorrent(mi)
		}
	}
	if t == nil {
		if t, err = cl.AddMagnet(r.URL); err != nil {
			return err
		}
	}
	h.hold(hash)
	defer h.release(hash)
	select {
	case <-t.GotInfo():
	case <-time.After(metadataTimeout):
		return errors.New("no peer delivered the torrent description in time")
	case <-ctx.Done():
		return ctx.Err()
	}
	files := t.Files()
	if index < 0 && len(files) == 1 {
		index = 0
	}
	if index < 0 || index >= len(files) {
		return errors.New("this link does not name a file of the torrent")
	}
	target := files[index]
	for i, f := range files {
		if i != index {
			f.SetPriority(0)
		}
	}
	target.Download()
	total := target.Length()
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for target.BytesCompleted() < total {
		select {
		case <-ctx.Done():
			target.SetPriority(0)
			return ctx.Err()
		case <-tick.C:
			progress(target.BytesCompleted(), total)
		}
	}
	progress(total, total)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	part := transfer.PartPath(dest)
	out, err := os.Create(part)
	if err != nil {
		return err
	}
	rd := target.NewReader()
	_, err = io.Copy(out, rd)
	rd.Close()
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(part, dest)
}
