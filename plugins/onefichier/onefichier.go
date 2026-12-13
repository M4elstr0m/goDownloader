package onefichier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"godownloader/plugin"
)

var domains = []string{"1fichier.com", "alterupload.com", "cjoint.net", "desfichiers.net", "desfichiers.com", "dfichiers.com", "megadl.fr", "mesfichiers.org", "piecejointe.net", "pjointe.com", "tenvoi.com", "dl4free.com"}

var (
	fileID    = regexp.MustCompile(`^/?\?([a-z0-9]{5,20})(?:[^a-z0-9].*)?$`)
	dlLink    = regexp.MustCompile(`(?is)<a href="([^"]+)"[^>]*>\s*(?:Click here to|Start your) download`)
	dlLinkAlt = regexp.MustCompile(`(?is)align:middle">\s+<a href=("|')(https?://[a-zA-Z0-9_\-]+\.(?:1fichier|desfichiers)\.com/[a-zA-Z0-9]+.*?)("|')`)
	waitMin   = regexp.MustCompile(`(?is)(?:you must wait (?:at least|up to)\s*|>\s*You must wait\s*|>\s*Vous devez attendre encore\s*)(\d+)\s*minutes`)
	formTag   = regexp.MustCompile(`(?is)<form\b([^>]*)>(.*?)</form>`)
	inputTag  = regexp.MustCompile(`(?is)<input\b([^>]*)>`)
	attr      = regexp.MustCompile(`(?is)([a-z\-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

type Hoster struct {
	Site string
	API  string
}

func New() *Hoster {
	return &Hoster{Site: "https://1fichier.com", API: "https://api.1fichier.com/v1"}
}

func (*Hoster) Name() string { return "1fichier" }

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	ok := false
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			ok = true
		}
	}
	if !ok && h.Site != "https://1fichier.com" {
		ok = strings.HasPrefix(h.Site, u.Scheme+"://"+u.Host)
	}
	return ok && fileID.MatchString(strings.TrimPrefix(u.RequestURI(), "/")+"")
}

func id(u *url.URL) string {
	m := fileID.FindStringSubmatch(strings.TrimPrefix(u.RequestURI(), "/"))
	if m == nil {
		return ""
	}
	return m[1]
}

func (h *Hoster) client(c *http.Client) *http.Client {
	jar, _ := cookiejar.New(nil)
	cc := *c
	cc.Jar = jar
	return &cc
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	fid := id(u)
	if fid == "" {
		return nil, errors.New("not a 1fichier link")
	}
	content := h.Site + "/?" + fid
	form := url.Values{"links[]": {content}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.Site+"/check_links.pl", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("%w: http %d", plugin.ErrTemporary, resp.StatusCode)
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, fid) {
			continue
		}
		parts := strings.Split(line, ";")
		switch len(parts) {
		case 3:
			size, _ := strconv.ParseInt(parts[2], 10, 64)
			return &plugin.Resolved{Source: u.String(), Name: plugin.Sanitize(parts[1]), Size: size}, nil
		case 4:
			if strings.EqualFold(parts[3], "PRIVATE") {
				return &plugin.Resolved{Source: u.String(), Name: fid}, nil
			}
			return nil, errors.New("1fichier: file not found (" + parts[3] + ")")
		}
	}
	return nil, errors.New("1fichier: file not found")
}

func isFile(resp *http.Response) bool {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	return resp.StatusCode == 200 && !strings.HasPrefix(ct, "text/html") || strings.Contains(strings.ToLower(resp.Header.Get("Content-Disposition")), "attachment")
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	fid := id(source)
	if fid == "" {
		return nil, errors.New("not a 1fichier link")
	}
	if _, key, ok := plugin.CredentialsFor(ctx, "1fichier.com"); ok && key != "" {
		return h.linkAPI(ctx, c, fid, key, r)
	}
	return h.linkFree(ctx, c, fid, r)
}

func (h *Hoster) linkAPI(ctx context.Context, c *http.Client, fid, key string, r *plugin.Resolved) (*plugin.Resolved, error) {
	payload, _ := json.Marshal(map[string]any{"url": h.Site + "/?" + fid, "inline": 0, "cdn": 0, "restrict_ip": 0, "no_ssl": 0})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.API+"/download/get_token.cgi", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		URL     string `json:"url"`
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("1fichier API: http %d", resp.StatusCode)
	}
	if resp.StatusCode == 403 || resp.StatusCode == 401 {
		return nil, errors.New("1fichier API: the API key was refused")
	}
	if out.Status != "OK" || out.URL == "" {
		if strings.Contains(strings.ToLower(out.Message), "too many") || resp.StatusCode == 429 {
			return nil, fmt.Errorf("%w: %s", plugin.ErrTemporary, out.Message)
		}
		return nil, fmt.Errorf("1fichier API: %s", out.Message)
	}
	return &plugin.Resolved{Name: r.Name, Size: r.Size, URL: out.URL}, nil
}

func parseForm(page string) (action string, values url.Values, ok bool) {
	m := formTag.FindStringSubmatch(page)
	if m == nil {
		return "", nil, false
	}
	for _, a := range attr.FindAllStringSubmatch(m[1], -1) {
		if strings.EqualFold(a[1], "action") {
			action = a[2] + a[3]
		}
	}
	values = url.Values{}
	for _, in := range inputTag.FindAllStringSubmatch(m[2], -1) {
		var name, value, typ string
		for _, a := range attr.FindAllStringSubmatch(in[1], -1) {
			v := a[2] + a[3]
			switch strings.ToLower(a[1]) {
			case "name":
				name = v
			case "value":
				value = v
			case "type":
				typ = strings.ToLower(v)
			}
		}
		if name == "" || typ == "submit" || typ == "button" {
			continue
		}
		values.Set(name, value)
	}
	return action, values, true
}

func (h *Hoster) get(ctx context.Context, c *http.Client, target string, form url.Values) (*http.Response, []byte, error) {
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if isFile(resp) {
		return resp, nil, nil
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return resp, data, nil
}

func (h *Hoster) linkFree(ctx context.Context, c *http.Client, fid string, r *plugin.Resolved) (*plugin.Resolved, error) {
	c = h.client(c)
	page := h.Site + "/?" + fid
	resp, body, err := h.get(ctx, c, page, nil)
	if err != nil {
		return nil, err
	}
	if body == nil {
		return &plugin.Resolved{Name: r.Name, Size: r.Size, URL: resp.Request.URL.String()}, nil
	}
	if resp.StatusCode == 404 {
		return nil, errors.New("1fichier: file not found")
	}
	if err := pageError(string(body)); err != nil {
		return nil, err
	}
	action, form, ok := parseForm(string(body))
	if !ok {
		return nil, errors.New("1fichier: the download form was not found")
	}
	if _, protected := form["pass"]; protected {
		return nil, errors.New("1fichier: the file is password protected")
	}
	form.Del("save")
	form.Set("did", "1")
	target := page
	if action != "" {
		ref, err := resp.Request.URL.Parse(action)
		if err == nil {
			target = ref.String()
		}
	}
	resp2, body2, err := h.get(ctx, c, target, form)
	if err != nil {
		return nil, err
	}
	if body2 == nil {
		return &plugin.Resolved{Name: r.Name, Size: r.Size, URL: resp2.Request.URL.String()}, nil
	}
	if err := pageError(string(body2)); err != nil {
		return nil, err
	}
	link := ""
	if m := dlLink.FindStringSubmatch(string(body2)); m != nil {
		link = m[1]
	} else if m := dlLinkAlt.FindStringSubmatch(string(body2)); m != nil {
		link = m[2]
	}
	if link == "" {
		return nil, errors.New("1fichier: no download link on the page, the site may have changed")
	}
	abs, err := resp2.Request.URL.Parse(strings.ReplaceAll(link, "&amp;", "&"))
	if err != nil {
		return nil, err
	}
	return &plugin.Resolved{Name: r.Name, Size: r.Size, URL: abs.String()}, nil
}

func pageError(body string) error {
	low := strings.ToLower(body)
	switch {
	case strings.Contains(body, "File not found"):
		return errors.New("1fichier: file not found")
	case strings.Contains(low, "no free slots") || strings.Contains(low, "free slot"):
		return fmt.Errorf("%w: no free download slot", plugin.ErrTemporary)
	}
	if m := waitMin.FindStringSubmatch(body); m != nil {
		return fmt.Errorf("%w: you must wait %s minutes between downloads", plugin.ErrIPBlocked, m[1])
	}
	if strings.Contains(low, "you must wait for another download") || strings.Contains(low, "please wait a few seconds before downloading new ones") || strings.Contains(low, "without premium, you must wait between downloads") {
		return fmt.Errorf("%w: wait between downloads", plugin.ErrIPBlocked)
	}
	return nil
}
