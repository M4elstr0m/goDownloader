package plugin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
)

const (
	KindMuxed    = "muxed"
	KindVideo    = "video"
	KindAudio    = "audio"
	KindImage    = "image"
	KindSubtitle = "subtitle"
)

type Stream struct {
	ID        string
	Kind      string
	Container string
	Width     int
	Height    int
	Bitrate   int64
	Size      int64
	URL       string
	Header    http.Header
	Lang      string
	Codec     string
}

type optionKey struct{ name string }

func WithOption(ctx context.Context, name, value string) context.Context {
	return context.WithValue(ctx, optionKey{name}, value)
}

func Option(ctx context.Context, name string) string {
	v, _ := ctx.Value(optionKey{name}).(string)
	return v
}

func WantsAllStreams(ctx context.Context) bool { return Option(ctx, "media") == "all" }

func (s Stream) Label() string {
	switch s.Kind {
	case KindImage:
		if s.Width > 0 {
			return fmt.Sprintf("thumbnail %dx%d", s.Width, s.Height)
		}
		return "thumbnail"
	case KindSubtitle:
		return "subtitles " + s.Lang
	case KindAudio:
		label := "audio"
		if s.Bitrate > 0 {
			label = fmt.Sprintf("audio %dk", s.Bitrate/1000)
		}
		if s.Codec != "" {
			label += " " + s.Codec
		}
		return label
	}
	label := ""
	if s.Height > 0 {
		label = fmt.Sprintf("%dp", s.Height)
	} else {
		label = "video"
	}
	if s.Kind == KindVideo {
		label += " video only"
	}
	if s.Codec != "" {
		label += " " + s.Codec
	}
	return label
}

func (s Stream) ext() string {
	if c := strings.TrimPrefix(strings.ToLower(s.Container), "."); c != "" {
		return c
	}
	if u, err := url.Parse(s.URL); err == nil {
		if e := strings.TrimPrefix(path.Ext(u.Path), "."); e != "" && len(e) <= 5 {
			return strings.ToLower(e)
		}
	}
	switch s.Kind {
	case KindAudio:
		return "m4a"
	case KindImage:
		return "jpg"
	case KindSubtitle:
		return "vtt"
	}
	return "mp4"
}

func quality(s Stream) int64 {
	return int64(s.Height)*1_000_000 + s.Bitrate/1000
}

// BuildExpansion turns the streams of one media page into links. By default only the best files are on:
// the best file with sound and picture, or else the best video together with the best audio.
// Thumbnails, subtitles and the other qualities are added switched off, the user turns on what they want.
func BuildExpansion(title string, streams []Stream) *Expansion {
	title = Sanitize(title)
	if title == "" {
		title = "media"
	}
	best := map[string]int{}
	for i, s := range streams {
		if s.Kind != KindMuxed && s.Kind != KindVideo && s.Kind != KindAudio {
			continue
		}
		if j, ok := best[s.Kind]; !ok || quality(s) > quality(streams[j]) {
			best[s.Kind] = i
		}
	}
	mi, hasMuxed := best[KindMuxed]
	if vi, ok := best[KindVideo]; hasMuxed && ok && streams[vi].Height > streams[mi].Height {
		hasMuxed = false
	}
	on := map[int]bool{}
	if hasMuxed {
		on[best[KindMuxed]] = true
	} else {
		if i, ok := best[KindVideo]; ok {
			on[i] = true
		}
		if i, ok := best[KindAudio]; ok {
			on[i] = true
		}
	}
	order := make([]int, len(streams))
	for i := range order {
		order[i] = i
	}
	rank := map[string]int{KindMuxed: 0, KindVideo: 1, KindAudio: 2, KindImage: 3, KindSubtitle: 4}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := streams[order[a]], streams[order[b]]
		if rank[x.Kind] != rank[y.Kind] {
			return rank[x.Kind] < rank[y.Kind]
		}
		return quality(x) > quality(y)
	})
	exp := &Expansion{Package: title}
	used := map[string]bool{}
	for _, i := range order {
		s := streams[i]
		if s.URL == "" {
			continue
		}
		name := fmt.Sprintf("%s [%s].%s", title, s.Label(), s.ext())
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s [%s %d].%s", title, s.Label(), n, s.ext())
		}
		used[name] = true
		exp.Items = append(exp.Items, &Resolved{Source: s.URL, Name: Sanitize(name), Size: s.Size, URL: s.URL, Header: s.Header, Kind: s.Kind, Height: s.Height, Disabled: !on[i]})
	}
	return exp
}
