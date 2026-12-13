package dailymotion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"godownloader/plugin"
	"godownloader/plugins/hls"
	"godownloader/transfer"
)

var (
	videoPath = regexp.MustCompile(`^/(?:video|embed/video)/([A-Za-z0-9]+)`)
	shortPath = regexp.MustCompile(`^/([A-Za-z0-9]+)$`)
)

type Hoster struct {
	MetadataBase string
	Stream       hls.Hoster
}

func New() *Hoster { return &Hoster{MetadataBase: "https://www.dailymotion.com/player/metadata/video"} }

func (*Hoster) Name() string { return "dailymotion" }

func videoID(u *url.URL) string {
	host := strings.TrimPrefix(u.Hostname(), "www.")
	switch host {
	case "dailymotion.com", "geo.dailymotion.com":
		if m := videoPath.FindStringSubmatch(u.Path); m != nil {
			return m[1]
		}
	case "dai.ly":
		if m := shortPath.FindStringSubmatch(u.Path); m != nil {
			return m[1]
		}
	}
	return ""
}

func (*Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && videoID(u) != ""
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	id := videoID(u)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.MetadataBase+"/"+id, nil)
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
		return nil, errors.New("video not found")
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	var meta struct {
		Title string `json:"title"`
		Error *struct {
			Title   string `json:"title"`
			Message string `json:"message"`
		} `json:"error"`
		Qualities map[string][]struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"qualities"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, fmt.Errorf("unexpected answer: %w", err)
	}
	if meta.Error != nil {
		msg := meta.Error.Title
		if msg == "" {
			msg = meta.Error.Message
		}
		return nil, fmt.Errorf("video unavailable: %s", msg)
	}
	var stream, mp4 string
	for _, list := range meta.Qualities {
		for _, q := range list {
			switch q.Type {
			case "application/x-mpegURL":
				stream = q.URL
			case "video/mp4":
				if mp4 == "" {
					mp4 = q.URL
				}
			}
		}
	}
	title := plugin.Sanitize(meta.Title)
	if title == "" {
		title = id
	}
	switch {
	case stream != "":
		return &plugin.Resolved{Name: title + ".ts", Size: -1, URL: stream}, nil
	case mp4 != "":
		return &plugin.Resolved{Name: title + ".mp4", Size: -1, URL: mp4}, nil
	}
	return nil, errors.New("no playable stream found (private, geo-blocked or protected video)")
}

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	if strings.HasSuffix(r.Name, ".ts") {
		return h.Stream.Download(ctx, c, r, dest, limiter, progress)
	}
	return transfer.Download(ctx, c, transfer.Request{URL: r.URL, Header: r.Header, Dest: dest, Chunks: 4, Limiter: limiter, OnProgress: progress})
}
