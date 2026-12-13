package imgur

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"godownloader/plugin"
)

var (
	postPath  = regexp.MustCompile(`^/(?:gallery/|r/[^/]+/)?([A-Za-z0-9]{5,8})$`)
	albumPath = regexp.MustCompile(`^/(?:a/|gallery/(?:[A-Za-z0-9-]+-)?)([A-Za-z0-9]{5,8})$`)
	metaTag   = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	attrs     = regexp.MustCompile(`(?is)([a-z:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

type Hoster struct {
	Base string
}

func (*Hoster) Name() string { return "imgur" }

func (*Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	if host != "imgur.com" && host != "m.imgur.com" {
		return false
	}
	if m := albumPath.FindStringSubmatch(u.Path); m != nil {
		return !reservedID(m[1])
	}
	m := postPath.FindStringSubmatch(u.Path)
	return m != nil && !reservedID(m[1])
}

func reservedID(id string) bool {
	switch strings.ToLower(id) {
	case "about", "apps", "blog", "login", "terms", "rules", "upload", "tos", "jobs", "press", "user", "emerald", "search":
		return true
	}
	return false
}

func (*Hoster) Resolve(context.Context, *http.Client, *url.URL) (*plugin.Resolved, error) {
	return nil, errors.New("imgur pages are expanded, not resolved")
}

func (h *Hoster) base(u *url.URL) string {
	if h.Base != "" {
		return h.Base
	}
	return "https://imgur.com"
}

type albumImages struct {
	Success bool `json:"success"`
	Data    struct {
		Images []struct {
			Hash  string `json:"hash"`
			Ext   string `json:"ext"`
			Title string `json:"title"`
		} `json:"images"`
	} `json:"data"`
}

func (h *Hoster) album(ctx context.Context, c *http.Client, u *url.URL, id string) (*plugin.Expansion, error) {
	var found *albumImages
	for _, p := range []string{"/gallery/" + id + "/album_images/hit.json?all=true", "/ajaxalbums/getimages/" + id + "/hit.json?all=true"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.base(u)+p, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "godownloader/0.1")
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		var a albumImages
		err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&a)
		resp.Body.Close()
		if err == nil && a.Success && len(a.Data.Images) > 0 {
			found = &a
			break
		}
	}
	if found == nil {
		return nil, nil
	}
	exp := &plugin.Expansion{Package: id}
	for _, img := range found.Data.Images {
		if img.Hash == "" {
			continue
		}
		ext := img.Ext
		if ext == "" {
			ext = ".jpg"
		}
		if ext == ".gifv" {
			ext = ".mp4"
		}
		exp.Links = append(exp.Links, "https://i.imgur.com/"+img.Hash+ext)
	}
	return exp, nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	if m := albumPath.FindStringSubmatch(u.Path); m != nil {
		if exp, err := h.album(ctx, c, u, m[1]); err != nil || exp != nil {
			return exp, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || strings.Contains(resp.Request.URL.Path, "/removed") {
		return nil, errors.New("the post was removed")
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
	if err != nil {
		return nil, err
	}
	var video, image, title string
	for _, tag := range metaTag.FindAllString(string(body), -1) {
		a := map[string]string{}
		for _, m := range attrs.FindAllStringSubmatch(tag, -1) {
			v := m[2]
			if v == "" {
				v = m[3]
			}
			a[strings.ToLower(m[1])] = html.UnescapeString(v)
		}
		switch a["property"] + a["name"] {
		case "og:video:secure_url", "og:video":
			if video == "" {
				video = a["content"]
			}
		case "og:image":
			if image == "" {
				image = a["content"]
			}
		case "og:title":
			title = a["content"]
		}
	}
	pick := video
	if pick == "" {
		pick = image
	}
	if pick == "" {
		return nil, errors.New("no image, video or album images found on this page")
	}
	if i := strings.Index(pick, "?"); i >= 0 {
		pick = pick[:i]
	}
	if strings.HasSuffix(pick, ".gifv") {
		pick = strings.TrimSuffix(pick, ".gifv") + ".mp4"
	}
	return &plugin.Expansion{Package: plugin.Sanitize(title), Links: []string{pick}}, nil
}
