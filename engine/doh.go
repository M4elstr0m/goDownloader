package engine

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

type dohClient struct {
	url    string
	client *http.Client
	mu     sync.Mutex
	cache  map[string]dohEntry
}

type dohEntry struct {
	ips     []net.IP
	expires time.Time
}

func (e *Engine) doh(s Settings) *dohClient {
	e.dohMu.Lock()
	defer e.dohMu.Unlock()
	if e.dohc != nil && e.dohc.url == s.DohURL && e.dohc.bind == s.BindInterface {
		return e.dohc.dohClient
	}
	client := e.cfg.DoHClient
	if client == nil {
		tr := &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				d, err := e.dialer(s)
				if err != nil {
					return nil, err
				}
				return d.DialContext(ctx, network, addr)
			},
			TLSHandshakeTimeout: 10 * time.Second,
		}
		client = &http.Client{Transport: tr, Timeout: 10 * time.Second}
	}
	e.dohc = &dohHolder{dohClient: &dohClient{url: s.DohURL, client: client, cache: map[string]dohEntry{}}, bind: s.BindInterface}
	return e.dohc.dohClient
}

type dohHolder struct {
	*dohClient
	bind string
}

func (c *dohClient) query(ctx context.Context, host string, typ dnsmessage.Type) ([]net.IP, uint32, error) {
	name, err := dnsmessage.NewName(host + ".")
	if err != nil {
		return nil, 0, err
	}
	msg := dnsmessage.Message{
		Header:    dnsmessage.Header{RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: name, Type: typ, Class: dnsmessage.ClassINET}},
	}
	wire, err := msg.Pack()
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(wire))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, errors.New(resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, 0, err
	}
	var out dnsmessage.Message
	if err := out.Unpack(body); err != nil {
		return nil, 0, err
	}
	var ips []net.IP
	ttl := uint32(300)
	for _, a := range out.Answers {
		switch r := a.Body.(type) {
		case *dnsmessage.AResource:
			ips = append(ips, net.IP(r.A[:]))
		case *dnsmessage.AAAAResource:
			ips = append(ips, net.IP(r.AAAA[:]))
		default:
			continue
		}
		ttl = min(ttl, a.Header.TTL)
	}
	return ips, ttl, nil
}

func (c *dohClient) lookup(ctx context.Context, host string) ([]net.IP, error) {
	c.mu.Lock()
	if e, ok := c.cache[host]; ok && time.Now().Before(e.expires) {
		c.mu.Unlock()
		return e.ips, nil
	}
	c.mu.Unlock()
	var wg sync.WaitGroup
	var v4, v6 []net.IP
	var ttl4, ttl6 uint32
	var err4, err6 error
	wg.Add(2)
	go func() { defer wg.Done(); v4, ttl4, err4 = c.query(ctx, host, dnsmessage.TypeA) }()
	go func() { defer wg.Done(); v6, ttl6, err6 = c.query(ctx, host, dnsmessage.TypeAAAA) }()
	wg.Wait()
	ips := append(v4, v6...)
	if len(ips) == 0 {
		if err := errors.Join(err4, err6); err != nil {
			return nil, err
		}
		return nil, errors.New("no address found")
	}
	ttl := max(min(ttl4, ttl6), 30)
	if len(v4) == 0 {
		ttl = ttl6
	} else if len(v6) == 0 {
		ttl = ttl4
	}
	c.mu.Lock()
	c.cache[host] = dohEntry{ips: ips, expires: time.Now().Add(time.Duration(min(ttl, 300)) * time.Second)}
	c.mu.Unlock()
	return ips, nil
}
