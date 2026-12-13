package mediafire

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"godownloader/plugin"
)

var (
	filePath     = regexp.MustCompile(`^/(?:file|view|download)/([a-z0-9]+)(?:/|$)`)
	kNO          = regexp.MustCompile(`kNO\s*=\s*"(https?://[^"]+?)"`)
	downloadBtn  = regexp.MustCompile(`(?is)<a\b[^>]*\bid\s*=\s*"downloadButton"[^>]*>`)
	hrefAttr     = regexp.MustCompile(`(?i)\bhref\s*=\s*"(https?://[^"]+)"`)
	scrambledURL = regexp.MustCompile(`data-scrambled-url\s*=\s*"([^"]+)"`)
)

const userAgent = "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0"

type Hoster struct {
	Hosts   []string
	APIBase string
	Site    string
}

func New() *Hoster {
	return &Hoster{Hosts: []string{"mediafire.com", "www.mediafire.com"}, APIBase: "https://www.mediafire.com/api/1.5", Site: "https://www.mediafire.com"}
}

func (h *Hoster) Name() string { return "mediafire" }

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	for _, host := range h.Hosts {
		if u.Hostname() == host {
			return filePath.MatchString(u.Path)
		}
	}
	return false
}

func quickKey(u *url.URL) string {
	if m := filePath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	key := quickKey(u)
	if key == "" {
		return nil, fmt.Errorf("not a mediafire file link")
	}
	q := url.Values{"quick_key": {key}, "response_format": {"json"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.APIBase+"/file/get_info.php?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var body struct {
		Response struct {
			Result   string `json:"result"`
			Message  string `json:"message"`
			FileInfo struct {
				Filename string `json:"filename"`
				Size     string `json:"size"`
			} `json:"file_info"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("unexpected API answer: %w", err)
	}
	if body.Response.Result == "Error" {
		return nil, fmt.Errorf("file not found: %s", body.Response.Message)
	}
	size, err := strconv.ParseInt(body.Response.FileInfo.Size, 10, 64)
	if err != nil {
		size = -1
	}
	if body.Response.FileInfo.Filename == "" {
		return nil, fmt.Errorf("file not found")
	}
	return &plugin.Resolved{
		Name: body.Response.FileInfo.Filename,
		Size: size,
		URL:  h.Site + "/file/" + key + "/",
	}, nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	key := quickKey(source)
	if key == "" {
		return nil, fmt.Errorf("not a mediafire file link")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.Site+"/file/"+key+"/", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	link := extractDirectLink(string(page))
	if link == "" {
		return nil, fmt.Errorf("no download link on the page (file may be password protected or removed)")
	}
	out := *r
	out.URL = link
	return &out, nil
}

func extractDirectLink(page string) string {
	if m := kNO.FindStringSubmatch(page); m != nil {
		return m[1]
	}
	if btn := downloadBtn.FindString(page); btn != "" {
		if m := hrefAttr.FindStringSubmatch(btn); m != nil {
			return m[1]
		}
	}
	if m := scrambledURL.FindStringSubmatch(page); m != nil {
		if b, err := base64.StdEncoding.DecodeString(m[1]); err == nil && len(b) > 0 {
			return string(b)
		}
	}
	return ""
}
