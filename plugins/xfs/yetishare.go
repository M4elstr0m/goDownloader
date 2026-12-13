package xfs

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"godownloader/plugin"
)

var (
	yetiPath     = regexp.MustCompile(`^/([A-Za-z0-9]{6,16})(?:/[^/?]+)?$`)
	yetiDataLink = regexp.MustCompile(`(?is)(?:dlTimer\(\{.*?|x-data\s*=\s*"\s*\{.*?)["']?link["']?\s*:\s*["'](https?://[^"']+)["']`)
	yetiContinue = []*regexp.Regexp{
		regexp.MustCompile(`\$\('\.download-timer'\)\.html\("<a href='(https?://[^<>"']*?)'`),
		regexp.MustCompile(`class='btn btn-free'[^>]*href='([^<>"']*?)'`),
		regexp.MustCompile(`(?s)<div class="captchaPageTable">\s*<form method="POST" action="(https?://[^<>"]*?)"`),
		regexp.MustCompile(`(https?://[^/\s"']+/[^<>"':\s]*pt=[^<>"'\s]*)["']`),
	}
	yetiDownload = []*regexp.Regexp{
		regexp.MustCompile(`openUrl\(\s*["']((?:https?:)?//[A-Za-z0-9.-]+\.[^/]+/[^<>"']*?[?&]download_token=[A-Za-z0-9]+[^<>"']*?)["']`),
		regexp.MustCompile(`source\s*:\s*["']((?:https?:)?//[A-Za-z0-9.-]+\.[^/]+/[^<>"']*?[?&]download_token=[A-Za-z0-9]+[^<>"']*?)["']`),
		regexp.MustCompile(`["']((?:https?:)?//[A-Za-z0-9.-]+\.[^/]+/[^<>"']*?[?&]download_token=[A-Za-z0-9]+[^<>"']*?)["']`),
		regexp.MustCompile(`"(https?://[^"]+/files/[^"]+)"`),
	}
	yetiTimer   = regexp.MustCompile(`(?is)dlTimer\(\{[^}]*?"?(?:time|seconds)"?\s*:\s*(\d+)|(?:timer|seconds)\s*[:=]\s*(\d+)`)
	yetiOffline = regexp.MustCompile(`(?i)file (?:has been|was) removed|file not found|no longer available|has been deleted|invalid url|not exist`)
	yetiName    = regexp.MustCompile(`(?is)<title>\s*(?:Download\s+)?([^<]+?)\s*(?:-\s*[^<-]+)?</title>|<h1[^>]*>\s*(?:Download\s+)?([^<]{3,200}?)\s*</h1>`)
)

type Yeti struct {
	Hosts   map[string]bool
	Sleep   func(ctx context.Context, d time.Duration) error
	MaxWait time.Duration
}

func NewYeti() *Yeti {
	hosts := make(map[string]bool, len(yetiDomains)*2)
	for _, d := range yetiDomains {
		hosts[d] = true
		hosts["www."+d] = true
	}
	return &Yeti{Hosts: hosts}
}

func (*Yeti) Name() string { return "yetishare" }

var yetiReserved = map[string]bool{"login": true, "register": true, "upload": true, "terms": true, "contact": true, "faq": true, "account": true, "page": true, "forgot": true}

func (y *Yeti) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" || !y.Hosts[strings.ToLower(u.Hostname())] {
		return false
	}
	m := yetiPath.FindStringSubmatch(u.Path)
	return m != nil && !yetiReserved[strings.ToLower(m[1])]
}

func (y *Yeti) base() *Hoster { return &Hoster{Sleep: y.Sleep, MaxWait: y.MaxWait} }

func yetiDownloadLink(page string) string {
	for _, re := range yetiDownload {
		if m := re.FindStringSubmatch(page); m != nil {
			link := html.UnescapeString(m[1])
			if strings.HasPrefix(link, "//") {
				link = "https:" + link
			}
			if strings.Contains(link, "download_token=") || strings.Contains(link, "/files/") {
				return link
			}
		}
	}
	return ""
}

func yetiContinueLink(page string) string {
	if m := yetiDataLink.FindStringSubmatch(page); m != nil {
		return html.UnescapeString(m[1])
	}
	for _, re := range yetiContinue {
		if m := re.FindStringSubmatch(page); m != nil {
			return html.UnescapeString(m[1])
		}
	}
	return ""
}

func (y *Yeti) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	h := y.base()
	page, cur, err := h.fetch(ctx, c, http.MethodGet, u.String(), "", nil)
	if err != nil {
		return nil, err
	}
	if yetiOffline.MatchString(page) && yetiContinueLink(page) == "" && yetiDownloadLink(page) == "" {
		return nil, errors.New("file not found or removed")
	}
	name := ""
	if m := yetiName.FindStringSubmatch(page); m != nil {
		name = strings.TrimSpace(html.UnescapeString(m[1] + m[2]))
	}
	if name == "" {
		name = parseName(page)
	}
	if name == "" {
		return nil, errors.New("this does not look like a file page")
	}
	return &plugin.Resolved{Name: name, Size: parseSize(page), URL: cur.String()}, nil
}

func (y *Yeti) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	h := y.base()
	page, cur, err := h.fetch(ctx, c, http.MethodGet, source.String(), "", nil)
	if err != nil {
		return nil, err
	}
	out := *r
	out.Header = http.Header{"Referer": {source.String()}}
	for step := 0; step < 4; step++ {
		if link := yetiDownloadLink(page); link != "" {
			out.URL = link
			return &out, nil
		}
		if err := checkErrors(page); err != nil && step > 0 {
			return nil, err
		}
		if m := yetiTimer.FindStringSubmatch(page); m != nil {
			secs, _ := strconv.Atoi(m[1] + m[2])
			if err := y.sleep(ctx, secs); err != nil {
				return nil, err
			}
		}
		next := yetiContinueLink(page)
		forms := parseForms(page)
		var f *form
		for i := range forms {
			if forms[i].values.Has("submitted") {
				f = &forms[i]
				break
			}
		}
		if next == "" && f == nil {
			if err := checkErrors(page); err != nil {
				return nil, err
			}
			return nil, errors.New("no continue step found: the site layout is not supported")
		}
		target := cur.String()
		if next != "" {
			if a, err := cur.Parse(next); err == nil {
				target = a.String()
			}
		}
		if f == nil {
			page, cur, err = h.fetch(ctx, c, http.MethodGet, target, source.String(), nil)
		} else {
			if !f.values.Has("d") {
				f.values.Set("d", "1")
			}
			f.values.Set("submitted", "1")
			if err := h.solveCaptcha(ctx, c, page, cur.String(), f); err != nil {
				return nil, err
			}
			if f.action != "" && next == "" {
				if a, err := cur.Parse(f.action); err == nil {
					target = a.String()
				}
			}
			page, cur, err = h.fetch(ctx, c, http.MethodPost, target, source.String(), f.values)
		}
		if err != nil {
			return nil, err
		}
	}
	if link := yetiDownloadLink(page); link != "" {
		out.URL = link
		return &out, nil
	}
	return nil, fmt.Errorf("no download link after the last step")
}

func (y *Yeti) sleep(ctx context.Context, secs int) error {
	d := time.Duration(secs) * time.Second
	if d <= 0 {
		return nil
	}
	if limit := y.MaxWait; limit > 0 && d > limit || limit == 0 && d > 3*time.Minute {
		return fmt.Errorf("%w: the site asks to wait %d seconds", plugin.ErrTemporary, secs)
	}
	if y.Sleep != nil {
		return y.Sleep(ctx, d)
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
