package directhttp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"godownloader/plugin"
)

var ErrNotAFile = errors.New("not a downloadable file (this is a web page)")

type Hoster struct{}

func (Hoster) Name() string { return "directhttp" }

func (Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func Probe(ctx context.Context, c *http.Client, u *url.URL, extra http.Header) (*plugin.Resolved, error) {
	header := http.Header{}
	for k, v := range extra {
		header[k] = append([]string(nil), v...)
	}
	target := *u
	if target.User != nil {
		pass, _ := target.User.Password()
		token := base64.StdEncoding.EncodeToString([]byte(target.User.Username() + ":" + pass))
		header.Set("Authorization", "Basic "+token)
		target.User = nil
	}
	do := func() (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, err
		}
		for k, v := range header {
			req.Header[k] = v
		}
		req.Header.Set("Range", "bytes=0-0")
		req.Header.Set("Accept-Encoding", "identity")
		if req.Header.Get("User-Agent") == "" {
			req.Header.Set("User-Agent", "godownloader/0.1")
		}
		return c.Do(req)
	}
	resp, err := do()
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized && header.Get("Authorization") == "" &&
		strings.HasPrefix(strings.ToLower(resp.Header.Get("WWW-Authenticate")), "basic") {
		if user, pass, ok := plugin.CredentialsFor(ctx, target.Hostname()); ok {
			resp.Body.Close()
			header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(user+":"+pass)))
			if resp, err = do(); err != nil {
				return nil, err
			}
		}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, errors.New("401 Unauthorized: login required")
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
	case resp.StatusCode >= 400:
		return nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	if isHTMLPage(resp.Header) {
		return nil, ErrNotAFile
	}
	size := resp.ContentLength
	if resp.StatusCode == http.StatusPartialContent {
		size = -1
		if cr := resp.Header.Get("Content-Range"); cr != "" {
			if i := strings.LastIndex(cr, "/"); i >= 0 {
				if n, err := strconv.ParseInt(cr[i+1:], 10, 64); err == nil {
					size = n
				}
			}
		}
	}
	final := resp.Request.URL
	out := &plugin.Resolved{
		Name: plugin.FileName(resp.Header, final),
		Size: size,
		URL:  final.String(),
	}
	if len(header) > 0 {
		out.Header = header
	}
	return out, nil
}

func isHTMLPage(h http.Header) bool {
	mt, _, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || (mt != "text/html" && mt != "application/xhtml+xml") {
		return false
	}
	cd := strings.ToLower(h.Get("Content-Disposition"))
	return !strings.Contains(cd, "attachment") && !strings.Contains(cd, "filename")
}

func (Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return Probe(ctx, c, u, nil)
}

var hrefPattern = regexp.MustCompile(`(?i)<a\s[^>]*href\s*=\s*["']([^"']+)["']`)

const maxIndexBytes = 4 << 20

func (h Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	if !strings.HasSuffix(u.Path, "/") {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	if !isHTMLPage(resp.Header) {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexBytes))
	if err != nil {
		return nil, err
	}
	if !strings.Contains(strings.ToLower(string(body)), "index of") {
		return nil, nil
	}
	base := resp.Request.URL
	seen := map[string]bool{}
	var files []*url.URL
	for _, m := range hrefPattern.FindAllStringSubmatch(string(body), -1) {
		href := strings.TrimSpace(m[1])
		if href == "" || href[0] == '?' || href[0] == '#' {
			continue
		}
		ref, err := base.Parse(href)
		if err != nil || ref.Host != base.Host || strings.HasSuffix(ref.Path, "/") {
			continue
		}
		if !strings.HasPrefix(ref.Path, base.Path) {
			continue
		}
		ref.RawQuery, ref.Fragment = "", ""
		if seen[ref.String()] {
			continue
		}
		seen[ref.String()] = true
		files = append(files, ref)
	}
	if len(files) == 0 {
		return nil, nil
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })

	items := make([]*plugin.Resolved, len(files))
	errs := make([]error, len(files))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, f := range files {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r, err := h.Resolve(ctx, c, f)
			if err != nil {
				r = &plugin.Resolved{Name: path.Base(f.Path), URL: f.String(), Size: -1}
				errs[i] = err
			}
			r.Source = f.String()
			items[i] = r
		}()
	}
	wg.Wait()
	var good []*plugin.Resolved
	for i, r := range items {
		if errs[i] == nil {
			good = append(good, r)
		}
	}
	name := strings.Trim(path.Base(strings.TrimSuffix(base.Path, "/")), "/.")
	if name == "" {
		name = base.Hostname()
	}
	if unescaped, err := url.PathUnescape(name); err == nil {
		name = unescaped
	}
	return &plugin.Expansion{Package: plugin.Sanitize(name), Items: good}, nil
}
