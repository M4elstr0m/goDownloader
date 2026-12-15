package kvs

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"godownloader/browser"
	"godownloader/plugin"
	"godownloader/plugins/hls"
	"godownloader/transfer"
)

var (
	videoPaths = []*regexp.Regexp{
		regexp.MustCompile(`^/(?:[a-z]{2}/)?embed/(\d+)/?$`),
		regexp.MustCompile(`^/(?:[a-z]{2}/)?videos?/(\d+)/([\w-]+)/?$`),
		regexp.MustCompile(`^/(?:[a-z]{2}/)?videos?/([\w-]+)-(\d+)(?:/|\.html)?$`),
		regexp.MustCompile(`^/(?:[a-z]{2}/)?videos?/([\w-]+)/?$`),
		regexp.MustCompile(`^/(?:[a-z]{2}/)?(\d+)/([\w-]+)/?$`),
		regexp.MustCompile(`^/(\d+)/?$`),
		regexp.MustCompile(`^/(?:[a-z]{2}/)?(\d+)-([a-z0-9-]+)/?$`),
	}
	licenseRe   = regexp.MustCompile(`license_code\s*?:\s*?'(.+?)'`)
	qualityText = regexp.MustCompile(`([a-z0-9_]+_text)\s*:\s*'(\d+p?|\d+p(?:\s*(?:HD|FHD|HQ|2K|4K))?|(?:HD|FHD|HQ|2K|4K))'`)
	functionURL = regexp.MustCompile(`(function/0/https?://[A-Za-z0-9.\-/]+/get_file/[^<>"']*?)(?:&amp|'|")`)
	sourcesRe   = regexp.MustCompile(`sources\s*?:\s*?(\[.*?\])`)
	fileURLRe   = regexp.MustCompile(`'file'\s*:\s*'((?:http)[^<>"']*?(?:mp4|flv|m3u8)[^<>"']*?)'`)
	plainURLRe  = regexp.MustCompile(`\b(?:file|video_url|url)\b:\s*("|')(http[^<>"']*?\.(?:m3u8|mp4|flv)[^<>"']*?)("|')`)
	// RSC/Astro format: HTML-entity-encoded JSON where each quality is
	// {"name":[0,"720p"],...,"src":[0,"https://...720p.mp4?..."]}.
	// Match after HTML-unescaping the page; [^}] ensures we stay inside one object.
	rscVideoRe = regexp.MustCompile(`"name":\[0,"([^"]+)"\][^}]{0,300}"src":\[0,"(https?://[^"]+(?:mp4|m3u8|flv)[^"]*)"\]`)
	ogTitle    = regexp.MustCompile(`(?i)<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)["']`)
	titleTag   = regexp.MustCompile(`(?is)<title>\s*([^<]+?)\s*</title>`)
	digitsOnly = regexp.MustCompile(`^\d+$`)
	px         = regexp.MustCompile(`^(\d+)`)
)

type Hoster struct {
	Hosts map[string]bool
}

func New() *Hoster {
	hosts := make(map[string]bool, len(knownDomains)*2)
	for _, d := range knownDomains {
		hosts[d] = true
		hosts["www."+d] = true
	}
	return &Hoster{Hosts: hosts}
}

func (*Hoster) Name() string { return "kvs" }

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" || !h.Hosts[strings.ToLower(u.Hostname())] {
		return false
	}
	for _, re := range videoPaths {
		if re.MatchString(u.Path) {
			return true
		}
	}
	return false
}

func calcSeed(license string, hashRange int) string {
	var fb strings.Builder
	for _, c := range license {
		if c == '$' {
			continue
		}
		if c != '0' {
			fb.WriteRune(c)
		} else {
			fb.WriteByte('1')
		}
	}
	f := fb.String()
	j := len(f) / 2
	k, _ := strconv.Atoi(f[:j+1])
	l, _ := strconv.Atoi(f[j:])
	g := l - k
	if g < 0 {
		g = -g
	}
	fi := g
	g = k - l
	if g < 0 {
		g = -g
	}
	fi += g
	fi *= 2
	s := strconv.Itoa(fi)
	limit := hashRange/2 + 2
	var m strings.Builder
	for g2 := 0; g2 < j+1; g2++ {
		for h := 1; h <= 4; h++ {
			v, _ := strconv.Atoi(string(license[g2+h]))
			add, _ := strconv.Atoi(string(s[g2]))
			n := v + add
			if n >= limit {
				n -= limit
			}
			m.WriteString(strconv.Itoa(n))
		}
	}
	return m.String()
}

func DecryptURL(videoURL, license string) (string, error) {
	if !strings.HasPrefix(videoURL, "function/0/") {
		return videoURL, nil
	}
	const hashRange = 16
	parts := strings.Split(videoURL, "/")
	if len(parts) < 8 || len(parts[7]) < 2*hashRange {
		return "", errors.New("unexpected encrypted video URL")
	}
	if len(license) < 5 {
		return "", errors.New("license code missing")
	}
	hash := parts[7][:2*hashRange]
	rest := parts[7][2*hashRange:]
	seed := calcSeed(license, hashRange)
	for k := len(hash) - 1; k >= 0; k-- {
		hb := []byte(hash)
		l := k
		for m := k; m < len(seed); m++ {
			l += int(seed[m] - '0')
		}
		for l >= len(hb) {
			l -= len(hb)
		}
		out := make([]byte, len(hb))
		for o := range hb {
			switch {
			case o == k:
				out[o] = hb[l]
			case o == l:
				out[o] = hb[k]
			default:
				out[o] = hb[o]
			}
		}
		hash = string(out)
	}
	parts[7] = hash + rest
	res := strings.Join(parts[2:], "/")
	if strings.HasSuffix(videoURL, "/") && !strings.HasSuffix(res, "/") {
		res += "/"
	}
	return res, nil
}

func qualityOf(s string) int {
	s = strings.ToUpper(strings.TrimSpace(s))
	switch {
	case strings.HasPrefix(s, "HQ"):
		return 720
	case strings.HasPrefix(s, "FHD"):
		return 1080
	case strings.HasPrefix(s, "2K"):
		return 1440
	case strings.HasPrefix(s, "4K"):
		return 2160
	case strings.HasPrefix(s, "HD"):
		return 1080
	}
	if m := px.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

func validDirect(u string) bool {
	if !strings.HasPrefix(u, "http") {
		return false
	}
	l := strings.ToLower(u)
	return strings.Contains(l, "/get_file/") || strings.Contains(l, ".mp4") || strings.Contains(l, ".m3u8") || strings.Contains(l, ".flv")
}

type Candidate struct {
	URL     string
	Quality int
}

func FindVideoURL(page string) (string, error) {
	c, err := FindVideoURLs(page)
	if err != nil {
		return "", err
	}
	return c[0].URL, nil
}

// FindVideoURLs lists every quality the page offers, best first.
func FindVideoURLs(page string) ([]Candidate, error) {
	license := ""
	if m := licenseRe.FindStringSubmatch(page); m != nil {
		license = m[1]
	}
	var cands []Candidate
	seen := map[string]bool{}
	consider := func(raw string, q int) {
		raw = html.UnescapeString(raw)
		u, err := DecryptURL(raw, license)
		if err != nil || !validDirect(u) {
			return
		}
		if !seen[u] {
			seen[u] = true
			cands = append(cands, Candidate{u, q})
		}
	}
	if src := sourcesRe.FindStringSubmatch(page); src != nil {
		if m := fileURLRe.FindStringSubmatch(src[1]); m != nil {
			consider(m[1], 0)
		}
	}
	for _, t := range qualityText.FindAllStringSubmatch(page, -1) {
		varName := strings.TrimSuffix(t[1], "_text")
		re := regexp.MustCompile(regexp.QuoteMeta(varName) + `\s*:\s*'((?:http|/|function/0/)[^<>"']*?)'`)
		if m := re.FindStringSubmatch(page); m != nil {
			consider(m[1], qualityOf(t[2]))
		}
	}
	if len(cands) == 0 {
		for _, m := range functionURL.FindAllStringSubmatch(page, -1) {
			consider(m[1], 0)
		}
	}
	if len(cands) == 0 {
		if m := plainURLRe.FindStringSubmatch(page); m != nil {
			consider(m[2], 0)
		}
	}
	// RSC/Astro layout: video URLs are HTML-entity-encoded JSON objects.
	// HTML-unescape and pick the highest quality "src" entry.
	if len(cands) == 0 {
		for _, m := range rscVideoRe.FindAllStringSubmatch(html.UnescapeString(page), -1) {
			consider(m[2], qualityOf(m[1]))
		}
	}
	if len(cands) == 0 {
		return nil, errors.New("no video URL found on the page (layout not supported or login required)")
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Quality > cands[j].Quality })
	return cands, nil
}

func pageTitle(page string) string {
	for _, re := range []*regexp.Regexp{ogTitle, titleTag} {
		if m := re.FindStringSubmatch(page); m != nil {
			if t := strings.TrimSpace(html.UnescapeString(m[1])); t != "" {
				return t
			}
		}
	}
	return ""
}

func (h *Hoster) fetch(ctx context.Context, c *http.Client, u *url.URL) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	for k, vs := range browser.NavigationHeaders() {
		req.Header[k] = vs
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return "", errors.New("video not found")
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable {
		resp.Body.Close()
		res, rerr := browser.RenderPage(ctx, u.String(), 20*time.Second)
		if rerr != nil {
			return "", fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		}
		return res.HTML, nil
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return string(b), err
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	page, err := h.fetch(ctx, c, u)
	if err != nil {
		return nil, err
	}
	video, err := FindVideoURL(page)
	if err != nil {
		return nil, err
	}
	title := plugin.Sanitize(pageTitle(page))
	if title == "" {
		title = strings.Trim(strings.ReplaceAll(u.Path, "/", "_"), "_")
	}
	ext := ".mp4"
	if strings.Contains(strings.ToLower(video), ".m3u8") {
		ext = ".ts"
	}
	return &plugin.Resolved{Name: title + ext, Size: -1, URL: video, Header: http.Header{
		"Referer":         {u.String()},
		"User-Agent":      {browser.ChromeUA},
		"Accept":          {"*/*"},
		"Accept-Language": {"en-US,en;q=0.9"},
		"Sec-Fetch-Mode":  {"no-cors"},
		"Sec-Fetch-Dest":  {"video"},
		"Sec-Fetch-Site":  {"same-origin"},
	}}, nil
}

// Expand offers every quality of the page as its own link, best first, so the quality can be chosen.
func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	if !plugin.WantsAllStreams(ctx) {
		return nil, nil
	}
	page, err := h.fetch(ctx, c, u)
	if err != nil {
		return nil, err
	}
	cands, err := FindVideoURLs(page)
	if err != nil {
		return nil, err
	}
	known := 0
	for _, c := range cands {
		if c.Quality > 0 {
			known++
		}
	}
	if len(cands) < 2 || known < 2 {
		return nil, nil
	}
	title := plugin.Sanitize(pageTitle(page))
	if title == "" {
		title = strings.Trim(strings.ReplaceAll(u.Path, "/", "_"), "_")
	}
	exp := &plugin.Expansion{Package: title}
	for i, cand := range cands {
		ext := ".mp4"
		if strings.Contains(strings.ToLower(cand.URL), ".m3u8") {
			ext = ".ts"
		}
		exp.Items = append(exp.Items, &plugin.Resolved{
			Source: u.String() + "#q=" + strconv.Itoa(cand.Quality), Name: plugin.Sanitize(fmt.Sprintf("%s [%dp]%s", title, cand.Quality, ext)), Size: -1, URL: cand.URL,
			Kind: plugin.KindMuxed, Group: u.Path, Height: cand.Quality, Disabled: i > 0,
			Header: http.Header{
				"Referer":         {u.String()},
				"User-Agent":      {browser.ChromeUA},
				"Accept":          {"*/*"},
				"Accept-Language": {"en-US,en;q=0.9"},
				"Sec-Fetch-Mode":  {"no-cors"},
				"Sec-Fetch-Dest":  {"video"},
				"Sec-Fetch-Site":  {"same-origin"},
			},
		})
	}
	return exp, nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	page, err := h.fetch(ctx, c, source)
	if err != nil {
		return nil, err
	}
	cands, err := FindVideoURLs(page)
	if err != nil {
		return nil, err
	}
	video := cands[0].URL
	if want, ok := strings.CutPrefix(source.Fragment, "q="); ok {
		if q, err := strconv.Atoi(want); err == nil {
			for _, c := range cands {
				if c.Quality == q {
					video = c.URL
					break
				}
			}
		}
	}
	page0 := *source
	page0.Fragment = ""
	out := *r
	out.URL = video
	out.Header = http.Header{
		"Referer":         {page0.String()},
		"User-Agent":      {browser.ChromeUA},
		"Accept":          {"*/*"},
		"Accept-Language": {"en-US,en;q=0.9"},
		"Sec-Fetch-Mode":  {"no-cors"},
		"Sec-Fetch-Dest":  {"video"},
		"Sec-Fetch-Site":  {"same-origin"},
	}
	return &out, nil
}

var _ = digitsOnly

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	if strings.HasSuffix(r.Name, ".ts") {
		return hls.Hoster{}.Download(ctx, c, r, dest, limiter, progress)
	}
	return transfer.Download(ctx, c, transfer.Request{URL: r.URL, Header: r.Header, Dest: dest, Chunks: 4, Limiter: limiter, OnProgress: progress})
}
