package flashvars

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
	hosts      = []string{"pornhub.com", "pornhub.org", "pornhubpremium.com", "pornhubpremium.org"}
	viewkey    = regexp.MustCompile(`^[0-9a-zA-Z]{6,32}$`)
	embedPath  = regexp.MustCompile(`^/embed/([0-9a-zA-Z]{6,32})/?$`)
	varStart   = regexp.MustCompile(`var\s+flashvars_\d*\s*=\s*\{`)
	ogTitle    = regexp.MustCompile(`(?is)<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)`)
	titleTag   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	ageCookies = "accessAgeDisclaimerPH=1; accessAgeDisclaimerUK=1; accessPH=1; age_verified=1; platform=pc; hasVisited=1; cookiesBannerSeen=1"
)

type Hoster struct{}

func New() *Hoster { return &Hoster{} }

func (*Hoster) Name() string { return "flashvars" }

func key(u *url.URL) string {
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	ok := false
	for _, h := range hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			ok = true
		}
	}
	if !ok {
		return ""
	}
	if u.Path == "/view_video.php" {
		if k := u.Query().Get("viewkey"); viewkey.MatchString(k) {
			return k
		}
	}
	if m := embedPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

func (*Hoster) Matches(u *url.URL) bool { return key(u) != "" }

func canonical(u *url.URL) string {
	return fmt.Sprintf("%s://%s/view_video.php?viewkey=%s", u.Scheme, u.Host, key(u))
}

type Candidate struct {
	Quality int
	URL     string
	HLS     bool
}

type definition struct {
	Format   string          `json:"format"`
	VideoURL string          `json:"videoUrl"`
	Quality  json.RawMessage `json:"quality"`
	Height   json.RawMessage `json:"height"`
}

func number(raw json.RawMessage) int {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.ToLower(s), "p"))
		return n
	}
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	return 0
}

func flashvarsOf(page string) (map[string]json.RawMessage, error) {
	loc := varStart.FindStringIndex(page)
	if loc == nil {
		return nil, errors.New("no player data on the page (private, removed or protected video)")
	}
	dec := json.NewDecoder(strings.NewReader(page[loc[1]-1:]))
	var vars map[string]json.RawMessage
	if err := dec.Decode(&vars); err != nil {
		return nil, fmt.Errorf("unexpected player data: %w", err)
	}
	return vars, nil
}

func titleOf(page string, vars map[string]json.RawMessage) string {
	var t string
	if json.Unmarshal(vars["video_title"], &t) == nil && strings.TrimSpace(t) != "" {
		return plugin.Sanitize(html.UnescapeString(t))
	}
	for _, re := range []*regexp.Regexp{ogTitle, titleTag} {
		if m := re.FindStringSubmatch(page); m != nil {
			if t := strings.TrimSpace(html.UnescapeString(m[1])); t != "" {
				return plugin.Sanitize(t)
			}
		}
	}
	return ""
}

func headers(referer string) http.Header {
	h := browser.NavigationHeaders()
	h.Set("Cookie", ageCookies)
	if referer != "" {
		h.Set("Referer", referer)
		h.Set("Accept", "*/*")
		h.Set("Sec-Fetch-Dest", "empty")
		h.Set("Sec-Fetch-Mode", "cors")
		h.Set("Sec-Fetch-Site", "same-origin")
	}
	return h
}

func get(ctx context.Context, c *http.Client, target, referer string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header = headers(referer)
	return c.Do(req)
}

func fetchPage(ctx context.Context, c *http.Client, u *url.URL) (string, error) {
	page := canonical(u)
	resp, err := get(ctx, c, page, "")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return "", errors.New("video not found")
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests:
		res, rerr := browser.RenderPage(ctx, page, 20*time.Second)
		if rerr != nil {
			return "", fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		}
		return res.HTML, nil
	case resp.StatusCode >= 400:
		return "", fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 6<<20))
	return string(b), err
}

func progressive(ctx context.Context, c *http.Client, api, referer string) []Candidate {
	resp, err := get(ctx, c, api, referer)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil
	}
	var list []definition
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&list) != nil {
		return nil
	}
	var out []Candidate
	for _, d := range list {
		if d.VideoURL != "" {
			out = append(out, Candidate{Quality: max(number(d.Quality), number(d.Height)), URL: d.VideoURL})
		}
	}
	return out
}

func Candidates(ctx context.Context, c *http.Client, page, referer string) ([]Candidate, map[string]json.RawMessage, error) {
	vars, err := flashvarsOf(page)
	if err != nil {
		return nil, nil, err
	}
	var defs []definition
	if err := json.Unmarshal(vars["mediaDefinitions"], &defs); err != nil || len(defs) == 0 {
		return nil, nil, errors.New("no playable stream found (private, geo-blocked or protected video)")
	}
	byQuality := map[int]Candidate{}
	var master string
	for _, d := range defs {
		if d.VideoURL == "" {
			continue
		}
		d.VideoURL = html.UnescapeString(strings.ReplaceAll(d.VideoURL, `\/`, "/"))
		switch d.Format {
		case "mp4":
			for _, cand := range progressive(ctx, c, d.VideoURL, referer) {
				byQuality[cand.Quality] = cand
			}
		case "hls":
			q := max(number(d.Quality), number(d.Height))
			if q == 0 {
				master = d.VideoURL
				continue
			}
			if _, ok := byQuality[q]; !ok {
				byQuality[q] = Candidate{Quality: q, URL: d.VideoURL, HLS: true}
			}
		}
	}
	var out []Candidate
	for _, cand := range byQuality {
		out = append(out, cand)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Quality > out[j].Quality })
	if len(out) == 0 && master != "" {
		out = append(out, Candidate{URL: master, HLS: true})
	}
	if len(out) == 0 {
		return nil, nil, errors.New("no playable stream found (private, geo-blocked or protected video)")
	}
	return out, vars, nil
}

func mediaHeader(page string) http.Header {
	return http.Header{
		"Referer":         {page},
		"User-Agent":      {browser.ChromeUA},
		"Accept":          {"*/*"},
		"Accept-Language": {"en-US,en;q=0.9"},
		"Sec-Fetch-Mode":  {"no-cors"},
		"Sec-Fetch-Dest":  {"video"},
		"Sec-Fetch-Site":  {"cross-site"},
	}
}

func extension(c Candidate) string {
	if c.HLS {
		return ".ts"
	}
	return ".mp4"
}

func name(title, k string, c Candidate, labelled bool) string {
	if title == "" {
		title = k
	}
	if labelled && c.Quality > 0 {
		title = fmt.Sprintf("%s [%dp]", title, c.Quality)
	}
	return plugin.Sanitize(title) + extension(c)
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	page, err := fetchPage(ctx, c, u)
	if err != nil {
		return nil, err
	}
	cands, vars, err := Candidates(ctx, c, page, canonical(u))
	if err != nil {
		return nil, err
	}
	best := cands[0]
	return &plugin.Resolved{Name: name(titleOf(page, vars), key(u), best, false), Size: -1, URL: best.URL, Header: mediaHeader(canonical(u))}, nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	if !plugin.WantsAllStreams(ctx) {
		return nil, nil
	}
	page, err := fetchPage(ctx, c, u)
	if err != nil {
		return nil, err
	}
	cands, vars, err := Candidates(ctx, c, page, canonical(u))
	if err != nil {
		return nil, err
	}
	known := 0
	for _, cand := range cands {
		if cand.Quality > 0 {
			known++
		}
	}
	if known < 2 {
		return nil, nil
	}
	title := titleOf(page, vars)
	if title == "" {
		title = key(u)
	}
	exp := &plugin.Expansion{Package: title}
	for i, cand := range cands {
		exp.Items = append(exp.Items, &plugin.Resolved{
			Source: canonical(u) + "#q=" + strconv.Itoa(cand.Quality), Name: name(title, key(u), cand, true), Size: -1, URL: cand.URL,
			Kind: plugin.KindMuxed, Group: key(u), Height: cand.Quality, Disabled: i > 0, Header: mediaHeader(canonical(u)),
		})
	}
	return exp, nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	page, err := fetchPage(ctx, c, source)
	if err != nil {
		return nil, err
	}
	cands, _, err := Candidates(ctx, c, page, canonical(source))
	if err != nil {
		return nil, err
	}
	pick := cands[0]
	if want, ok := strings.CutPrefix(source.Fragment, "q="); ok {
		if q, err := strconv.Atoi(want); err == nil {
			for _, cand := range cands {
				if cand.Quality == q {
					pick = cand
					break
				}
			}
		}
	}
	out := *r
	out.URL = pick.URL
	out.Header = mediaHeader(canonical(source))
	return &out, nil
}

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	if strings.HasSuffix(r.Name, ".ts") {
		return hls.Hoster{}.Download(ctx, c, r, dest, limiter, progress)
	}
	return transfer.Download(ctx, c, transfer.Request{URL: r.URL, Header: r.Header, Dest: dest, Chunks: 4, Limiter: limiter, OnProgress: progress})
}
