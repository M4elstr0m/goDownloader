package paste

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"godownloader/engine"
	"godownloader/plugin"
)

type site struct {
	host string
	path *regexp.Regexp
	raw  string
}

var defaultSites = []site{
	{"pastebin.com", regexp.MustCompile(`^/(?:raw/)?([A-Za-z0-9]{8})$`), "/raw/%s"},
	{"rentry.co", regexp.MustCompile(`^/([A-Za-z0-9_-]{2,})$`), "/%s/raw"},
	{"rentry.org", regexp.MustCompile(`^/([A-Za-z0-9_-]{2,})$`), "/%s/raw"},
	{"paste.ee", regexp.MustCompile(`^/p/([A-Za-z0-9]+)$`), "/r/%s"},
	{"hastebin.com", regexp.MustCompile(`^/(?:share/|raw/)?([a-z]{8,12})(?:\.[a-z]+)?$`), "/raw/%s"},
	{"controlc.com", regexp.MustCompile(`^/([a-z0-9]{8})$`), "/%s"},
	{"justpaste.it", regexp.MustCompile(`^/([a-z0-9]{4,8})$`), "/%s"},
	{"pastes.io", regexp.MustCompile(`^/([A-Za-z0-9]{6,})$`), "/raw/%s"},
}

type Hoster struct {
	Sites []site
	Base  string
}

func New() *Hoster { return &Hoster{Sites: defaultSites} }

func (*Hoster) Name() string { return "paste" }

func (h *Hoster) find(u *url.URL) (site, string, bool) {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, s := range h.Sites {
		if s.host == host {
			if m := s.path.FindStringSubmatch(u.Path); m != nil {
				return s, m[1], true
			}
		}
	}
	return site{}, "", false
}

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	_, _, ok := h.find(u)
	return ok
}

func (h *Hoster) Resolve(context.Context, *http.Client, *url.URL) (*plugin.Resolved, error) {
	return nil, errors.New("paste pages are expanded, not resolved")
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	s, id, ok := h.find(u)
	if !ok {
		return nil, nil
	}
	target := fmt.Sprintf("%s://%s", u.Scheme, u.Host) + fmt.Sprintf(s.raw, id)
	if h.Base != "" {
		target = h.Base + fmt.Sprintf(s.raw, id)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("paste not found")
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var links []string
	for _, l := range engine.ExtractLinks(string(body)) {
		if lu, err := url.Parse(l); err == nil && lu.Host != u.Host {
			links = append(links, l)
		}
	}
	if len(links) == 0 {
		return nil, errors.New("no links found in this paste")
	}
	return &plugin.Expansion{Package: "paste " + id, Links: links}, nil
}
