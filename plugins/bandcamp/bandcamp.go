package bandcamp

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

	"godownloader/browser"
	"godownloader/plugin"
)

var (
	pathPattern = regexp.MustCompile(`^/(?:track|album)/[^/]+/?$`)
	tralbum     = regexp.MustCompile(`data-tralbum="([^"]+)"`)
)

type Hoster struct{}

func (Hoster) Name() string { return "bandcamp" }

func (Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && strings.HasSuffix(u.Hostname(), ".bandcamp.com") && pathPattern.MatchString(u.Path)
}

func (Hoster) Resolve(context.Context, *http.Client, *url.URL) (*plugin.Resolved, error) {
	return nil, errors.New("bandcamp pages are expanded, not resolved")
}

type track struct {
	Title    string            `json:"title"`
	Artist   string            `json:"artist"`
	TrackNum int               `json:"track_num"`
	File     map[string]string `json:"file"`
	Duration float64           `json:"duration"`
}

type album struct {
	Artist  string `json:"artist"`
	Current struct {
		Title string `json:"title"`
	} `json:"current"`
	TrackInfo []track `json:"trackinfo"`
}

func (Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	for k, vs := range browser.NavigationHeaders() {
		req.Header[k] = vs
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	m := tralbum.FindStringSubmatch(string(body))
	if m == nil {
		return nil, errors.New("no track data on this page")
	}
	var a album
	if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &a); err != nil {
		return nil, fmt.Errorf("unreadable track data: %w", err)
	}
	exp := &plugin.Expansion{Package: plugin.Sanitize(strings.TrimSpace(a.Artist + " - " + a.Current.Title))}
	for _, t := range a.TrackInfo {
		src := t.File["mp3-128"]
		if src == "" {
			continue
		}
		if strings.HasPrefix(src, "//") {
			src = "https:" + src
		}
		artist := t.Artist
		if artist == "" {
			artist = a.Artist
		}
		name := fmt.Sprintf("%02d. %s - %s.mp3", t.TrackNum, artist, t.Title)
		if t.TrackNum == 0 {
			name = fmt.Sprintf("%s - %s.mp3", artist, t.Title)
		}
		exp.Items = append(exp.Items, &plugin.Resolved{Source: u.String() + "#track=" + fmt.Sprint(t.TrackNum), Name: name, Size: -1, URL: src})
	}
	if len(exp.Items) == 0 {
		return nil, errors.New("no streamable tracks (the release may be download-only or private)")
	}
	return exp, nil
}
