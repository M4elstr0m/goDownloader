package googledrive

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

var (
	filePath    = regexp.MustCompile(`^/file/d/([A-Za-z0-9_-]{10,})`)
	idParam     = regexp.MustCompile(`^[A-Za-z0-9_-]{10,}$`)
	confirmURL  = regexp.MustCompile(`"([^"]*?/(?:uc|download)[^"]*export=download[^<>"]*?confirm=[^<>"]+)"`)
	quotaHint   = regexp.MustCompile(`(?i)too many users have viewed or downloaded this file recently|<title>Google Drive\s*[–-]\s*(Quota|Cuota|Kuota|La quota|Quote)`)
	virusHint   = regexp.MustCompile(`(?i)this file is infected with a virus`)
	usercontent = "drive.usercontent.google.com"
)

type Hoster struct {
	Hosts []string
	Base  string
}

func New() *Hoster {
	return &Hoster{Hosts: []string{"drive.google.com", "docs.google.com", usercontent}, Base: "https://drive.google.com"}
}

func (h *Hoster) Name() string { return "googledrive" }

func fileID(u *url.URL) string {
	if m := filePath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	switch u.Path {
	case "/open", "/uc", "/download":
		if id := u.Query().Get("id"); idParam.MatchString(id) {
			return id
		}
	}
	return ""
}

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	for _, host := range h.Hosts {
		if u.Hostname() == host {
			return fileID(u) != ""
		}
	}
	return false
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	id := fileID(u)
	if id == "" {
		return nil, fmt.Errorf("not a Google Drive file link")
	}
	q := url.Values{"id": {id}, "export": {"download"}}
	if rk := u.Query().Get("resourcekey"); rk != "" {
		q.Set("resourcekey", rk)
	}
	start, err := url.Parse(h.Base + "/uc?" + q.Encode())
	if err != nil {
		return nil, err
	}
	r, err := directhttp.Probe(ctx, c, start, nil)
	if err == nil {
		r.Source = u.String()
		return r, nil
	}
	if err != directhttp.ErrNotAFile {
		return nil, err
	}
	next, err := h.followWarningPage(ctx, c, start)
	if err != nil {
		return nil, err
	}
	r, err = directhttp.Probe(ctx, c, next, nil)
	if err == directhttp.ErrNotAFile {
		return nil, fmt.Errorf("download not possible: private file or quota reached")
	}
	if err != nil {
		return nil, err
	}
	r.Source = u.String()
	return r, nil
}

func (h *Hoster) followWarningPage(ctx context.Context, c *http.Client, start *url.URL) (*url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, start.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	req.Header.Set("Accept-Language", "en-gb, en;q=0.9")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	page := string(body)
	switch {
	case quotaHint.MatchString(page):
		return nil, fmt.Errorf("download quota reached, try again later")
	case virusHint.MatchString(page):
		return nil, fmt.Errorf("file is infected with a virus according to Google")
	}
	m := confirmURL.FindStringSubmatch(page)
	if m == nil {
		return nil, fmt.Errorf("file not found or not shared publicly")
	}
	return resp.Request.URL.Parse(html.UnescapeString(strings.TrimSpace(m[1])))
}
