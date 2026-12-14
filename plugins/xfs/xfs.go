package xfs

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"godownloader/captcha"
	"godownloader/plugin"
)

var (
	filePath = regexp.MustCompile(`^/(?:embed-|d/|f/|file/|v/|e/|download/)?([a-z0-9]{12})(?:[/.][^?]*)?$`)

	offlineMarkers = regexp.MustCompile(`(?i)file not found|no such file|was removed|has been removed|file (?:has )?been deleted|could not be found|does not exist|deleted by`)
	nameInput      = regexp.MustCompile(`(?i)<input[^>]+name=["']fname["'][^>]+value=["']([^"']+)["']|<input[^>]+value=["']([^"']+)["'][^>]+name=["']fname["']`)
	nameHeading    = regexp.MustCompile(`(?is)(?:<h[1-4][^>]*class="[^"]*(?:name|title|filename)[^"]*"[^>]*>|Filename\s*:?\s*</[^>]+>\s*<[^>]+>|<h[12][^>]*>)\s*(?:Download\s+)?([^<>]{3,200}?)\s*</`)
	ogTitle        = regexp.MustCompile(`(?i)<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)["']`)
	titleTag       = regexp.MustCompile(`(?is)<title>\s*(?:Download\s+)?([^<]+?)\s*(?:-\s*[^<-]+)?</title>`)
	sizePattern    = regexp.MustCompile(`(?i)\(?\b(\d+(?:[.,]\d+)?)\s*(bytes|kb|mb|gb|tb)\b\)?`)

	formPattern  = regexp.MustCompile(`(?is)<form\b[^>]*>.*?</form>`)
	formAction   = regexp.MustCompile(`(?is)<form\b[^>]*action=["']([^"']*)["']`)
	inputPattern = regexp.MustCompile(`(?is)<input\b[^>]*>`)
	attrPattern  = regexp.MustCompile(`(?is)([a-zA-Z_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	waitPattern  = regexp.MustCompile(`(?is)(?:id=["']countdown_str["'][^>]*>.*?<span[^>]*>\s*(\d+)\s*</span>|var\s+(?:seconds|countdown|timer)\s*=\s*(\d+)|Wait\s*(?:<[^>]+>\s*)*(\d+)\s*(?:<[^>]+>\s*)*seconds?)`)
	sitekeyRe    = regexp.MustCompile(`(?i)data-sitekey=["']([A-Za-z0-9_-]{20,})["']`)
	imageCaptcha = regexp.MustCompile(`(?is)<img[^>]+src=["']([^"']*captcha[^"']*)["']`)
	limitRe      = regexp.MustCompile(`(?i)(?:reached|exceeded)[^<]{0,60}(?:download )?limit|wait[^<]{0,40}(?:minutes?|hours?) before|too many (?:connections|downloads)|download session`)

	linkRegexes = []*regexp.Regexp{
		regexp.MustCompile(`(?is)<a[^>]+href=["'](https?://[^"']+)["'][^>]*>\s*(?:<[^>]+>\s*)*(?:Direct\s+Download|Click\s+here\s+to\s+download|Download\s+(?:File|Now)|Start\s+Download)`),
		regexp.MustCompile(`(?is)(?:direct\s+link|download\s+link)[^<]{0,30}<[^>]*>\s*<a[^>]+href=["'](https?://[^"']+)["']`),
		regexp.MustCompile(`["'](https?://[a-z0-9.-]+(?::\d+)?/d/[a-z0-9]{20,}/[^"'\s<>]+)["']`),
		regexp.MustCompile(`(?is)<a[^>]+href=["'](https?://[^"']+)["'][^>]*class=["'][^"']*(?:btn-dl|download-btn|dl-link|btn_download)[^"']*["']`),
		regexp.MustCompile(`(?is)(?:file|src)\s*:\s*["'](https?://[^"']+\.(?:mp4|mkv|avi|webm|mov|zip|rar|7z|pdf|mp3)[^"']*)["']`),
	}
)

type Hoster struct {
	Hosts   map[string]bool
	Scheme  string
	Sleep   func(ctx context.Context, d time.Duration) error
	MaxWait time.Duration
}

func New() *Hoster {
	hosts := make(map[string]bool, len(knownDomains)*2)
	for _, d := range knownDomains {
		hosts[d] = true
		hosts["www."+d] = true
	}
	return &Hoster{Hosts: hosts, Scheme: "https"}
}

func (*Hoster) Name() string { return "xfilesharing" }

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" || !h.Hosts[strings.ToLower(u.Hostname())] {
		return false
	}
	return filePath.MatchString(u.Path)
}

func fileID(u *url.URL) string {
	if m := filePath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

func (h *Hoster) pageURL(u *url.URL) string {
	return fmt.Sprintf("%s://%s/%s", u.Scheme, u.Host, fileID(u))
}

func (h *Hoster) fetch(ctx context.Context, c *http.Client, method, target, referer string, form url.Values) (string, *url.URL, error) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil, errors.New("file not found")
	}
	if resp.StatusCode >= 400 {
		return "", nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
	return string(b), resp.Request.URL, err
}

func parseSize(page string) int64 {
	m := sizePattern.FindStringSubmatch(page)
	if m == nil {
		return -1
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
	if err != nil {
		return -1
	}
	mult := map[string]float64{"bytes": 1, "kb": 1 << 10, "mb": 1 << 20, "gb": 1 << 30, "tb": 1 << 40}[strings.ToLower(m[2])]
	return int64(v * mult)
}

func parseName(page string) string {
	for _, re := range []*regexp.Regexp{nameInput, nameHeading, ogTitle, titleTag} {
		if m := re.FindStringSubmatch(page); m != nil {
			for _, g := range m[1:] {
				if g = strings.TrimSpace(html.UnescapeString(g)); g != "" {
					return g
				}
			}
		}
	}
	return ""
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	page, _, err := h.fetch(ctx, c, http.MethodGet, h.pageURL(u), "", nil)
	if err != nil {
		return nil, err
	}
	name := parseName(page)
	if name == "" || (offlineMarkers.MatchString(page) && !strings.Contains(page, `value="download1"`) && !strings.Contains(page, "op=download")) {
		if offlineMarkers.MatchString(page) {
			return nil, errors.New("file not found or removed")
		}
		if name == "" {
			return nil, errors.New("this does not look like a file page")
		}
	}
	return &plugin.Resolved{Name: name, Size: parseSize(page), URL: h.pageURL(u)}, nil
}

type form struct {
	action string
	values url.Values
}

func parseForms(page string) []form {
	var out []form
	for _, raw := range formPattern.FindAllString(page, -1) {
		f := form{values: url.Values{}}
		if m := formAction.FindStringSubmatch(raw); m != nil {
			f.action = html.UnescapeString(m[1])
		}
		for _, in := range inputPattern.FindAllString(raw, -1) {
			a := map[string]string{}
			for _, m := range attrPattern.FindAllStringSubmatch(in, -1) {
				v := m[2]
				if v == "" {
					v = m[3]
				}
				a[strings.ToLower(m[1])] = html.UnescapeString(v)
			}
			if a["name"] != "" && !strings.EqualFold(a["type"], "submit") && !strings.EqualFold(a["type"], "button") {
				f.values.Set(a["name"], a["value"])
			}
		}
		if m := regexp.MustCompile(`(?is)name=["']method_free["'][^>]*value=["']([^"']+)["']|value=["']([^"']+)["'][^>]*name=["']method_free["']`).FindStringSubmatch(raw); m != nil {
			v := m[1]
			if v == "" {
				v = m[2]
			}
			f.values.Set("method_free", v)
		}
		out = append(out, f)
	}
	return out
}

func findForm(forms []form, op string) *form {
	for i := range forms {
		if forms[i].values.Get("op") == op {
			return &forms[i]
		}
	}
	return nil
}

func findLink(page string) string {
	for _, re := range linkRegexes {
		if m := re.FindStringSubmatch(page); m != nil {
			return html.UnescapeString(m[1])
		}
	}
	return ""
}

func (h *Hoster) wait(ctx context.Context, page string) error {
	m := waitPattern.FindStringSubmatch(page)
	if m == nil {
		return nil
	}
	secs := 0
	for _, g := range m[1:] {
		if g != "" {
			secs, _ = strconv.Atoi(g)
		}
	}
	d := time.Duration(secs) * time.Second
	if d <= 0 {
		return nil
	}
	if limit := h.MaxWait; limit > 0 && d > limit || limit == 0 && d > 3*time.Minute {
		return fmt.Errorf("%w: the site asks to wait %d seconds", plugin.ErrTemporary, secs)
	}
	if h.Sleep != nil {
		return h.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (h *Hoster) solveCaptcha(ctx context.Context, c *http.Client, page, base string, f *form) error {
	if m := sitekeyRe.FindStringSubmatch(page); m != nil {
		kind, field := "recaptcha2", "g-recaptcha-response"
		lower := strings.ToLower(page)
		switch {
		case strings.Contains(lower, "cf-turnstile") || strings.Contains(lower, "challenges.cloudflare.com/turnstile"):
			kind, field = "turnstile", "cf-turnstile-response"
		case strings.Contains(lower, "h-captcha") || strings.Contains(lower, "hcaptcha.com"):
			kind, field = "hcaptcha", "h-captcha-response"
		}
		token, err := captcha.Solve(ctx, captcha.Challenge{Host: hostOf(base), Kind: kind, SiteKey: m[1], Page: base, Prompt: "Solve the captcha to continue"})
		if err != nil {
			return err
		}
		f.values.Set(field, token)
		if kind == "hcaptcha" {
			f.values.Set("g-recaptcha-response", token)
		}
		return nil
	}
	if m := imageCaptcha.FindStringSubmatch(page); m != nil {
		img, err := h.imageDataURL(ctx, c, base, m[1])
		if err != nil {
			return err
		}
		code, err := captcha.Solve(ctx, captcha.Challenge{Host: hostOf(base), Kind: "image", Prompt: "Type the characters from the picture", Image: img})
		if err != nil {
			return err
		}
		f.values.Set("code", code)
	}
	return nil
}

func hostOf(base string) string {
	if u, err := url.Parse(base); err == nil {
		return u.Hostname()
	}
	return base
}

func (h *Hoster) imageDataURL(ctx context.Context, c *http.Client, base, src string) (string, error) {
	b, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	ref, err := b.Parse(html.UnescapeString(src))
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Referer", base)
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	mime := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(mime, "image/") {
		mime = "image/png"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func checkErrors(page string) error {
	if limitRe.MatchString(page) {
		return fmt.Errorf("%w (download limit or waiting period reached)", plugin.ErrIPBlocked)
	}
	if regexp.MustCompile(`(?i)only (?:for )?premium|premium (?:members|users) only|requires? (?:a )?premium`).MatchString(page) {
		return errors.New("this file can only be downloaded by premium users")
	}
	if regexp.MustCompile(`(?i)wrong captcha|invalid captcha|captcha (?:code )?(?:is )?(?:wrong|incorrect)`).MatchString(page) {
		return errors.New("the captcha answer was wrong")
	}
	return nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	pageURL := h.pageURL(source)
	page, cur, err := h.fetch(ctx, c, http.MethodGet, pageURL, "", nil)
	if err != nil {
		return nil, err
	}
	out := *r
	out.Header = http.Header{"Referer": {pageURL}}
	if link := findLink(page); link != "" && link != cur.String() {
		out.URL = link
		return &out, nil
	}
	f1 := findForm(parseForms(page), "download1")
	if f1 == nil {
		if err := checkErrors(page); err != nil {
			return nil, err
		}
		return nil, errors.New("no download form found: the site layout is not supported")
	}
	if f1.values.Get("method_free") == "" {
		f1.values.Set("method_free", "Free Download")
	}
	action := cur.String()
	if f1.action != "" {
		if a, err := cur.Parse(f1.action); err == nil {
			action = a.String()
		}
	}
	page, cur, err = h.fetch(ctx, c, http.MethodPost, action, pageURL, f1.values)
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 3; attempt++ {
		if link := findLink(page); link != "" && link != cur.String() {
			out.URL = link
			return &out, nil
		}
		if err := checkErrors(page); err != nil && attempt == 0 {
			return nil, err
		}
		f2 := findForm(parseForms(page), "download2")
		if f2 == nil {
			if err := checkErrors(page); err != nil {
				return nil, err
			}
			return nil, errors.New("the second download step was not found: the site layout is not supported")
		}
		if err := h.wait(ctx, page); err != nil {
			return nil, err
		}
		if err := h.solveCaptcha(ctx, c, page, cur.String(), f2); err != nil {
			return nil, err
		}
		target := cur.String()
		if f2.action != "" {
			if a, err := cur.Parse(f2.action); err == nil {
				target = a.String()
			}
		}
		page, cur, err = h.fetch(ctx, c, http.MethodPost, target, pageURL, f2.values)
		if err != nil {
			return nil, err
		}
		if wrong := regexp.MustCompile(`(?i)wrong captcha|invalid captcha`).MatchString(page); wrong && attempt < 2 {
			continue
		}
	}
	if link := findLink(page); link != "" && link != cur.String() {
		out.URL = link
		return &out, nil
	}
	if err := checkErrors(page); err != nil {
		return nil, err
	}
	return nil, errors.New("no download link found after the last step")
}
