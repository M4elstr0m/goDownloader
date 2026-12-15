package web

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
	"time"

	"godownloader/browser"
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
	if exp != nil {
		return exp, nil
	}
	// A bot-block from directhttp.Expand (which uses a bare UA) is not a real error;
	// proceed to fetchPage which sends Chrome headers and falls back to chromedp.
	if err != nil && !isBlockedResponse(err) {
		return nil, err
	}
	// When directhttp.Expand was not blocked, probe to tell a direct file from a web page.
	// A blocked Probe (or ErrNotAFile) falls through to fetchPage. Any other error means
	// the URL is a direct file or unreachable; leave it to Resolve.
	if err == nil {
		_, perr := directhttp.Probe(ctx, c, u, nil)
		if perr == nil {
			return nil, nil // direct downloadable file; Resolve handles it
		}
		if perr != directhttp.ErrNotAFile && !isBlockedResponse(perr) {
			return nil, nil // non-block error; Resolve will surface it
		}
	}
	pageURL, pageBody, ferr := fetchPage(ctx, c, u)
	if ferr != nil {
		return nil, ferr
	}
	title, links := Extract(pageURL, pageBody)
	embeds := Embeds(pageURL, pageBody)
	hosted := Anchors(pageURL, pageBody)
	if len(links) == 0 && len(embeds) == 0 && len(hosted) == 0 {
		return nil, fmt.Errorf("%w: no media found on this page", directhttp.ErrNotAFile)
	}
	return &plugin.Expansion{Package: plugin.Sanitize(title), Links: links, Optional: embeds, Hosted: hosted}, nil
}

// fetchPage fetches a web page, sending Chrome navigation headers.
// If the standard fetch is blocked (403, Cf-Mitigated, or ErrBrowserCheck),
// it retries with a headless Chromium via the browser package. Returns
// (resolved URL, body, error).
func fetchPage(ctx context.Context, c *http.Client, u *url.URL) (*url.URL, string, error) {
	body, finalURL, err := fetchPageHTTP(ctx, c, u)
	if err == nil {
		return finalURL, body, nil
	}
	// If Chrome is not installed or the error is not a bot-block, give up.
	if errors.Is(err, browser.ErrNoBrowser) {
		return nil, "", err
	}
	needsRender := isBlockedResponse(err)
	if !needsRender {
		return nil, "", err
	}
	// Fall back to headless Chromium.
	res, rerr := browser.RenderPage(ctx, u.String(), 20*time.Second)
	if rerr != nil {
		return nil, "", err // return original error; ErrNoBrowser was already excluded
	}
	fu, _ := url.Parse(res.FinalURL)
	if fu == nil {
		fu = u
	}
	return fu, res.HTML, nil
}

func fetchPageHTTP(ctx context.Context, c *http.Client, u *url.URL) (string, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", nil, err
	}
	for k, vs := range browser.NavigationHeaders() {
		for _, v := range vs {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable {
		resp.Body.Close()
		return "", nil, fmt.Errorf("server returned %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return "", nil, err
	}
	return string(raw), resp.Request.URL, nil
}

func isBlockedResponse(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "403") ||
		strings.Contains(msg, "503") ||
		strings.Contains(msg, "browser check") ||
		strings.Contains(msg, "Cf-Mitigated")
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
