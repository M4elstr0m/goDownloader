package recipe

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"godownloader/plugin"
)

//go:embed recipes.json
var recipesJSON []byte

//go:embed hosts/*.txt
var hostFiles embed.FS

const maxBody = 4 << 20

var ErrOffline = errors.New("file or link is offline")
var ErrDefect = errors.New("the site changed, pattern not found")

type Step struct {
	Op       string            `json:"op"`
	URL      string            `json:"url,omitempty"`
	Form     map[string]string `json:"form,omitempty"`
	Header   map[string]string `json:"header,omitempty"`
	NoFollow bool              `json:"noFollow,omitempty"`
	Re       string            `json:"re,omitempty"`
	In       string            `json:"in,omitempty"`
	Var      string            `json:"var,omitempty"`
	All      bool              `json:"all,omitempty"`
	Optional bool              `json:"optional,omitempty"`
	Decode   string            `json:"decode,omitempty"`
	Value    string            `json:"value,omitempty"`
	If       string            `json:"if,omitempty"`
	Path     string            `json:"path,omitempty"`
	Name     string            `json:"name,omitempty"`
	Skip     string            `json:"skip,omitempty"`
	Alt      []string          `json:"alt,omitempty"`
	Steps    []Step            `json:"steps,omitempty"`
	Body     string            `json:"body,omitempty"`
	Max      int               `json:"max,omitempty"`
	Size     int               `json:"size,omitempty"`
}

type Test struct {
	Pages   map[string]string `json:"pages"`
	URL     string            `json:"url"`
	Links   []string          `json:"links,omitempty"`
	File    string            `json:"file,omitempty"`
	Name    string            `json:"name,omitempty"`
	Offline bool              `json:"offline,omitempty"`
}

type Recipe struct {
	Name      string   `json:"name"`
	Class     string   `json:"class,omitempty"`
	Kind      string   `json:"kind,omitempty"`
	Hosts     []string `json:"hosts"`
	HostsFile string   `json:"hostsFile,omitempty"`
	Match     string   `json:"match,omitempty"`
	Steps     []Step   `json:"steps"`
	Test      *Test    `json:"test,omitempty"`

	match *regexp.Regexp
	steps []compiled
}

type compiled struct {
	Step
	sub  []compiled
	re   *regexp.Regexp
	alts []*regexp.Regexp
	skip *regexp.Regexp
}

type Hoster struct {
	Recipes []*Recipe

	indexOnce sync.Once
	index     map[string][]*Recipe
}

func Load() ([]*Recipe, error) {
	var rs []*Recipe
	if err := json.Unmarshal(recipesJSON, &rs); err != nil {
		return nil, err
	}
	for _, r := range rs {
		if err := r.compile(); err != nil {
			return nil, fmt.Errorf("%s: %w", r.Name, err)
		}
	}
	return rs, nil
}

func New() *Hoster {
	rs, err := Load()
	if err != nil {
		panic(err)
	}
	return &Hoster{Recipes: rs}
}

func pat(s string) (*regexp.Regexp, error) { return regexp.Compile("(?is)" + s) }

func (r *Recipe) compile() error {
	if r.HostsFile != "" {
		b, err := hostFiles.ReadFile("hosts/" + r.HostsFile)
		if err != nil {
			return err
		}
		for _, h := range strings.Fields(string(b)) {
			r.Hosts = append(r.Hosts, strings.ToLower(h))
		}
	}
	if r.Name == "" || len(r.Hosts) == 0 {
		return errors.New("name and hosts are required")
	}
	if r.Match != "" {
		m, err := pat(r.Match)
		if err != nil {
			return err
		}
		r.match = m
	}
	steps, err := compileSteps(r.Steps)
	if err != nil {
		return err
	}
	r.steps = steps
	return nil
}

func compileSteps(steps []Step) ([]compiled, error) {
	var out []compiled
	for i, s := range steps {
		c := compiled{Step: s}
		switch s.Op {
		case "get", "post", "offline", "set", "link", "file", "package", "json", "httplinks", "replace", "loop":
		case "re":
			if s.Re == "" || s.Var == "" {
				return nil, fmt.Errorf("step %d: re needs re and var", i)
			}
		default:
			return nil, fmt.Errorf("step %d: unknown op %q", i, s.Op)
		}
		if s.If != "" {
			for _, pre := range []string{"body!~", "body~", "final~"} {
				if strings.HasPrefix(s.If, pre) {
					if _, err := pat(s.If[len(pre):]); err != nil {
						return nil, fmt.Errorf("step %d condition: %w", i, err)
					}
				}
			}
		}
		if s.Re != "" {
			re, err := pat(s.Re)
			if err != nil {
				return nil, fmt.Errorf("step %d: %w", i, err)
			}
			c.re = re
		}
		for _, a := range s.Alt {
			re, err := pat(a)
			if err != nil {
				return nil, fmt.Errorf("step %d alt: %w", i, err)
			}
			c.alts = append(c.alts, re)
		}
		if s.Skip != "" {
			sk, err := pat(s.Skip)
			if err != nil {
				return nil, fmt.Errorf("step %d: %w", i, err)
			}
			c.skip = sk
		}
		if len(s.Steps) > 0 {
			sub, err := compileSteps(s.Steps)
			if err != nil {
				return nil, fmt.Errorf("step %d: %w", i, err)
			}
			c.sub = sub
		}
		out = append(out, c)
	}
	return out, nil
}

func (h *Hoster) Name() string { return "recipes" }

func hostMatches(host, domain string) bool {
	host = strings.ToLower(host)
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func (r *Recipe) matches(u *url.URL) bool {
	ok := false
	for _, d := range r.Hosts {
		if hostMatches(u.Hostname(), d) {
			ok = true
			break
		}
	}
	if !ok {
		return false
	}
	return r.match == nil || r.match.MatchString(u.String())
}

func (h *Hoster) find(u *url.URL) *Recipe {
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	h.indexOnce.Do(func() {
		h.index = map[string][]*Recipe{}
		for _, r := range h.Recipes {
			for _, d := range r.Hosts {
				h.index[d] = append(h.index[d], r)
			}
		}
	})
	host := strings.ToLower(u.Hostname())
	for strings.Contains(host, ".") {
		for _, r := range h.index[host] {
			if r.match == nil || r.match.MatchString(u.String()) {
				return r
			}
		}
		host = host[strings.IndexByte(host, '.')+1:]
	}
	return nil
}

func (h *Hoster) Matches(u *url.URL) bool { return h.find(u) != nil }

func (h *Hoster) Resolve(context.Context, *http.Client, *url.URL) (*plugin.Resolved, error) {
	return nil, errors.New("recipe links are expanded, not resolved")
}

type state struct {
	vars   map[string]string
	lists  map[string][]string
	cur    *url.URL
	out    plugin.Expansion
	client *http.Client
	seen   map[string]bool
}

func (s *state) tmpl(t string) string {
	return varRef.ReplaceAllStringFunc(t, func(m string) string {
		name := m[1 : len(m)-1]
		if strings.HasPrefix(name, "enc:") {
			return url.QueryEscape(s.vars[name[4:]])
		}
		return s.vars[name]
	})
}

var varRef = regexp.MustCompile(`\{[A-Za-z0-9_:]+\}`)

func decode(v, mode string) string {
	switch mode {
	case "html":
		return html.UnescapeString(v)
	case "js":
		v = strings.ReplaceAll(v, `\/`, "/")
		if u, err := strconv.Unquote(`"` + strings.ReplaceAll(v, `"`, `\"`) + `"`); err == nil {
			return u
		}
		return v
	case "url":
		if u, err := url.QueryUnescape(v); err == nil {
			return u
		}
	}
	return v
}

func (s *state) fetch(ctx context.Context, st compiled, post bool) error {
	target := s.tmpl(st.URL)
	if s.cur != nil {
		ref, err := s.cur.Parse(target)
		if err != nil {
			return err
		}
		target = ref.String()
	}
	var body io.Reader
	if post && st.Body != "" {
		body = strings.NewReader(s.tmpl(st.Body))
	} else if post {
		f := url.Values{}
		for k, v := range st.Form {
			f.Set(k, s.tmpl(v))
		}
		body = strings.NewReader(f.Encode())
	}
	method := http.MethodGet
	if post {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	if post && st.Body != "" {
		req.Header.Set("Content-Type", "application/json")
	} else if post {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if s.cur != nil {
		req.Header.Set("Referer", s.cur.String())
	}
	for k, v := range st.Header {
		req.Header.Set(k, s.tmpl(v))
	}
	c := s.client
	if st.NoFollow {
		cc := *c
		cc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		c = &cc
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return err
	}
	s.vars["body"] = string(data)
	s.vars["status"] = strconv.Itoa(resp.StatusCode)
	s.vars["location"] = ""
	if loc := resp.Header.Get("Location"); loc != "" {
		if abs, err := resp.Request.URL.Parse(loc); err == nil {
			s.vars["location"] = abs.String()
		}
	}
	s.cur = resp.Request.URL
	s.vars["final"] = s.cur.String()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("%w: http %d", plugin.ErrTemporary, resp.StatusCode)
	}
	return nil
}

func (s *state) cond(c string) bool {
	switch {
	case strings.HasPrefix(c, "status="):
		return s.vars["status"] == c[7:]
	case strings.HasPrefix(c, "status>="):
		n, _ := strconv.Atoi(c[8:])
		st, _ := strconv.Atoi(s.vars["status"])
		return st >= n
	case strings.HasPrefix(c, "body!~"):
		re, err := pat(s.tmpl(c[6:]))
		return err == nil && !re.MatchString(s.vars["body"])
	case strings.HasPrefix(c, "body~"):
		re, err := pat(s.tmpl(c[5:]))
		return err == nil && re.MatchString(s.vars["body"])
	case strings.HasPrefix(c, "final~"):
		re, err := pat(s.tmpl(c[6:]))
		return err == nil && re.MatchString(s.vars["final"])
	case c == "hasloc":
		return s.vars["location"] != ""
	case c == "noloc":
		return s.vars["location"] == ""
	case strings.HasPrefix(c, "has:"):
		return s.vars[c[4:]] != "" || len(s.lists[c[4:]]) > 0
	case strings.HasPrefix(c, "empty:"):
		return s.vars[c[6:]] == "" && len(s.lists[c[6:]]) == 0
	}
	return false
}

func (r *Recipe) run(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	jar, _ := cookiejar.New(nil)
	cc := *c
	if cc.Jar == nil {
		cc.Jar = jar
	}
	s := &state{vars: map[string]string{}, lists: map[string][]string{}, client: &cc, seen: map[string]bool{}}
	s.vars["url"] = u.String()
	s.vars["host"] = u.Host
	s.vars["path"] = u.Path
	s.vars["origin"] = u.Scheme + "://" + u.Host
	if r.match != nil {
		if m := r.match.FindStringSubmatch(u.String()); m != nil {
			for i := 1; i < len(m); i++ {
				s.vars["id"+strconv.Itoa(i)] = m[i]
			}
			s.vars["id"] = s.vars["id1"]
		}
	}
	if err := r.exec(ctx, s, r.steps, u); err != nil {
		return nil, err
	}
	if len(s.out.Links) == 0 && len(s.out.Items) == 0 {
		return nil, fmt.Errorf("%w: nothing found", ErrDefect)
	}
	out := s.out
	return &out, nil
}

func refererHeader(u *url.URL) http.Header {
	return http.Header{"Referer": {u.String()}}
}

func (s *state) absolute(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if s.cur != nil {
		if ref, err := s.cur.Parse(v); err == nil {
			v = ref.String()
		}
	}
	if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
		return ""
	}
	return v
}

func jsonPath(doc any, parts []string) []string {
	if len(parts) == 0 || (len(parts) == 1 && parts[0] == "") {
		switch v := doc.(type) {
		case string:
			return []string{v}
		case float64:
			return []string{strconv.FormatFloat(v, 'f', -1, 64)}
		case bool:
			return []string{strconv.FormatBool(v)}
		}
		return nil
	}
	head, rest := parts[0], parts[1:]
	switch v := doc.(type) {
	case map[string]any:
		if head == "*" {
			var out []string
			for _, x := range v {
				out = append(out, jsonPath(x, rest)...)
			}
			return out
		}
		if x, ok := v[head]; ok {
			return jsonPath(x, rest)
		}
	case []any:
		if head == "*" {
			var out []string
			for _, x := range v {
				out = append(out, jsonPath(x, rest)...)
			}
			return out
		}
		if i, err := strconv.Atoi(head); err == nil && i >= 0 && i < len(v) {
			return jsonPath(v[i], rest)
		}
	}
	return nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	r := h.find(u)
	if r == nil {
		return nil, nil
	}
	return r.run(ctx, c, u)
}

func (r *Recipe) Run(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	return r.run(ctx, c, u)
}

func nameFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "download"
	}
	p := u.Path
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	if p == "" {
		return "download"
	}
	if d, err := url.PathUnescape(p); err == nil {
		p = d
	}
	return p
}

func firstGroup(m []string) string {
	for _, g := range m[1:] {
		if g != "" {
			return g
		}
	}
	return m[0]
}

var (
	httpLink = regexp.MustCompile(`https?://[^\s"'<>\\]+`)
	hrefAttr = regexp.MustCompile(`(?i)href\s*=\s*["']([^"']+)["']`)
)

func (r *Recipe) exec(ctx context.Context, s *state, steps []compiled, u *url.URL) error {
	for i, st := range steps {
		switch st.Op {
		case "get", "post":
			if st.If != "" && !s.cond(st.If) {
				continue
			}
			if err := s.fetch(ctx, st, st.Op == "post"); err != nil {
				return err
			}
		case "offline":
			if s.cond(st.If) {
				return ErrOffline
			}
		case "set":
			if st.If != "" && !s.cond(st.If) {
				continue
			}
			s.vars[st.Var] = decode(s.tmpl(st.Value), st.Decode)
		case "re":
			in := s.vars["body"]
			if st.In != "" {
				in = s.vars[st.In]
			}
			if st.All {
				var vals []string
				for _, m := range st.re.FindAllStringSubmatch(in, -1) {
					vals = append(vals, decode(firstGroup(m), st.Decode))
				}
				if len(vals) == 0 && !st.Optional {
					return fmt.Errorf("%w (step %d %s)", ErrDefect, i, st.Var)
				}
				s.lists[st.Var] = vals
				continue
			}
			m := st.re.FindStringSubmatch(in)
			for _, a := range st.alts {
				if m != nil {
					break
				}
				m = a.FindStringSubmatch(in)
			}
			if m == nil {
				if st.Optional {
					s.vars[st.Var] = ""
					continue
				}
				return fmt.Errorf("%w (step %d %s)", ErrDefect, i, st.Var)
			}
			s.vars[st.Var] = decode(firstGroup(m), st.Decode)
		case "json":
			in := s.vars["body"]
			if st.In != "" {
				in = s.vars[st.In]
			}
			var doc any
			if err := json.Unmarshal([]byte(in), &doc); err != nil {
				return fmt.Errorf("%w: not json", ErrDefect)
			}
			vals := jsonPath(doc, strings.Split(st.Path, "."))
			for _, alt := range st.Alt {
				if len(vals) > 0 {
					break
				}
				vals = jsonPath(doc, strings.Split(alt, "."))
			}
			if st.All {
				s.lists[st.Var] = vals
				if len(vals) == 0 && !st.Optional {
					return fmt.Errorf("%w (step %d %s)", ErrDefect, i, st.Var)
				}
				continue
			}
			if len(vals) == 0 {
				if st.Optional {
					s.vars[st.Var] = ""
					continue
				}
				return fmt.Errorf("%w (step %d %s)", ErrDefect, i, st.Var)
			}
			s.vars[st.Var] = vals[0]
		case "httplinks":
			in := s.vars["body"]
			if st.In != "" {
				in = s.vars[st.In]
			}
			var vals []string
			for _, m := range httpLink.FindAllString(in, -1) {
				m = html.UnescapeString(strings.TrimRight(m, ".,;)"))
				if st.skip != nil && st.skip.MatchString(m) {
					continue
				}
				vals = append(vals, m)
			}
			for _, m := range hrefAttr.FindAllStringSubmatch(in, -1) {
				if strings.HasPrefix(m[1], "/") && !strings.HasPrefix(m[1], "//") {
					if abs := s.absolute(html.UnescapeString(m[1])); abs != "" && (st.skip == nil || !st.skip.MatchString(abs)) {
						vals = append(vals, abs)
					}
				}
			}
			if len(vals) == 0 && !st.Optional {
				return fmt.Errorf("%w (step %d %s)", ErrDefect, i, st.Var)
			}
			s.lists[st.Var] = vals
		case "replace":
			if list, ok := s.lists[st.In]; ok && st.In != "" {
				out := make([]string, len(list))
				for i, v := range list {
					out[i] = st.re.ReplaceAllString(v, st.Value)
				}
				s.lists[st.Var] = out
				continue
			}
			src := s.vars[st.In]
			if st.In == "" {
				src = s.vars["body"]
			}
			s.vars[st.Var] = st.re.ReplaceAllString(src, st.Value)
		case "loop":
			max := st.Max
			if max <= 0 || max > 50 {
				max = 10
			}
			for page := 1; page <= max; page++ {
				s.vars["page"] = strconv.Itoa(page)
				s.vars["offset"] = strconv.Itoa((page - 1) * st.Size)
				before := len(s.out.Links) + len(s.out.Items)
				if err := r.exec(ctx, s, st.sub, u); err != nil {
					if page > 1 && errors.Is(err, ErrDefect) {
						break
					}
					return err
				}
				if len(s.out.Links)+len(s.out.Items) == before {
					break
				}
			}
		case "package":
			s.out.Package = strings.TrimSpace(s.tmpl(st.Value))
		case "link":
			if st.If != "" && !s.cond(st.If) {
				continue
			}
			vals := s.lists[st.Var]
			if st.Var != "" && len(vals) == 0 && s.vars[st.Var] != "" {
				vals = []string{s.vars[st.Var]}
			}
			if st.Var == "" {
				vals = []string{s.tmpl(st.Value)}
			}
			for _, v := range vals {
				if st.skip != nil && st.skip.MatchString(v) {
					continue
				}
				if st.URL != "" {
					saved := s.vars["_"]
					s.vars["_"] = v
					v = s.tmpl(st.URL)
					s.vars["_"] = saved
				}
				if abs := s.absolute(v); abs != "" && !s.seen[abs] {
					s.seen[abs] = true
					s.out.Links = append(s.out.Links, abs)
				}
			}
		case "file":
			if st.If != "" && !s.cond(st.If) {
				continue
			}
			if st.Var != "" {
				for _, v := range s.lists[st.Var] {
					if abs := s.absolute(v); abs != "" && !s.seen[abs] {
						s.seen[abs] = true
						s.out.Items = append(s.out.Items, &plugin.Resolved{Source: u.String(), Name: plugin.Sanitize(nameFromURL(abs)), URL: abs, Header: refererHeader(u)})
					}
				}
				continue
			}
			target := s.absolute(s.tmpl(st.URL))
			if target == "" {
				if st.Optional {
					continue
				}
				return fmt.Errorf("%w (step %d file)", ErrDefect, i)
			}
			name := strings.TrimSpace(s.tmpl(st.Name))
			if name == "" {
				name = nameFromURL(target)
			}
			s.out.Items = append(s.out.Items, &plugin.Resolved{Source: u.String(), Name: plugin.Sanitize(name), URL: target, Header: refererHeader(u)})
		}
	}
	return nil
}
