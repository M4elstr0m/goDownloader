package nitroflare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"godownloader/plugin"
	"godownloader/transfer"
)

var viewPath = regexp.MustCompile(`^/view/([A-Za-z0-9]{6,20})(?:/|$)`)

const accountHost = "nitroflare.com"

type Hoster struct{ API string }

func New() *Hoster { return &Hoster{API: "https://nitroflare.com/api/v2"} }

func (*Hoster) Name() string { return "nitroflare" }

func fileID(u *url.URL) string {
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "nitroflare.com", "nitroflare.net", "nitro.download":
		if m := viewPath.FindStringSubmatch(u.Path); m != nil {
			return m[1]
		}
	}
	return ""
}

func (*Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && fileID(u) != ""
}

func (h *Hoster) get(ctx context.Context, c *http.Client, endpoint string, q url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.API+"/"+endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var buf strings.Builder
	b := make([]byte, 32<<10)
	for buf.Len() < 1<<20 {
		n, err := resp.Body.Read(b)
		buf.Write(b[:n])
		if err != nil {
			break
		}
	}
	body := buf.String()
	if strings.Contains(body, "upgrading the site system") {
		return nil, fmt.Errorf("%w: Nitroflare is in maintenance mode", plugin.ErrTemporary)
	}
	var e struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Code    int    `json:"code"`
	}
	if json.Unmarshal([]byte(body), &e) == nil && e.Type == "error" {
		switch e.Code {
		case 1:
			return nil, errors.New("this file is only available with a Nitroflare premium key")
		case 4:
			return nil, errors.New("file not found")
		case 8:
			return nil, fmt.Errorf("Nitroflare login failed: %s", e.Message)
		case 12:
			return nil, fmt.Errorf("%w: Nitroflare asks for a captcha before the API can be used", plugin.ErrTemporary)
		}
		return nil, fmt.Errorf("Nitroflare: %s (%d)", e.Message, e.Code)
	}
	return []byte(body), nil
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	id := fileID(u)
	body, err := h.get(ctx, c, "getFileInfo", url.Values{"files": {id}})
	if err != nil {
		return nil, err
	}
	var out struct {
		Result struct {
			Files json.RawMessage `json:"files"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, errors.New("unexpected answer from Nitroflare")
	}
	var files map[string]struct {
		Status string          `json:"status"`
		Name   string          `json:"name"`
		Size   json.RawMessage `json:"size"`
		MD5    string          `json:"md5"`
	}
	if err := json.Unmarshal(out.Result.Files, &files); err != nil || files[id].Name == "" {
		return nil, errors.New("file not found")
	}
	f := files[id]
	if !strings.EqualFold(f.Status, "online") {
		return nil, errors.New("file not found")
	}
	size := int64(-1)
	if n, err := strconv.ParseInt(strings.Trim(string(f.Size), `"`), 10, 64); err == nil {
		size = n
	}
	res := &plugin.Resolved{Name: plugin.Sanitize(f.Name), Size: size}
	if hs, ok := transfer.NormalizeHash("md5", f.MD5); ok {
		res.Hash = hs
	}
	return res, nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	user, key, ok := plugin.CredentialsFor(ctx, accountHost)
	if !ok || key == "" {
		return nil, errors.New("add your Nitroflare premium key in the Account Manager (host nitroflare.com, your user name, the key in the password field); free downloads need a captcha and a wait and are not supported")
	}
	body, err := h.get(ctx, c, "getDownloadLink", url.Values{"user": {user}, "premiumKey": {key}, "file": {fileID(source)}})
	if err != nil {
		return nil, err
	}
	var out struct {
		Result struct {
			URL string `json:"url"`
		} `json:"result"`
	}
	if json.Unmarshal(body, &out) != nil || !strings.HasPrefix(out.Result.URL, "http") {
		return nil, fmt.Errorf("%w: Nitroflare returned no download address", plugin.ErrTemporary)
	}
	link := *r
	link.URL = out.Result.URL
	return &link, nil
}
