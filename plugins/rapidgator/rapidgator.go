package rapidgator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"godownloader/plugin"
	"godownloader/transfer"
)

var filePath = regexp.MustCompile(`^/file/([a-zA-Z0-9]{6,40})(?:/|$)`)

const accountHost = "rapidgator.net"

type session struct {
	token string
	at    time.Time
}

type Hoster struct {
	API string
	Now func() time.Time

	mu       sync.Mutex
	sessions map[string]session
}

func New() *Hoster {
	return &Hoster{API: "https://rapidgator.net/api/v2/", Now: time.Now, sessions: map[string]session{}}
}

func (*Hoster) Name() string { return "rapidgator" }

func fileID(u *url.URL) string {
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "rapidgator.net", "rapidgator.asia", "rg.to":
		if m := filePath.FindStringSubmatch(u.Path); m != nil {
			return m[1]
		}
	}
	return ""
}

func (*Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && fileID(u) != ""
}

type reply struct {
	Response json.RawMessage `json:"response"`
	Status   int             `json:"response_status"`
	Details  string          `json:"response_details"`
}

func (h *Hoster) call(ctx context.Context, c *http.Client, endpoint string, q url.Values) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.API+endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r reply
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&r); err != nil {
		return nil, fmt.Errorf("unexpected answer from the Rapidgator API (HTTP %d)", resp.StatusCode)
	}
	status := r.Status
	if status == 0 {
		status = resp.StatusCode
	}
	switch status {
	case 200:
		return r.Response, nil
	case 401:
		return nil, errAuth{r.Details}
	case 404:
		return nil, errors.New("file not found")
	case 423:
		return nil, fmt.Errorf("%w: %s", plugin.ErrTemporary, orText(r.Details, "traffic limit reached"))
	case 503:
		return nil, fmt.Errorf("%w: %s", plugin.ErrTemporary, orText(r.Details, "download temporarily unavailable"))
	}
	return nil, fmt.Errorf("Rapidgator: %s (%d)", orText(r.Details, "error"), status)
}

type errAuth struct{ msg string }

func (e errAuth) Error() string {
	return "Rapidgator login failed: " + orText(e.msg, "session or login rejected")
}

func orText(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func (h *Hoster) token(ctx context.Context, c *http.Client, force bool) (string, string, error) {
	user, pass, ok := plugin.CredentialsFor(ctx, accountHost)
	if !ok || user == "" {
		return "", "", errors.New("add your Rapidgator premium account (host rapidgator.net) in the Account Manager; free downloads need a captcha and a wait and are not supported")
	}
	h.mu.Lock()
	if h.sessions == nil {
		h.sessions = map[string]session{}
	}
	s, have := h.sessions[user]
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	h.mu.Unlock()
	if have && !force && now().Sub(s.at) < 20*time.Minute {
		return s.token, user, nil
	}
	raw, err := h.call(ctx, c, "user/login", url.Values{"login": {user}, "password": {pass}})
	if err != nil {
		return "", "", err
	}
	var out struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Token == "" {
		return "", "", errors.New("Rapidgator did not return a session")
	}
	h.mu.Lock()
	h.sessions[user] = session{token: out.Token, at: now()}
	h.mu.Unlock()
	return out.Token, user, nil
}

func (h *Hoster) withSession(ctx context.Context, c *http.Client, endpoint string, id string) (json.RawMessage, error) {
	for attempt := 0; attempt < 2; attempt++ {
		tok, _, err := h.token(ctx, c, attempt > 0)
		if err != nil {
			return nil, err
		}
		raw, err := h.call(ctx, c, endpoint, url.Values{"token": {tok}, "file_id": {id}})
		var ae errAuth
		if errors.As(err, &ae) && attempt == 0 {
			continue
		}
		return raw, err
	}
	return nil, errors.New("Rapidgator rejected the session")
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	id := fileID(u)
	raw, err := h.withSession(ctx, c, "file/info", id)
	if err != nil {
		return nil, err
	}
	var info struct {
		File struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
			Hash string `json:"hash"`
		} `json:"file"`
	}
	if err := json.Unmarshal(raw, &info); err != nil || info.File.Name == "" {
		return nil, errors.New("Rapidgator returned no file information")
	}
	res := &plugin.Resolved{Name: plugin.Sanitize(info.File.Name), Size: info.File.Size}
	if h, ok := transfer.NormalizeHash("md5", info.File.Hash); ok {
		res.Hash = h
	}
	return res, nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	raw, err := h.withSession(ctx, c, "file/download", fileID(source))
	if err != nil {
		return nil, err
	}
	var out struct {
		URL string `json:"download_url"`
	}
	if json.Unmarshal(raw, &out) != nil || out.URL == "" {
		return nil, errors.New("Rapidgator returned no download address")
	}
	link := *r
	link.URL = strings.Replace(out.URL, "http://", "https://", 1)
	return &link, nil
}
