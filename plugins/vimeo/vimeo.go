package vimeo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"godownloader/plugin"
	"godownloader/plugins/hls"
	"godownloader/transfer"
)

var (
	playerPath = regexp.MustCompile(`^/video/(\d+)`)
	sitePath   = regexp.MustCompile(`^/(?:(?:channels|groups)/[^/]+/(?:videos/)?|album/\d+/video/|showcase/\d+/video/)?(\d{5,})(?:/([0-9a-f]{8,}))?/?$`)
)

type Hoster struct {
	ConfigBase string
	Stream     hls.Hoster
}

func New() *Hoster { return &Hoster{ConfigBase: "https://player.vimeo.com/video"} }

func (*Hoster) Name() string { return "vimeo" }

func parse(u *url.URL) (id, hash string) {
	switch strings.TrimPrefix(u.Hostname(), "www.") {
	case "player.vimeo.com":
		if m := playerPath.FindStringSubmatch(u.Path); m != nil {
			return m[1], u.Query().Get("h")
		}
	case "vimeo.com":
		if m := sitePath.FindStringSubmatch(u.Path); m != nil {
			h := m[2]
			if h == "" {
				h = u.Query().Get("h")
			}
			return m[1], h
		}
	}
	return "", ""
}

func (*Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	id, _ := parse(u)
	return id != ""
}

type config struct {
	Video struct {
		Title string `json:"title"`
	} `json:"video"`
	Request struct {
		Files struct {
			Progressive []struct {
				URL    string `json:"url"`
				Width  int    `json:"width"`
				Height int    `json:"height"`
			} `json:"progressive"`
			HLS struct {
				Default string `json:"default_cdn"`
				CDNs    map[string]struct {
					URL string `json:"url"`
				} `json:"cdns"`
			} `json:"hls"`
		} `json:"files"`
	} `json:"request"`
}

func (h *Hoster) fetch(ctx context.Context, c *http.Client, u *url.URL) (*config, string, error) {
	id, hash := parse(u)
	endpoint := h.ConfigBase + "/" + id + "/config"
	if hash != "" {
		endpoint += "?h=" + url.QueryEscape(hash)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Referer", "https://vimeo.com/")
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, "", errors.New("video not found")
	case http.StatusForbidden, http.StatusUnauthorized:
		return nil, "", errors.New("this video is private or restricted to a domain, a login is required")
	}
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	var cfg config
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
		return nil, "", fmt.Errorf("unexpected answer: %w", err)
	}
	return &cfg, id, nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	if !plugin.WantsAllStreams(ctx) {
		return nil, nil
	}
	cfg, id, err := h.fetch(ctx, c, u)
	if err != nil {
		return nil, err
	}
	title := cfg.Video.Title
	if title == "" {
		title = id
	}
	var streams []plugin.Stream
	for i, p := range cfg.Request.Files.Progressive {
		streams = append(streams, plugin.Stream{ID: fmt.Sprintf("p%d", i), Kind: plugin.KindMuxed, Container: "mp4", Width: p.Width, Height: p.Height, URL: p.URL})
	}
	hl := cfg.Request.Files.HLS
	if cdn, ok := hl.CDNs[hl.Default]; ok && cdn.URL != "" && len(streams) == 0 {
		streams = append(streams, plugin.Stream{ID: "hls", Kind: plugin.KindMuxed, Container: "ts", URL: cdn.URL})
	}
	if len(streams) == 0 {
		return nil, errors.New("no downloadable stream (the video may be restricted)")
	}
	return plugin.BuildExpansion(title, streams), nil
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	cfg, id, err := h.fetch(ctx, c, u)
	if err != nil {
		return nil, err
	}
	title := plugin.Sanitize(cfg.Video.Title)
	if title == "" {
		title = id
	}
	prog := cfg.Request.Files.Progressive
	if len(prog) > 0 {
		sort.Slice(prog, func(i, j int) bool { return prog[i].Width*prog[i].Height > prog[j].Width*prog[j].Height })
		return &plugin.Resolved{Name: title + ".mp4", Size: -1, URL: prog[0].URL}, nil
	}
	hl := cfg.Request.Files.HLS
	if cdn, ok := hl.CDNs[hl.Default]; ok && cdn.URL != "" {
		return &plugin.Resolved{Name: title + ".ts", Size: -1, URL: cdn.URL}, nil
	}
	for _, cdn := range hl.CDNs {
		if cdn.URL != "" {
			return &plugin.Resolved{Name: title + ".ts", Size: -1, URL: cdn.URL}, nil
		}
	}
	return nil, errors.New("no downloadable stream (the video may be restricted)")
}

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	if strings.HasSuffix(r.Name, ".ts") {
		return h.Stream.Download(ctx, c, r, dest, limiter, progress)
	}
	return transfer.Download(ctx, c, transfer.Request{URL: r.URL, Header: r.Header, Dest: dest, Chunks: 4, Limiter: limiter, OnProgress: progress})
}
