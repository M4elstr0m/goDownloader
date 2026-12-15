package posts

import (
	"context"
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

const maxPage = 4 << 20

var (
	slugPath  = regexp.MustCompile(`^/[a-z0-9][a-z0-9-]*/?$`)
	anchorRe  = regexp.MustCompile(`(?is)<a\s[^>]*?href\s*=\s*["']([^"']+)["']`)
	titleRe   = regexp.MustCompile(`(?is)<h1[^>]*class="[^"]*entry-title[^"]*"[^>]*>(.*?)</h1>`)
	ogTitleRe = regexp.MustCompile(`(?is)<meta[^>]+property="og:title"[^>]+content="([^"]*)"`)
	tagRe     = regexp.MustCompile(`<[^>]+>`)
	startRe   = regexp.MustCompile(`class="[^"]*\bentry-content\b`)
	endRe     = regexp.MustCompile(`(?i)id="comments"|class="[^"]*\bcomments-area|</article>|class="[^"]*\bpost-navigation`)
	skipPaths = map[string]bool{"about": true, "contact": true, "faq": true, "search": true, "feed": true, "login": true, "register": true, "dmca": true, "privacy-policy": true}
	skipHosts = []string{"twitter.com", "x.com", "facebook.com", "t.me", "telegram.org", "discord.gg", "discord.com", "gmpg.org", "wp.com", "wordpress.org", "gravatar.com", "feedburner.com", "google.com", "youtube.com", "youtu.be", "gog.com", "steampowered.com", "store.steampowered.com", "internetdownloadmanager.com", "github.com", "imageban.ru", "riotpixels.com", "riotpixels.net", "1337x.to", "rutor.info", "tapochek.net", "torrent-stats.info", "retracker.local"}
)

type Hoster struct {
	Hosts []string
}

func New() *Hoster {
	return &Hoster{Hosts: []string{"fitgirl-repacks.site", "www.skidrowreloaded.com", "skidrowreloaded.com"}}
}

func (*Hoster) Name() string { return "posts" }

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	ok := false
	for _, host := range h.Hosts {
		if strings.EqualFold(u.Hostname(), host) {
			ok = true
		}
	}
	return ok && slugPath.MatchString(u.Path) && !skipPaths[strings.Trim(u.Path, "/")] && !strings.HasPrefix(strings.Trim(u.Path, "/"), "all-")
}

func (h *Hoster) Resolve(context.Context, *http.Client, *url.URL) (*plugin.Resolved, error) {
	return nil, errors.New("this is a release page, its download links are added as a list")
}

func skipped(host string) bool {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	for _, s := range skipHosts {
		if host == s || strings.HasSuffix(host, "."+s) {
			return true
		}
	}
	return false
}

func region(page string) string {
	loc := startRe.FindStringIndex(page)
	if loc == nil {
		return page
	}
	rest := page[loc[0]:]
	if end := endRe.FindStringIndex(rest); end != nil {
		return rest[:end[0]]
	}
	return rest
}

func extractLinks(page string, base *url.URL) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range anchorRe.FindAllStringSubmatch(region(page), -1) {
		raw := strings.TrimSpace(html.UnescapeString(m[1]))
		switch {
		case strings.HasPrefix(raw, "magnet:?"):
		case strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://"):
			u, err := url.Parse(raw)
			if err != nil || strings.EqualFold(strings.TrimPrefix(u.Hostname(), "www."), strings.TrimPrefix(base.Hostname(), "www.")) || skipped(u.Hostname()) {
				continue
			}
		default:
			continue
		}
		if !seen[raw] {
			seen[raw] = true
			out = append(out, raw)
		}
	}
	return out
}

func title(page string) string {
	if m := titleRe.FindStringSubmatch(page); m != nil {
		return strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(m[1], "")))
	}
	if m := ogTitleRe.FindStringSubmatch(page); m != nil {
		return strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return ""
}

// Every link a post offers goes to the Links tab; the engine keeps those that a plugin of its own handles.
func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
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
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", u.Host, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	if err != nil {
		return nil, err
	}
	page := string(b)
	links := extractLinks(page, u)
	if len(links) == 0 {
		return nil, errors.New("no download links found on this page")
	}
	name := plugin.Sanitize(title(page))
	if name == "" {
		name = plugin.Sanitize(strings.Trim(u.Path, "/"))
	}
	return &plugin.Expansion{Package: name, Hosted: links}, nil
}
