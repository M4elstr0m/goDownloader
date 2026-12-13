package archiveorg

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

var detailsPattern = regexp.MustCompile(`^/details/([^/]+)/?$`)

var skipSuffixes = []string{"_meta.xml", "_files.xml", "_meta.sqlite", "_reviews.xml", "__ia_thumb.jpg"}

type Hoster struct {
	Hosts []string
	Base  string
}

func New() *Hoster {
	return &Hoster{Hosts: []string{"archive.org", "www.archive.org"}, Base: "https://archive.org"}
}

func (h *Hoster) Name() string { return "archive.org" }

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	for _, host := range h.Hosts {
		if u.Hostname() == host {
			return detailsPattern.MatchString(u.Path)
		}
	}
	return false
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return nil, fmt.Errorf("archive.org item pages are expanded, not resolved")
}

type metadata struct {
	Files []struct {
		Name   string `json:"name"`
		Source string `json:"source"`
		Size   string `json:"size"`
	} `json:"files"`
	Metadata struct {
		Title any `json:"title"`
	} `json:"metadata"`
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	m := detailsPattern.FindStringSubmatch(u.Path)
	if m == nil {
		return nil, nil
	}
	id := m[1]
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.Base+"/metadata/"+id, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	var md metadata
	if err := json.NewDecoder(resp.Body).Decode(&md); err != nil {
		return nil, err
	}
	exp := &plugin.Expansion{Package: id}
	if t, ok := md.Metadata.Title.(string); ok && t != "" {
		exp.Package = t
	}
	for _, f := range md.Files {
		if f.Source != "original" || skipped(f.Name) {
			continue
		}
		size, err := strconv.ParseInt(f.Size, 10, 64)
		if err != nil {
			size = -1
		}
		segs := strings.Split(f.Name, "/")
		for i := range segs {
			segs[i] = url.PathEscape(segs[i])
		}
		exp.Items = append(exp.Items, &plugin.Resolved{
			Source: h.Base + "/download/" + id + "/" + strings.Join(segs, "/"),
			Name:   segs2name(f.Name),
			Size:   size,
			URL:    h.Base + "/download/" + id + "/" + strings.Join(segs, "/"),
		})
	}
	if len(exp.Items) == 0 {
		return nil, fmt.Errorf("item not found or has no original files")
	}
	return exp, nil
}

func segs2name(n string) string {
	if i := strings.LastIndex(n, "/"); i >= 0 {
		return n[i+1:]
	}
	return n
}

func skipped(name string) bool {
	for _, s := range skipSuffixes {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return false
}
