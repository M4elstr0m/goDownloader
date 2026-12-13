package gofile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"godownloader/plugin"
)

const (
	userAgent    = "godownloader<->Gofile"
	tokenTTL     = 30 * time.Minute
	wtBlock      = 14400
	wtSalt       = "9844d94d963d30"
	maxFolderDep = 3
)

var folderPath = regexp.MustCompile(`^/d/([A-Za-z0-9]+)/?$`)

type Hoster struct {
	Hosts []string
	API   string
	Site  string
	Now   func() time.Time

	mu      sync.Mutex
	token   string
	tokenAt time.Time
}

func New() *Hoster {
	return &Hoster{Hosts: []string{"gofile.io"}, API: "https://api.gofile.io", Site: "https://gofile.io"}
}

func (h *Hoster) Name() string { return "gofile" }

func (h *Hoster) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func folderID(u *url.URL) string {
	if m := folderPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	if u.Path == "/" || u.Path == "" {
		if c := u.Query().Get("c"); regexp.MustCompile(`^[A-Za-z0-9]+$`).MatchString(c) {
			return c
		}
	}
	return ""
}

func (h *Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	for _, host := range h.Hosts {
		if u.Hostname() == host {
			return folderID(u) != ""
		}
	}
	return false
}

func websiteToken(token string, at time.Time) string {
	payload := fmt.Sprintf("%s::%s::%s::%d::%s", userAgent, "", token, at.Unix()/wtBlock, wtSalt)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func (h *Hoster) guestToken(ctx context.Context, c *http.Client) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.token != "" && h.now().Sub(h.tokenAt) < tokenTTL {
		return h.token, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.API+"/accounts", bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", err
	}
	h.decorate(req)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var body struct {
		Status string `json:"status"`
		Data   struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("unexpected API answer: %w", err)
	}
	if body.Status != "ok" || body.Data.Token == "" {
		return "", fmt.Errorf("could not get a guest token (%s)", body.Status)
	}
	h.token, h.tokenAt = body.Data.Token, h.now()
	return h.token, nil
}

func (h *Hoster) decorate(req *http.Request) {
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Origin", h.Site)
	req.Header.Set("Referer", h.Site)
}

type entry struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Name     string           `json:"name"`
	Code     string           `json:"code"`
	Size     int64            `json:"size"`
	Link     string           `json:"link"`
	Direct   string           `json:"directLink"`
	Children map[string]entry `json:"children"`
	CanAcces *bool            `json:"canAccess"`
	Password string           `json:"passwordStatus"`
}

var (
	ErrPassword = errors.New("this folder is password protected")
	ErrPrivate  = errors.New("private folder, access denied")
)

func (h *Hoster) contents(ctx context.Context, c *http.Client, id, token string) (*entry, error) {
	q := url.Values{"contentId": {id}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.API+"/contents/"+id+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	h.decorate(req)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Website-Token", websiteToken(token, h.now()))
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var body struct {
		Status string `json:"status"`
		Data   entry  `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("unexpected API answer: %w", err)
	}
	if body.Data.Password == "passwordRequired" || body.Data.Password == "passwordWrong" {
		return nil, ErrPassword
	}
	if body.Status != "ok" {
		if body.Status == "error-notPremium" {
			return nil, errors.New("a premium account is required for this link")
		}
		return nil, errors.New("folder not found")
	}
	if body.Data.CanAcces != nil && !*body.Data.CanAcces {
		return nil, ErrPrivate
	}
	return &body.Data, nil
}

type file struct {
	entry
	folder string
	path   string
}

func (h *Hoster) collect(ctx context.Context, c *http.Client, id, token string, depth int, path string, out *[]file) (string, error) {
	e, err := h.contents(ctx, c, id, token)
	if err != nil {
		return "", err
	}
	if e.Type == "file" {
		*out = append(*out, file{entry: *e, folder: id, path: path})
		return id, nil
	}
	ids := make([]string, 0, len(e.Children))
	for k := range e.Children {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	for _, wantType := range []string{"file", "folder"} {
		for _, k := range ids {
			child := e.Children[k]
			if child.ID == "" {
				child.ID = k
			}
			if child.Type != wantType {
				continue
			}
			if wantType == "file" {
				*out = append(*out, file{entry: child, folder: id, path: path})
			} else if depth < maxFolderDep && child.Code != "" {
				if _, err := h.collect(ctx, c, child.Code, token, depth+1, path+child.Name+"/", out); err != nil {
					return "", err
				}
			}
		}
	}
	name := e.Name
	if name == "" {
		name = id
	}
	return name, nil
}

func (h *Hoster) resolved(f file, token string) *plugin.Resolved {
	link := f.Link
	if link == "" {
		link = f.Direct
	}
	header := http.Header{}
	header.Set("Cookie", "accountToken="+token)
	header.Set("Referer", h.Site+"/")
	header.Set("User-Agent", userAgent)
	return &plugin.Resolved{
		Source: fmt.Sprintf("%s/?c=%s#file=%s", h.Site, f.folder, f.ID),
		Name:   f.Name,
		Size:   f.Size,
		URL:    link,
		Header: header,
	}
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return nil, errors.New("gofile links are expanded, not resolved")
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	id := folderID(u)
	if id == "" {
		return nil, nil
	}
	token, err := h.guestToken(ctx, c)
	if err != nil {
		return nil, err
	}
	var files []file
	name, err := h.collect(ctx, c, id, token, 0, "", &files)
	if err != nil {
		return nil, err
	}
	if want := strings.TrimPrefix(u.Fragment, "file="); u.Fragment != "" && strings.HasPrefix(u.Fragment, "file=") {
		var one []file
		for _, f := range files {
			if f.ID == want {
				one = append(one, f)
			}
		}
		files = one
	}
	if len(files) == 0 {
		return nil, errors.New("this folder is empty")
	}
	exp := &plugin.Expansion{Package: name}
	for _, f := range files {
		r := h.resolved(f, token)
		if f.path != "" {
			r.Name = f.Name
		}
		exp.Items = append(exp.Items, r)
	}
	return exp, nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	if !strings.HasPrefix(source.Fragment, "file=") {
		return r, nil
	}
	token, err := h.guestToken(ctx, c)
	if err != nil {
		return nil, err
	}
	want := strings.TrimPrefix(source.Fragment, "file=")
	e, err := h.contents(ctx, c, folderID(source), token)
	if err != nil {
		return nil, err
	}
	var f *entry
	if e.Type == "file" {
		f = e
	} else if child, ok := e.Children[want]; ok {
		f = &child
	}
	if f == nil {
		return nil, errors.New("file not found in its folder any more")
	}
	if f.ID == "" {
		f.ID = want
	}
	fresh := h.resolved(file{entry: *f, folder: folderID(source)}, token)
	out := *r
	out.URL, out.Header = fresh.URL, fresh.Header
	return &out, nil
}
