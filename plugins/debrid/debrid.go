package debrid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"godownloader/plugin"
)

type provider struct {
	name    string
	account string
	api     string
	hosts   func(ctx context.Context, c *http.Client, api string) ([]string, error)
	unlock  func(ctx context.Context, c *http.Client, api, token, link string) (*plugin.Resolved, error)
}

type Hoster struct {
	Has       func(accountHost string) bool
	Providers []provider
	TTL       time.Duration

	mu     sync.Mutex
	cache  map[string]cached
	Client *http.Client
}

type cached struct {
	at    time.Time
	hosts []string
}

func New(has func(string) bool) *Hoster {
	return &Hoster{Has: has, Providers: []provider{realDebrid, allDebrid, premiumize}, TTL: time.Hour, cache: map[string]cached{}, Client: &http.Client{Timeout: 10 * time.Second}}
}

func (h *Hoster) Name() string { return "debrid" }

func (h *Hoster) WithAPI(name, api string) {
	for i := range h.Providers {
		if h.Providers[i].name == name {
			h.Providers[i].api = api
		}
	}
}

func (h *Hoster) supported(p provider, host string) bool {
	h.mu.Lock()
	c, ok := h.cache[p.name]
	h.mu.Unlock()
	if !ok || time.Since(c.at) > h.TTL {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := p.hosts(ctx, h.Client, p.api)
		if err != nil {
			if !ok {
				return false
			}
			list = c.hosts
		}
		c = cached{at: time.Now(), hosts: list}
		h.mu.Lock()
		h.cache[p.name] = c
		h.mu.Unlock()
	}
	host = strings.ToLower(host)
	for _, d := range c.hosts {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func (h *Hoster) pick(u *url.URL) *provider {
	if (u.Scheme != "http" && u.Scheme != "https") || h.Has == nil {
		return nil
	}
	for i := range h.Providers {
		p := h.Providers[i]
		if h.Has(p.account) && h.supported(p, u.Hostname()) {
			return &h.Providers[i]
		}
	}
	return nil
}

func (h *Hoster) Matches(u *url.URL) bool { return h.pick(u) != nil }

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	p := h.pick(u)
	if p == nil {
		return nil, errors.New("no debrid account for this host")
	}
	_, token, ok := plugin.CredentialsFor(ctx, p.account)
	if !ok || token == "" {
		return nil, fmt.Errorf("add your %s API token in the Account Manager (host %s, put the token in the password field)", p.name, p.account)
	}
	r, err := p.unlock(ctx, c, p.api, token, u.String())
	if err != nil {
		return nil, err
	}
	r.Source = u.String()
	return r, nil
}

func getJSON(ctx context.Context, c *http.Client, method, target string, header map[string]string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "goDownloader")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return fmt.Errorf("%w: http %d", plugin.ErrTemporary, resp.StatusCode)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("http %d: not json", resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("http %d: %s", resp.StatusCode, firstLine(string(data)))
	}
	return nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

var realDebrid = provider{
	name: "Real-Debrid", account: "real-debrid.com", api: "https://api.real-debrid.com/rest/1.0",
	hosts: func(ctx context.Context, c *http.Client, api string) ([]string, error) {
		var list []string
		if err := getJSON(ctx, c, "GET", api+"/hosts/domains", nil, nil, &list); err != nil {
			return nil, err
		}
		return lower(list), nil
	},
	unlock: func(ctx context.Context, c *http.Client, api, token, link string) (*plugin.Resolved, error) {
		var out struct {
			Download string `json:"download"`
			Filename string `json:"filename"`
			Filesize int64  `json:"filesize"`
			Error    string `json:"error"`
			Code     int    `json:"error_code"`
		}
		err := getJSON(ctx, c, "POST", api+"/unrestrict/link", map[string]string{"Authorization": "Bearer " + token}, url.Values{"link": {link}}, &out)
		if out.Error != "" {
			if out.Code == 34 || out.Code == 36 {
				return nil, fmt.Errorf("%w: %s", plugin.ErrTemporary, out.Error)
			}
			return nil, fmt.Errorf("Real-Debrid: %s", out.Error)
		}
		if err != nil {
			return nil, err
		}
		if out.Download == "" {
			return nil, errors.New("Real-Debrid returned no download link")
		}
		return &plugin.Resolved{URL: out.Download, Name: plugin.Sanitize(out.Filename), Size: out.Filesize}, nil
	},
}

var allDebrid = provider{
	name: "AllDebrid", account: "alldebrid.com", api: "https://api.alldebrid.com/v4",
	hosts: func(ctx context.Context, c *http.Client, api string) ([]string, error) {
		var out struct {
			Data struct {
				Hosts map[string]struct {
					Domain  string   `json:"domain"`
					Domains []string `json:"domains"`
				} `json:"hosts"`
			} `json:"data"`
		}
		if err := getJSON(ctx, c, "GET", api+"/hosts/domains?agent=goDownloader", nil, nil, &out); err != nil {
			return nil, err
		}
		var list []string
		for _, h := range out.Data.Hosts {
			list = append(list, h.Domain)
			list = append(list, h.Domains...)
		}
		return lower(list), nil
	},
	unlock: func(ctx context.Context, c *http.Client, api, token, link string) (*plugin.Resolved, error) {
		var out struct {
			Status string `json:"status"`
			Data   struct {
				Link     string `json:"link"`
				Filename string `json:"filename"`
				Filesize int64  `json:"filesize"`
			} `json:"data"`
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		q := url.Values{"agent": {"goDownloader"}, "link": {link}}
		if err := getJSON(ctx, c, "GET", api+"/link/unlock?"+q.Encode(), map[string]string{"Authorization": "Bearer " + token}, nil, &out); err != nil {
			return nil, err
		}
		if out.Status != "success" {
			if strings.Contains(out.Error.Code, "LIMIT") || strings.Contains(out.Error.Code, "QUOTA") {
				return nil, fmt.Errorf("%w: %s", plugin.ErrTemporary, out.Error.Message)
			}
			return nil, fmt.Errorf("AllDebrid: %s", out.Error.Message)
		}
		return &plugin.Resolved{URL: out.Data.Link, Name: plugin.Sanitize(out.Data.Filename), Size: out.Data.Filesize}, nil
	},
}

var premiumize = provider{
	name: "Premiumize", account: "premiumize.me", api: "https://www.premiumize.me/api",
	hosts: func(ctx context.Context, c *http.Client, api string) ([]string, error) {
		var out struct {
			DirectDL []string `json:"directdl"`
		}
		if err := getJSON(ctx, c, "GET", api+"/services/list", nil, nil, &out); err != nil {
			return nil, err
		}
		return lower(out.DirectDL), nil
	},
	unlock: func(ctx context.Context, c *http.Client, api, token, link string) (*plugin.Resolved, error) {
		var out struct {
			Status   string `json:"status"`
			Message  string `json:"message"`
			Location string `json:"location"`
			Filename string `json:"filename"`
			Filesize any    `json:"filesize"`
		}
		if err := getJSON(ctx, c, "POST", api+"/transfer/directdl", map[string]string{"Authorization": "Bearer " + token}, url.Values{"src": {link}}, &out); err != nil {
			return nil, err
		}
		if out.Status != "success" {
			return nil, fmt.Errorf("Premiumize: %s", out.Message)
		}
		var size int64
		switch v := out.Filesize.(type) {
		case float64:
			size = int64(v)
		case string:
			size, _ = strconv.ParseInt(v, 10, 64)
		}
		return &plugin.Resolved{URL: out.Location, Name: plugin.Sanitize(out.Filename), Size: size}, nil
	},
}

func lower(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			out = append(out, strings.TrimPrefix(s, "www."))
		}
	}
	return out
}
