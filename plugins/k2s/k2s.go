package k2s

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"godownloader/plugin"
	"godownloader/transfer"
)

// The Keep2Share family shares one API: keep2share, k2s, fileboom, tezfiles and publish2.
var domains = []string{"keep2share.cc", "keep2share.com", "k2s.cc", "fboom.me", "fileboom.me", "tezfiles.com", "publish2.me"}

var filePath = regexp.MustCompile(`^/(?:file|f)/([a-z0-9]{6,20})(?:/|$)`)

type session struct {
	token string
	at    time.Time
}

type Hoster struct {
	APIBase func(host string) string

	mu       sync.Mutex
	sessions map[string]session
}

func New() *Hoster {
	return &Hoster{APIBase: func(host string) string { return "https://" + host + "/api/v2" }, sessions: map[string]session{}}
}

func (*Hoster) Name() string { return "k2s" }

func baseHost(u *url.URL) string {
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, d := range domains {
		if h == d {
			return d
		}
	}
	return ""
}

func fileID(u *url.URL) string {
	if baseHost(u) == "" {
		return ""
	}
	if m := filePath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

func (*Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && fileID(u) != ""
}

type apiError struct {
	Code    int
	Message string
}

func (e apiError) Error() string { return fmt.Sprintf("%s (%d)", e.Message, e.Code) }

func (h *Hoster) post(ctx context.Context, c *http.Client, host, endpoint string, body map[string]any) (map[string]json.RawMessage, error) {
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.APIBase(host)+"/"+endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("unexpected answer from %s (HTTP %d)", host, resp.StatusCode)
	}
	var status string
	json.Unmarshal(m["status"], &status)
	if status == "error" || resp.StatusCode >= 400 {
		var code int
		var msg string
		json.Unmarshal(m["code"], &code)
		json.Unmarshal(m["message"], &msg)
		if code == 0 {
			code = resp.StatusCode
		}
		return nil, apiError{code, msg}
	}
	return m, nil
}

func friendly(host string, err error) error {
	var ae apiError
	if !errors.As(err, &ae) {
		return err
	}
	switch ae.Code {
	case 403, 406:
		return fmt.Errorf("%s: login refused (%s). It may ask for a captcha; sign in once on the website, then try again", host, ae.Message)
	case 404:
		return errors.New("file not found")
	case 429, 503:
		return fmt.Errorf("%w: %s", plugin.ErrTemporary, ae.Message)
	}
	return fmt.Errorf("%s: %s", host, ae)
}

func (h *Hoster) token(ctx context.Context, c *http.Client, host string, force bool) (string, error) {
	user, pass, ok := plugin.CredentialsFor(ctx, host)
	if !ok || user == "" {
		return "", fmt.Errorf("add your %s premium account in the Account Manager (host %s); free downloads need captchas and waits and are not supported", host, host)
	}
	key := host + "|" + user
	h.mu.Lock()
	if h.sessions == nil {
		h.sessions = map[string]session{}
	}
	s, have := h.sessions[key]
	h.mu.Unlock()
	if have && !force && time.Since(s.at) < 30*time.Minute {
		return s.token, nil
	}
	m, err := h.post(ctx, c, host, "login", map[string]any{"username": user, "password": pass})
	if err != nil {
		return "", friendly(host, err)
	}
	var tok string
	json.Unmarshal(m["auth_token"], &tok)
	if tok == "" {
		return "", errors.New("the service returned no session")
	}
	h.mu.Lock()
	h.sessions[key] = session{tok, time.Now()}
	h.mu.Unlock()
	return tok, nil
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	host, id := baseHost(u), fileID(u)
	m, err := h.post(ctx, c, host, "getfilesinfo", map[string]any{"ids": []string{id}, "extended_info": true})
	if err != nil {
		return nil, friendly(host, err)
	}
	var files []struct {
		ID        string          `json:"id"`
		Requested string          `json:"requested_id"`
		Name      string          `json:"name"`
		Size      json.RawMessage `json:"size"`
		MD5       string          `json:"md5"`
		Available *bool           `json:"is_available"`
		IsFolder  bool            `json:"is_folder"`
	}
	if err := json.Unmarshal(m["files"], &files); err != nil {
		return nil, errors.New("unexpected file information")
	}
	for _, f := range files {
		if f.ID != id && f.Requested != id {
			continue
		}
		if f.IsFolder || (f.Available != nil && !*f.Available) || f.Name == "" {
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
	return nil, errors.New("file not found")
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	host, id := baseHost(source), fileID(source)
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := h.token(ctx, c, host, attempt > 0)
		if err != nil {
			return nil, err
		}
		m, err := h.post(ctx, c, host, "geturl", map[string]any{"file_id": id, "auth_token": tok})
		var ae apiError
		if errors.As(err, &ae) && ae.Code == 401 && attempt == 0 {
			continue
		}
		if err != nil {
			return nil, friendly(host, err)
		}
		var dl string
		json.Unmarshal(m["url"], &dl)
		if dl == "" {
			return nil, errors.New("this account cannot download the file without a captcha (premium needed), or the service returned no address")
		}
		link := *r
		link.URL = dl
		return &link, nil
	}
	return nil, errors.New("the session was rejected")
}
