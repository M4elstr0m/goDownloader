package pixeldrain

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"godownloader/plugin"
)

var (
	filePattern = regexp.MustCompile(`^/(?:u|api/file)/([A-Za-z0-9]{2,})/?$`)
	listPattern = regexp.MustCompile(`^/l/([A-Za-z0-9]+)/?$`)
	itemPattern = regexp.MustCompile(`item=(\d+)`)
)

type Hoster struct {
	Hosts   []string
	APIBase string
	Site    string
}

func New() *Hoster {
	var hosts []string
	for _, d := range []string{"pixeldrain.com", "pixeldrain.net", "pixeldra.in", "pixeldrain.nl", "pixeldrain.biz", "pixeldrain.tech", "pixeldrain.dev"} {
		hosts = append(hosts, d, "www."+d)
	}
	return &Hoster{Hosts: hosts}
}

func (h *Hoster) Name() string { return "pixeldrain" }

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	ok := false
	for _, host := range h.Hosts {
		if u.Hostname() == host {
			ok = true
		}
	}
	return ok && (filePattern.MatchString(u.Path) || listPattern.MatchString(u.Path))
}

type fileInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (h *Hoster) getJSON(ctx context.Context, c *http.Client, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("404 file or list not found")
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (h *Hoster) bases(u *url.URL) (api, site string) {
	if h.APIBase != "" {
		return h.APIBase, h.Site
	}
	host := strings.TrimPrefix(u.Host, "www.")
	return "https://" + host + "/api", "https://" + host
}

func (h *Hoster) resolved(u *url.URL, f fileInfo) *plugin.Resolved {
	api, site := h.bases(u)
	return &plugin.Resolved{
		Source: site + "/u/" + f.ID,
		Name:   f.Name,
		Size:   f.Size,
		URL:    api + "/file/" + f.ID + "?download",
	}
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	m := filePattern.FindStringSubmatch(u.Path)
	if m == nil {
		return nil, fmt.Errorf("not a pixeldrain file link")
	}
	var f fileInfo
	api, _ := h.bases(u)
	if err := h.getJSON(ctx, c, api+"/file/"+m[1]+"/info", &f); err != nil {
		return nil, err
	}
	f.ID = m[1]
	return h.resolved(u, f), nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	m := listPattern.FindStringSubmatch(u.Path)
	if m == nil {
		return nil, nil
	}
	var list struct {
		Title string     `json:"title"`
		Files []fileInfo `json:"files"`
	}
	api, _ := h.bases(u)
	if err := h.getJSON(ctx, c, api+"/list/"+m[1], &list); err != nil {
		return nil, err
	}
	if len(list.Files) == 0 {
		return nil, fmt.Errorf("this list exists but is empty")
	}
	files := list.Files
	if im := itemPattern.FindStringSubmatch(u.Fragment); im != nil {
		if idx, _ := strconv.Atoi(im[1]); idx >= 0 && idx < len(files) {
			files = files[idx : idx+1]
		}
	}
	exp := &plugin.Expansion{Package: list.Title}
	if exp.Package == "" {
		exp.Package = m[1]
	}
	for _, f := range files {
		exp.Items = append(exp.Items, h.resolved(u, f))
	}
	return exp, nil
}
