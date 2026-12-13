package dropbox

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"

	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

var pathPattern = regexp.MustCompile(`^/(?:(?:s|sc|scl/fi)/[^/]+(?:/|$)|sh/[^/]+/[^/]+|scl/fo/[^/]+)`)

type Hoster struct {
	Hosts []string
}

func New() *Hoster {
	return &Hoster{Hosts: []string{"dropbox.com", "www.dropbox.com"}}
}

func (h *Hoster) Name() string { return "dropbox" }

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	for _, host := range h.Hosts {
		if u.Hostname() == host {
			return pathPattern.MatchString(u.Path)
		}
	}
	return false
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	direct := *u
	q := direct.Query()
	q.Del("dl")
	q.Set("dl", "1")
	direct.RawQuery = q.Encode()
	r, err := directhttp.Probe(ctx, c, &direct, nil)
	if err == directhttp.ErrNotAFile {
		return nil, fmt.Errorf("file not found or link is not a shared file")
	}
	if err != nil {
		return nil, err
	}
	r.Source = u.String()
	return r, nil
}
