package ard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"godownloader/plugin"
)

var videoPath = regexp.MustCompile(`^/(?:ard/)?(?:video|player)/(?:[^/]+/)*([A-Za-z0-9_\-=%]{8,})/?$`)

type Hoster struct {
	API string
}

func New() *Hoster { return &Hoster{API: "https://api.ardmediathek.de"} }

func (*Hoster) Name() string { return "ardmediathek" }

func (*Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host != "ardmediathek.de" && host != "www.ardmediathek.de" {
		return false
	}
	return videoPath.MatchString(u.Path)
}

func (*Hoster) Resolve(context.Context, *http.Client, *url.URL) (*plugin.Resolved, error) {
	return nil, errors.New("ARD Mediathek links are expanded, not resolved")
}

type media struct {
	URL      string `json:"url"`
	MimeType string `json:"mimeType"`
	Height   int    `json:"maxHResolutionPx"`
}

type item struct {
	Title   string `json:"title"`
	Widgets []struct {
		Title           string `json:"title"`
		MediaCollection struct {
			Embedded struct {
				GeoBlocked bool `json:"isGeoBlocked"`
				Streams    []struct {
					Media []media `json:"media"`
				} `json:"streams"`
			} `json:"embedded"`
		} `json:"mediaCollection"`
		Publication struct {
			Name string `json:"name"`
		} `json:"publicationService"`
	} `json:"widgets"`
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	m := videoPath.FindStringSubmatch(u.Path)
	if m == nil {
		return nil, nil
	}
	id, _ := url.PathUnescape(m[1])
	target := fmt.Sprintf("%s/page-gateway/pages/ard/item/%s?devicetype=pc&embedded=true", h.API, url.PathEscape(id))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0")
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 || resp.StatusCode == 400 {
		return nil, errors.New("ARD Mediathek: video not found")
	}
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("%w: http %d", plugin.ErrTemporary, resp.StatusCode)
	}
	var it item
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&it); err != nil || len(it.Widgets) == 0 {
		return nil, errors.New("ARD Mediathek: unexpected answer")
	}
	w := it.Widgets[0]
	if w.MediaCollection.Embedded.GeoBlocked {
		return nil, errors.New("ARD Mediathek: this video is geo-blocked in your country")
	}
	title := it.Title
	if title == "" {
		title = w.Title
	}
	var best *media
	var hls string
	for _, s := range w.MediaCollection.Embedded.Streams {
		for i := range s.Media {
			md := &s.Media[i]
			switch {
			case strings.HasPrefix(md.MimeType, "video/mp4") || strings.HasPrefix(md.MimeType, "audio/mpeg") || strings.HasPrefix(md.MimeType, "audio/mp4"):
				if best == nil || md.Height > best.Height {
					best = md
				}
			case strings.Contains(md.MimeType, "mpegurl"):
				if hls == "" {
					hls = md.URL
				}
			}
		}
	}
	exp := &plugin.Expansion{Package: plugin.Sanitize(title)}
	switch {
	case best != nil:
		ext := ".mp4"
		if strings.HasPrefix(best.MimeType, "audio/") {
			ext = ".mp3"
		}
		abs := best.URL
		if strings.HasPrefix(abs, "//") {
			abs = "https:" + abs
		}
		name := plugin.Sanitize(title)
		if name == "" {
			name = id
		}
		exp.Items = []*plugin.Resolved{{Source: u.String(), Name: name + ext, URL: abs, Header: http.Header{"Referer": {"https://www.ardmediathek.de/"}}}}
	case hls != "":
		exp.Links = []string{hls}
	default:
		return nil, errors.New("ARD Mediathek: no playable stream found")
	}
	return exp, nil
}
