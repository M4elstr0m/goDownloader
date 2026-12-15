package plugin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"godownloader/transfer"
)

var (
	ErrNoHoster  = errors.New("no plugin matches this url")
	ErrTemporary = errors.New("temporarily unavailable")
	ErrIPBlocked = fmt.Errorf("%w: the site limits this IP address", ErrTemporary)
)

type Resolved struct {
	Source string
	Name   string
	Size   int64
	URL    string
	Header http.Header
	Hash   string
	Kind   string
	Group  string
	Height int

	Disabled bool
}

type Expansion struct {
	Package  string
	Items    []*Resolved
	Links    []string
	Optional []string
	Hosted   []string
}

type Expander interface {
	Expand(ctx context.Context, c *http.Client, u *url.URL) (*Expansion, error)
}

type Downloader interface {
	Download(ctx context.Context, c *http.Client, r *Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error
}

type Linker interface {
	Link(ctx context.Context, c *http.Client, source *url.URL, r *Resolved) (*Resolved, error)
}

type Hoster interface {
	Name() string
	Matches(u *url.URL) bool
	Resolve(ctx context.Context, c *http.Client, u *url.URL) (*Resolved, error)
}

type Info struct {
	Name      string `json:"name"`
	Expands   bool   `json:"expands"`
	Links     bool   `json:"links"`
	Downloads bool   `json:"downloads"`
	Fallback  bool   `json:"fallback"`
}

type Registry struct {
	disabled map[string]bool
	mu       sync.RWMutex
	specific []Hoster
	fallback Hoster
}

func (r *Registry) SetDisabled(names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.disabled = map[string]bool{}
	for _, n := range names {
		r.disabled[n] = true
	}
}

func (r *Registry) List() []Info {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Info
	add := func(h Hoster, fb bool) {
		_, ex := h.(Expander)
		_, ln := h.(Linker)
		_, dl := h.(Downloader)
		out = append(out, Info{Name: h.Name(), Expands: ex, Links: ln, Downloads: dl, Fallback: fb})
	}
	for _, h := range r.specific {
		add(h, false)
	}
	if r.fallback != nil {
		add(r.fallback, true)
	}
	return out
}

func (r *Registry) Register(h Hoster) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.specific = append(r.specific, h)
}

func (r *Registry) SetFallback(h Hoster) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fallback = h
}

func (r *Registry) ByName(name string) Hoster {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, h := range r.specific {
		if h.Name() == name {
			return h
		}
	}
	if r.fallback != nil && r.fallback.Name() == name {
		return r.fallback
	}
	return nil
}

func (r *Registry) FindSpecific(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, h := range r.specific {
		if !r.disabled[h.Name()] && h.Matches(u) {
			return true
		}
	}
	return false
}

func (r *Registry) Find(rawURL string) (Hoster, *url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, h := range r.specific {
		if !r.disabled[h.Name()] && h.Matches(u) {
			return h, u, nil
		}
	}
	if r.fallback != nil && r.fallback.Matches(u) {
		return r.fallback, u, nil
	}
	return nil, u, ErrNoHoster
}

type CredentialSource interface {
	Credentials(host string) (user, password string, ok bool)
}

type credKey struct{}

func WithCredentials(ctx context.Context, src CredentialSource) context.Context {
	if src == nil {
		return ctx
	}
	return context.WithValue(ctx, credKey{}, src)
}

func CredentialsFor(ctx context.Context, host string) (string, string, bool) {
	src, _ := ctx.Value(credKey{}).(CredentialSource)
	if src == nil {
		return "", "", false
	}
	return src.Credentials(host)
}
