package youtube

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"godownloader/plugin"
)

const maxPlaylistVideos = 100

var (
	listIDRe     = regexp.MustCompile(`^[\w-]{10,64}$`)
	initialDataR = regexp.MustCompile(`ytInitialData\s*=\s*\{`)
)

func playlistID(u *url.URL) string {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if host != "youtube.com" && host != "m.youtube.com" && host != "music.youtube.com" {
		return ""
	}
	if u.Path != "/playlist" {
		return ""
	}
	if id := u.Query().Get("list"); listIDRe.MatchString(id) {
		return id
	}
	return ""
}

type listEntry struct{ ID, Title string }

func walk(v any, visit func(map[string]any)) {
	switch x := v.(type) {
	case map[string]any:
		visit(x)
		for _, c := range x {
			walk(c, visit)
		}
	case []any:
		for _, c := range x {
			walk(c, visit)
		}
	}
}

func runsText(v any) string {
	m, _ := v.(map[string]any)
	if s, ok := m["simpleText"].(string); ok {
		return s
	}
	var b strings.Builder
	runs, _ := m["runs"].([]any)
	for _, r := range runs {
		rm, _ := r.(map[string]any)
		s, _ := rm["text"].(string)
		b.WriteString(s)
	}
	return b.String()
}

func parsePlaylist(page string) (string, []listEntry) {
	data := embeddedJSON(page, initialDataR)
	if data == nil {
		return "", nil
	}
	title := response(data).str("metadata", "playlistMetadataRenderer", "title")
	var out []listEntry
	seen := map[string]bool{}
	walk(data, func(m map[string]any) {
		r, ok := m["playlistVideoRenderer"].(map[string]any)
		if !ok {
			return
		}
		id, _ := r["videoId"].(string)
		if !idRe.MatchString(id) || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, listEntry{ID: id, Title: runsText(r["title"])})
	})
	return title, out
}

func (h *Hoster) expandPlaylist(ctx context.Context, c *http.Client, id string) (*plugin.Expansion, error) {
	raw, err := get(ctx, c, h.Base+"/playlist?list="+url.QueryEscape(id)+"&hl=en", 16<<20)
	if err != nil {
		return nil, err
	}
	title, entries := parsePlaylist(string(raw))
	if len(entries) == 0 {
		return nil, errors.New("the playlist is empty, private or not readable")
	}
	if len(entries) > maxPlaylistVideos {
		entries = entries[:maxPlaylistVideos]
	}
	parts := make([]*plugin.Expansion, len(entries))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)
	for i, e := range entries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			name := e.Title
			t, streams, err := h.streams(ctx, c, e.ID)
			if err != nil {
				return
			}
			if name == "" {
				name = t
			}
			exp := plugin.BuildExpansion(fmt.Sprintf("%0*d %s", len(fmt.Sprint(len(entries))), i+1, name), streams)
			for _, it := range exp.Items {
				it.Group = e.ID
			}
			parts[i] = exp
		}()
	}
	wg.Wait()
	exp := &plugin.Expansion{Package: plugin.Sanitize(title)}
	if exp.Package == "" {
		exp.Package = "YouTube playlist"
	}
	for _, p := range parts {
		if p != nil {
			exp.Items = append(exp.Items, p.Items...)
		}
	}
	if len(exp.Items) == 0 {
		return nil, errors.New("none of the videos in the playlist could be read")
	}
	return exp, nil
}
