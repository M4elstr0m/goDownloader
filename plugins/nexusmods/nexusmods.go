package nexusmods

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"godownloader/plugin"
)

var (
	modPath = regexp.MustCompile(`^/([a-z0-9]+)/mods/(\d+)/?$`)
	nxmPath = regexp.MustCompile(`^/mods/(\d+)/files/(\d+)$`)
)

type Hoster struct {
	API string
	Now func() time.Time
}

func New() *Hoster { return &Hoster{API: "https://api.nexusmods.com/v1", Now: time.Now} }

func (*Hoster) Name() string { return "nexusmods" }

type ref struct {
	game, mod, file string
	key, expires    string
}

func parse(u *url.URL) (ref, bool) {
	var r ref
	switch u.Scheme {
	case "nxm":
		m := nxmPath.FindStringSubmatch(u.Path)
		if m == nil {
			return r, false
		}
		q := u.Query()
		r.game, r.mod, r.file, r.key, r.expires = u.Host, m[1], m[2], q.Get("key"), q.Get("expires")
		return r, true
	case "http", "https":
		h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		if h != "nexusmods.com" {
			return r, false
		}
		m := modPath.FindStringSubmatch(u.Path)
		if m == nil {
			return r, false
		}
		r.game, r.mod = m[1], m[2]
		r.file = u.Query().Get("file_id")
		return r, true
	}
	return r, false
}

func (*Hoster) Matches(u *url.URL) bool { _, ok := parse(u); return ok }

func (h *Hoster) get(ctx context.Context, c *http.Client, path string, out any) error {
	_, key, ok := plugin.CredentialsFor(ctx, "nexusmods.com")
	if !ok || key == "" {
		return errors.New("add your Nexus Mods API key in the Account Manager (host nexusmods.com, key in the password field; create it at nexusmods.com/users/myaccount?tab=api)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.API+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("apikey", key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Application-Name", "goDownloader")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	switch {
	case resp.StatusCode == 401:
		return errors.New("Nexus Mods refused the API key")
	case resp.StatusCode == 403:
		return errors.New("Nexus Mods: downloads through the API need a premium membership, or an nxm:// link from the site's download button")
	case resp.StatusCode == 404:
		return errors.New("Nexus Mods: mod or file not found")
	case resp.StatusCode == 429:
		return fmt.Errorf("%w: Nexus Mods rate limit reached", plugin.ErrTemporary)
	case resp.StatusCode >= 500:
		return fmt.Errorf("%w: http %d", plugin.ErrTemporary, resp.StatusCode)
	case resp.StatusCode >= 400:
		return fmt.Errorf("Nexus Mods: http %d", resp.StatusCode)
	}
	return json.Unmarshal(body, out)
}

type fileInfo struct {
	FileID   int64   `json:"file_id"`
	Name     string  `json:"file_name"`
	SizeKB   float64 `json:"size_kb"`
	Category string  `json:"category_name"`
}

func sourceFor(game, mod string, file int64) string {
	return fmt.Sprintf("https://www.nexusmods.com/%s/mods/%s?tab=files&file_id=%d", game, mod, file)
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	r, _ := parse(u)
	if r.file == "" {
		return nil, errors.New("Nexus Mods mod pages are expanded, not resolved")
	}
	var fi fileInfo
	if err := h.get(ctx, c, fmt.Sprintf("/games/%s/mods/%s/files/%s.json", r.game, r.mod, r.file), &fi); err != nil {
		return nil, err
	}
	return &plugin.Resolved{Source: u.String(), Name: plugin.Sanitize(fi.Name), Size: int64(fi.SizeKB * 1024)}, nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	r, ok := parse(u)
	if !ok || r.file != "" || u.Scheme == "nxm" {
		return nil, nil
	}
	var mod struct {
		Name string `json:"name"`
	}
	h.get(ctx, c, fmt.Sprintf("/games/%s/mods/%s.json", r.game, r.mod), &mod)
	var list struct {
		Files []fileInfo `json:"files"`
	}
	if err := h.get(ctx, c, fmt.Sprintf("/games/%s/mods/%s/files.json", r.game, r.mod), &list); err != nil {
		return nil, err
	}
	exp := &plugin.Expansion{Package: plugin.Sanitize(mod.Name)}
	if exp.Package == "" {
		exp.Package = r.game + " mod " + r.mod
	}
	for _, f := range list.Files {
		if f.Category == "ARCHIVED" || f.Category == "REMOVED" {
			continue
		}
		exp.Items = append(exp.Items, &plugin.Resolved{Source: sourceFor(r.game, r.mod, f.FileID), Name: plugin.Sanitize(f.Name), Size: int64(f.SizeKB * 1024)})
	}
	if len(exp.Items) == 0 {
		return nil, errors.New("the mod has no downloadable files")
	}
	return exp, nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, res *plugin.Resolved) (*plugin.Resolved, error) {
	r, ok := parse(source)
	if !ok || r.file == "" {
		return nil, errors.New("not a Nexus Mods file link")
	}
	path := fmt.Sprintf("/games/%s/mods/%s/files/%s/download_link.json", r.game, r.mod, r.file)
	if r.key != "" {
		exp, _ := strconv.ParseInt(r.expires, 10, 64)
		if exp > 0 && exp < h.Now().Unix() {
			return nil, errors.New("this nxm:// link has expired, use the download button on the site again")
		}
		path += "?key=" + url.QueryEscape(r.key) + "&expires=" + url.QueryEscape(r.expires)
	}
	var mirrors []struct {
		Name string `json:"name"`
		URI  string `json:"URI"`
	}
	if err := h.get(ctx, c, path, &mirrors); err != nil {
		return nil, err
	}
	if len(mirrors) == 0 || mirrors[0].URI == "" {
		return nil, fmt.Errorf("%w: no mirror available", plugin.ErrTemporary)
	}
	out := *res
	out.URL = mirrors[0].URI
	return &out, nil
}
