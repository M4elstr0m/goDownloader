package web

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

const (
	maxPageBytes = 3 << 20
	maxLinks     = 100
	mediaExt     = `mp4|m4v|webm|mov|mkv|avi|mp3|m4a|aac|ogg|oga|ogv|opus|wav|flac|m3u8`
)

var (
	metaTag     = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	attrPattern = regexp.MustCompile(`(?is)([a-zA-Z:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	srcTag      = regexp.MustCompile(`(?is)<(?:video|audio|source)\b[^>]*>`)
	jsonLD      = regexp.MustCompile(`(?is)<script[^>]+type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script>`)
	titleTag    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	bareMedia   = regexp.MustCompile(`(?i)https?:\\?/\\?/[^\s"'<>]+?\.(?:` + mediaExt + `)(?:\?[^\s"'<>\\]*)?`)
	mediaMetas  = map[string]bool{"og:video": true, "og:video:url": true, "og:video:secure_url": true, "og:audio": true, "og:audio:url": true, "og:audio:secure_url": true, "twitter:player:stream": true}
)

type Hoster struct {
	Direct directhttp.Hoster
}

func (Hoster) Name() string { return "directhttp" }

func (h Hoster) Matches(u *url.URL) bool { return h.Direct.Matches(u) }

func (h Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return h.Direct.Resolve(ctx, c, u)
}

func (h Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	exp, err := h.Direct.Expand(ctx, c, u)
	if exp != nil || err != nil {
		return exp, err
	}
	if _, perr := directhttp.Probe(ctx, c, u, nil); perr != directhttp.ErrNotAFile {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return nil, err
	}
	title, links := Extract(resp.Request.URL, string(body))
	embeds := Embeds(resp.Request.URL, string(body))
	hosted := Anchors(resp.Request.URL, string(body))
	if len(links) == 0 && len(embeds) == 0 && len(hosted) == 0 {
		return nil, fmt.Errorf("%w: no media found on this page", directhttp.ErrNotAFile)
	}
	return &plugin.Expansion{Package: plugin.Sanitize(title), Links: links, Optional: embeds, Hosted: hosted}, nil
}

var anchorTag = regexp.MustCompile(`(?is)<a\b[^>]*>`)

func Anchors(base *url.URL, page string) []string {
	var out []string
	seen := map[string]bool{}
	for _, tag := range anchorTag.FindAllString(page, -1) {
		href := attrs(tag)["href"]
		ref, err := base.Parse(strings.TrimSpace(href))
		if err != nil || (ref.Scheme != "http" && ref.Scheme != "https") || ref.Hostname() == "" || ref.Host == base.Host {
			continue
		}
		ref.Fragment = ""
		if s := ref.String(); !seen[s] && len(out) < 300 {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, l := range pageTextLinks(page) {
		if !seen[l] && len(out) < 300 {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

var textLink = regexp.MustCompile(`(?i)\b(?:https?|ftp)://[^\s<>"'\\]+`)

func pageTextLinks(page string) []string {
	var out []string
	for _, m := range textLink.FindAllString(page, -1) {
		out = append(out, strings.TrimRight(m, ".,;:!?)]}"))
	}
	return out
}

var iframeTag = regexp.MustCompile(`(?is)<iframe\b[^>]*>`)

func Embeds(base *url.URL, page string) []string {
	var out []string
	seen := map[string]bool{}
	for _, tag := range iframeTag.FindAllString(page, -1) {
		a := attrs(tag)
		src := a["src"]
		if src == "" {
			src = a["data-src"]
		}
		ref, err := base.Parse(strings.TrimSpace(src))
		if err != nil || (ref.Scheme != "http" && ref.Scheme != "https") || ref.Hostname() == "" || ref.Host == base.Host {
			continue
		}
		if s := ref.String(); !seen[s] && len(out) < 20 {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func attrs(tag string) map[string]string {
	out := map[string]string{}
	for _, m := range attrPattern.FindAllStringSubmatch(tag, -1) {
		v := m[2]
		if v == "" {
			v = m[3]
		}
		out[strings.ToLower(m[1])] = html.UnescapeString(v)
	}
	return out
}

func Extract(base *url.URL, page string) (string, []string) {
	var found []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(strings.ReplaceAll(raw, `\/`, "/"))
		if raw == "" || strings.HasPrefix(raw, "data:") || strings.HasPrefix(raw, "blob:") || len(found) >= maxLinks {
			return
		}
		ref, err := base.Parse(raw)
		if err != nil || (ref.Scheme != "http" && ref.Scheme != "https") || ref.Hostname() == "" {
			return
		}
		ref.Fragment = ""
		if s := ref.String(); !seen[s] && s != base.String() {
			seen[s] = true
			found = append(found, s)
		}
	}
	var title string
	for _, tag := range metaTag.FindAllString(page, -1) {
		a := attrs(tag)
		key := strings.ToLower(a["property"] + a["name"])
		if key == "og:title" && title == "" {
			title = a["content"]
		}
		if mediaMetas[key] {
			add(a["content"])
		}
	}
	if title == "" {
		if m := titleTag.FindStringSubmatch(page); m != nil {
			title = strings.TrimSpace(html.UnescapeString(m[1]))
		}
	}
	for _, m := range jsonLD.FindAllStringSubmatch(page, -1) {
		var v any
		if json.Unmarshal([]byte(strings.TrimSpace(m[1])), &v) == nil {
			walkLD(v, add)
		}
	}
	for _, tag := range srcTag.FindAllString(page, -1) {
		a := attrs(tag)
		add(a["src"])
	}
	for _, m := range bareMedia.FindAllString(page, -1) {
		add(m)
	}
	return title, found
}

func walkLD(v any, add func(string)) {
	switch t := v.(type) {
	case map[string]any:
		if s, ok := t["contentUrl"].(string); ok {
			add(s)
		}
		for _, child := range t {
			walkLD(child, add)
		}
	case []any:
		for _, child := range t {
			walkLD(child, add)
		}
	}
}
