package soundcloud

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
	"sync"
	"time"

	"godownloader/browser"
	"godownloader/plugin"
)

var (
	scriptSrc = regexp.MustCompile(`<script[^>]+src="(https?://[^"]+\.js)"`)
	clientID  = regexp.MustCompile(`client_id\s*[:=]\s*"([A-Za-z0-9]{32})"`)
	reserved  = map[string]bool{"discover": true, "stream": true, "you": true, "upload": true, "search": true, "charts": true, "pages": true, "terms-of-use": true, "popular": true, "feed": true, "settings": true, "notifications": true, "messages": true, "jobs": true, "legal": true}
)

type Hoster struct {
	Site string
	API  string

	mu      sync.Mutex
	id      string
	fetched time.Time
}

func New() *Hoster {
	return &Hoster{Site: "https://soundcloud.com", API: "https://api-v2.soundcloud.com"}
}

func (*Hoster) Name() string { return "soundcloud" }

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	if host != "soundcloud.com" && host != "m.soundcloud.com" && host != h.siteHost() {
		return false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || reserved[parts[0]] || parts[1] == "" {
		return false
	}
	return true
}

func (h *Hoster) siteHost() string {
	if u, err := url.Parse(h.Site); err == nil && !strings.HasSuffix(u.Hostname(), "soundcloud.com") {
		return u.Hostname()
	}
	return "soundcloud.com"
}

func (h *Hoster) get(ctx context.Context, c *http.Client, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", browser.ChromeUA)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errors.New("not found")
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errClient
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	if s, ok := out.(*string); ok {
		b, err := io.ReadAll(io.LimitReader(resp.Body, 6<<20))
		*s = string(b)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

var errClient = errors.New("the public client id was refused")

func (h *Hoster) clientID(ctx context.Context, c *http.Client, force bool) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !force && h.id != "" && time.Since(h.fetched) < 6*time.Hour {
		return h.id, nil
	}
	var page string
	if err := h.get(ctx, c, h.Site+"/", &page); err != nil {
		return "", err
	}
	scripts := scriptSrc.FindAllStringSubmatch(page, -1)
	for i := len(scripts) - 1; i >= 0; i-- {
		var js string
		if err := h.get(ctx, c, scripts[i][1], &js); err != nil {
			continue
		}
		if m := clientID.FindStringSubmatch(js); m != nil {
			h.id, h.fetched = m[1], time.Now()
			return h.id, nil
		}
	}
	return "", errors.New("could not find the public client id on soundcloud.com")
}

type transcoding struct {
	URL    string `json:"url"`
	Format struct {
		Protocol string `json:"protocol"`
		Mime     string `json:"mime_type"`
	} `json:"format"`
}

type track struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Permalink  string `json:"permalink_url"`
	Streamable bool   `json:"streamable"`
	TrackAuth  string `json:"track_authorization"`
	User       struct {
		Username string `json:"username"`
	} `json:"user"`
	Media struct {
		Transcodings []transcoding `json:"transcodings"`
	} `json:"media"`
	Tracks []track `json:"tracks"`
}

func (h *Hoster) resolveURL(ctx context.Context, c *http.Client, raw string) (*track, error) {
	for attempt := 0; attempt < 2; attempt++ {
		id, err := h.clientID(ctx, c, attempt > 0)
		if err != nil {
			return nil, err
		}
		var t track
		err = h.get(ctx, c, h.API+"/resolve?"+url.Values{"url": {raw}, "client_id": {id}}.Encode(), &t)
		if err == errClient && attempt == 0 {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &t, nil
	}
	return nil, errClient
}

func pick(tr []transcoding) (transcoding, bool) {
	for _, t := range tr {
		if t.Format.Protocol == "progressive" && strings.HasPrefix(t.Format.Mime, "audio/mpeg") {
			return t, true
		}
	}
	for _, t := range tr {
		if t.Format.Protocol == "progressive" {
			return t, true
		}
	}
	return transcoding{}, false
}

func (h *Hoster) item(t track, source string) (*plugin.Resolved, error) {
	if !t.Streamable {
		return nil, errors.New("this track is not streamable (private, region locked or removed)")
	}
	tc, ok := pick(t.Media.Transcodings)
	if !ok {
		return nil, errors.New("no downloadable audio stream (only encrypted or streaming-only formats)")
	}
	name := plugin.Sanitize(strings.TrimSpace(t.User.Username+" - "+t.Title)) + ".mp3"
	q := url.Values{}
	if t.TrackAuth != "" {
		q.Set("track_authorization", t.TrackAuth)
	}
	src := t.Permalink
	if src == "" {
		src = source
	}
	return &plugin.Resolved{Source: src, Name: name, Size: -1, URL: tc.URL + "?" + q.Encode()}, nil
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	t, err := h.resolveURL(ctx, c, u.String())
	if err != nil {
		return nil, err
	}
	if t.Kind != "track" {
		return nil, errors.New("this is not a single track")
	}
	return h.item(*t, u.String())
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	if !strings.Contains(u.Path, "/sets/") {
		return nil, nil
	}
	t, err := h.resolveURL(ctx, c, u.String())
	if err != nil {
		return nil, err
	}
	if t.Kind != "playlist" {
		return nil, nil
	}
	var stubs []string
	full := make([]track, 0, len(t.Tracks))
	for _, tr := range t.Tracks {
		if tr.Title == "" {
			stubs = append(stubs, strconv.FormatInt(tr.ID, 10))
		}
	}
	fetched := map[int64]track{}
	if len(stubs) > 0 {
		id, err := h.clientID(ctx, c, false)
		if err != nil {
			return nil, err
		}
		for i := 0; i < len(stubs); i += 30 {
			end := min(i+30, len(stubs))
			var list []track
			if err := h.get(ctx, c, h.API+"/tracks?"+url.Values{"ids": {strings.Join(stubs[i:end], ",")}, "client_id": {id}}.Encode(), &list); err != nil {
				return nil, err
			}
			for _, tr := range list {
				fetched[tr.ID] = tr
			}
		}
	}
	for _, tr := range t.Tracks {
		if tr.Title == "" {
			tr = fetched[tr.ID]
		}
		full = append(full, tr)
	}
	exp := &plugin.Expansion{Package: plugin.Sanitize(t.Title)}
	for _, tr := range full {
		if r, err := h.item(tr, u.String()); err == nil {
			exp.Items = append(exp.Items, r)
		}
	}
	if len(exp.Items) == 0 {
		return nil, errors.New("no downloadable tracks in this playlist")
	}
	return exp, nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	var out struct {
		URL string `json:"url"`
	}
	for attempt := 0; attempt < 2; attempt++ {
		id, err := h.clientID(ctx, c, attempt > 0)
		if err != nil {
			return nil, err
		}
		sep := "&"
		if !strings.Contains(r.URL, "?") {
			sep = "?"
		}
		err = h.get(ctx, c, r.URL+sep+"client_id="+id, &out)
		if err == errClient && attempt == 0 {
			continue
		}
		if err != nil {
			return nil, err
		}
		break
	}
	if out.URL == "" {
		return nil, errors.New("no stream URL returned")
	}
	res := *r
	res.URL = out.URL
	return &res, nil
}
