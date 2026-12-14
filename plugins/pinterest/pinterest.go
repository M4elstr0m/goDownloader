package pinterest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"godownloader/plugin"
	"godownloader/plugins/hls"
	"godownloader/transfer"
)

var (
	pinPath   = regexp.MustCompile(`^/(?:[a-z]{2}/)?pin/([A-Za-z0-9_-]+)`)
	shortPath = regexp.MustCompile(`^/[A-Za-z0-9]{4,20}/?$`)
	scriptTag = `<script id="__PWS_INITIAL_PROPS__" type="application/json">`
)

type Hoster struct{}

func New() *Hoster { return &Hoster{} }

func (*Hoster) Name() string { return "pinterest" }

var pinterestHost = regexp.MustCompile(`^(?:[a-z0-9-]+\.)*pinterest\.(?:com|[a-z]{2}|co\.[a-z]{2}|com\.[a-z]{2})$`)

func isPinterestHost(h string) bool {
	h = strings.ToLower(h)
	return h == "pin.it" || pinterestHost.MatchString(h)
}

func (*Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" || !isPinterestHost(u.Hostname()) {
		return false
	}
	if strings.EqualFold(u.Hostname(), "pin.it") {
		return shortPath.MatchString(u.Path)
	}
	return pinPath.MatchString(u.Path)
}

type pin struct {
	ID          string
	Title       string
	Description string
	Link        string
	Created     string
	Author      map[string]any
	Credit      map[string]any
	Board       map[string]any
	Raw         map[string]any
	Media       string
	MediaKind   string
	Width       int
	Height      int
}

func str(m map[string]any, keys ...string) string {
	var cur any = m
	for _, k := range keys {
		mm, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = mm[k]
	}
	switch v := cur.(type) {
	case string:
		return v
	case float64:
		return fmt.Sprint(int64(v))
	}
	return ""
}

func dict(m map[string]any, key string) map[string]any {
	d, _ := m[key].(map[string]any)
	return d
}

func intOf(v any) int {
	f, _ := v.(float64)
	return int(f)
}

var allowLoopbackHTTP bool

func okURL(s string) bool {
	return strings.HasPrefix(s, "https://") || allowLoopbackHTTP && strings.HasPrefix(s, "http://127.0.0.1")
}

func (h *Hoster) fetch(ctx context.Context, c *http.Client, u *url.URL) (*pin, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return nil, errors.New("this pin does not exist (any more)")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Pinterest answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil {
		return nil, err
	}
	m := pinPath.FindStringSubmatch(resp.Request.URL.Path)
	if m == nil {
		return nil, errors.New("this address is not a pin")
	}
	id := m[1]
	page := string(body)
	start := strings.Index(page, scriptTag)
	if start < 0 {
		return nil, errors.New("the page holds no pin data (the site may have changed)")
	}
	start += len(scriptTag)
	end := strings.Index(page[start:], "</script>")
	if end < 0 {
		return nil, errors.New("the pin data is cut off")
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(page[start:start+end]), &root); err != nil {
		return nil, fmt.Errorf("unreadable pin data: %w", err)
	}
	pins := dict(dict(root, "initialReduxState"), "pins")
	raw := dict(pins, id)
	if raw == nil || (raw["images"] == nil && raw["videos"] == nil) {
		return nil, errors.New("Pinterest does not put this pin's data in the page (idea pins and some new pins need the site's private API, which goDownloader does not use)")
	}
	p := &pin{ID: id, Raw: raw, Author: dict(raw, "pinner"), Credit: dict(raw, "closeup_attribution"), Board: dict(raw, "board")}
	p.Title = str(raw, "title")
	if p.Title == "" {
		p.Title = str(raw, "grid_title")
	}
	p.Description = str(raw, "description")
	p.Link = str(raw, "link")
	p.Created = str(raw, "created_at")
	p.pickMedia()
	if p.Media == "" {
		return nil, errors.New("the pin has no image or video file")
	}
	return p, nil
}

func (p *pin) pickMedia() {
	if videos := dict(p.Raw, "videos"); videos != nil {
		list := dict(videos, "video_list")
		type cand struct {
			url  string
			w, h int
		}
		var mp4, hlsC []cand
		for _, v := range list {
			e, _ := v.(map[string]any)
			link := str(e, "url")
			if !okURL(link) {
				continue
			}
			c := cand{link, intOf(e["width"]), intOf(e["height"])}
			if strings.HasSuffix(strings.SplitN(link, "?", 2)[0], ".mp4") {
				mp4 = append(mp4, c)
			} else if strings.Contains(link, ".m3u8") {
				hlsC = append(hlsC, c)
			}
		}
		sort.Slice(mp4, func(i, j int) bool { return mp4[i].h > mp4[j].h })
		sort.Slice(hlsC, func(i, j int) bool { return hlsC[i].h > hlsC[j].h })
		if len(mp4) > 0 {
			p.Media, p.MediaKind, p.Width, p.Height = mp4[0].url, plugin.KindVideo, mp4[0].w, mp4[0].h
			return
		}
		if len(hlsC) > 0 {
			p.Media, p.MediaKind, p.Width, p.Height = hlsC[0].url, plugin.KindVideo, hlsC[0].w, hlsC[0].h
			return
		}
	}
	images := dict(p.Raw, "images")
	best := ""
	bestArea := -1
	for label, v := range images {
		e, _ := v.(map[string]any)
		link := str(e, "url")
		if !okURL(link) {
			continue
		}
		area := intOf(e["width"]) * intOf(e["height"])
		if label == "orig" {
			area = 1 << 40
		}
		if area > bestArea {
			best, bestArea = link, area
			p.Width, p.Height = intOf(e["width"]), intOf(e["height"])
		}
	}
	if best != "" {
		p.Media, p.MediaKind = best, plugin.KindImage
	}
}

func (p *pin) author() string {
	if n := str(p.Author, "username"); n != "" {
		return n
	}
	return "pinterest"
}

func (p *pin) metadata(source string) string {
	var b strings.Builder
	line := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			fmt.Fprintf(&b, "%s: %s\n", k, strings.TrimSpace(v))
		}
	}
	line("Pin", "https://www.pinterest.com/pin/"+p.ID+"/")
	line("Source address", source)
	line("Type", map[string]string{plugin.KindVideo: "video", plugin.KindImage: "image"}[p.MediaKind])
	line("Title", p.Title)
	line("Description", p.Description)
	line("Created", p.Created)
	b.WriteString("\n")
	line("Author", str(p.Author, "full_name"))
	line("Author username", str(p.Author, "username"))
	line("Author profile", str(p.Author, "profile_url"))
	line("Author followers", str(p.Author, "follower_count"))
	line("Author about", str(p.Author, "about"))
	if cu := str(p.Credit, "username"); cu != "" && cu != str(p.Author, "username") {
		line("Original poster", str(p.Credit, "full_name"))
		line("Original poster username", cu)
	}
	b.WriteString("\n")
	line("Board", str(p.Board, "name"))
	if bu := str(p.Board, "url"); bu != "" {
		line("Board address", "https://www.pinterest.com"+bu)
	}
	line("Link on the pin", p.Link)
	if rm := dict(p.Raw, "rich_metadata"); rm != nil {
		line("Linked page title", str(rm, "title"))
		line("Linked page site", str(rm, "site_name"))
	}
	b.WriteString("\n")
	line("Saves", str(dict(dict(p.Raw, "aggregated_pin_data"), "aggregated_stats"), "saves"))
	line("Repins", str(p.Raw, "repin_count"))
	line("Comments", str(p.Raw, "comment_count"))
	if rc := dict(p.Raw, "reaction_counts"); len(rc) > 0 {
		keys := make([]string, 0, len(rc))
		for k := range rc {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%v", k, rc[k]))
		}
		line("Reactions", strings.Join(parts, ", "))
	}
	if n := str(p.Raw, "comment_count"); n != "" && n != "0" {
		b.WriteString("\nThe text of the comments is not downloaded: Pinterest only serves it through its private web API.\n")
	}
	if p.Width > 0 {
		line("Media size", fmt.Sprintf("%dx%d", p.Width, p.Height))
	}
	line("Media file", p.Media)
	return b.String()
}

func ext(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	e := strings.ToLower(path.Ext(u.Path))
	if strings.Contains(u.Path, ".m3u8") {
		return ".ts"
	}
	if e == "" {
		return ".jpg"
	}
	return e
}

func (p *pin) items(source string) []*plugin.Resolved {
	base := plugin.Sanitize(strings.TrimSpace(p.Title))
	if base == "" {
		base = "pin"
	}
	if len([]rune(base)) > 80 {
		base = string([]rune(base)[:80])
	}
	base = fmt.Sprintf("%s [%s]", base, p.ID)
	media := &plugin.Resolved{Source: source, Name: plugin.Sanitize(base + ext(p.Media)), URL: p.Media, Kind: p.MediaKind}
	meta := p.metadata(source)
	txt := &plugin.Resolved{Source: source + "#metadata", Name: plugin.Sanitize(base + ".txt"), Size: int64(len(meta)), URL: "data:text/plain;charset=utf-8;base64," + base64.StdEncoding.EncodeToString([]byte(meta)), Kind: "text"}
	return []*plugin.Resolved{media, txt}
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	p, err := h.fetch(ctx, c, u)
	if err != nil {
		return nil, err
	}
	return p.items(u.String())[0], nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	p, err := h.fetch(ctx, c, u)
	if err != nil {
		return nil, err
	}
	return &plugin.Expansion{Package: plugin.Sanitize("Pinterest " + p.author()), Items: p.items(u.String())}, nil
}

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	if rest, ok := strings.CutPrefix(r.URL, "data:text/plain;charset=utf-8;base64,"); ok {
		data, err := base64.StdEncoding.DecodeString(rest)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		part := transfer.PartPath(dest)
		if err := os.WriteFile(part, data, 0o644); err != nil {
			return err
		}
		progress(int64(len(data)), int64(len(data)))
		return os.Rename(part, dest)
	}
	if strings.HasSuffix(strings.ToLower(r.Name), ".ts") {
		return hls.Hoster{}.Download(ctx, c, r, dest, limiter, progress)
	}
	return transfer.Download(ctx, c, transfer.Request{URL: r.URL, Header: r.Header, Dest: dest, Chunks: 4, Limiter: limiter, OnProgress: progress})
}
