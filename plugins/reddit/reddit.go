package reddit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"godownloader/plugin"
)

const userAgent = "godownloader/0.1 (unofficial download manager)"

var (
	postPath  = regexp.MustCompile(`^/(?:r|user|u)/[^/]+/comments/([a-z0-9]{5,10})(?:/|$)|^/comments/([a-z0-9]{5,10})(?:/|$)`)
	shortPath = regexp.MustCompile(`^/([a-z0-9]{5,10})/?$`)
	audioRe   = regexp.MustCompile(`(?is)contentType="audio".*?<BaseURL>([^<]+)</BaseURL>`)
	imageExt  = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true}
)

type Hoster struct {
	AuthBase string
	APIBase  string

	mu     sync.Mutex
	token  string
	expiry time.Time
}

func New() *Hoster {
	return &Hoster{AuthBase: "https://www.reddit.com", APIBase: "https://oauth.reddit.com"}
}

func (*Hoster) Name() string { return "reddit" }

func postID(u *url.URL) string {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch host {
	case "reddit.com", "old.reddit.com", "new.reddit.com", "np.reddit.com", "m.reddit.com":
		if m := postPath.FindStringSubmatch(u.Path); m != nil {
			return m[1] + m[2]
		}
	case "redd.it":
		if m := shortPath.FindStringSubmatch(u.Path); m != nil {
			return m[1]
		}
	}
	return ""
}

func (*Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && postID(u) != ""
}

func (h *Hoster) accessToken(ctx context.Context, c *http.Client, clientID string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.token != "" && time.Now().Before(h.expiry) {
		return h.token, nil
	}
	dev := make([]byte, 15)
	rand.Read(dev)
	form := url.Values{"grant_type": {"https://oauth.reddit.com/grants/installed_client"}, "device_id": {hex.EncodeToString(dev)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.AuthBase+"/api/v1/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(clientID, "")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
		Error   string `json:"error"`
	}
	json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	if resp.StatusCode != http.StatusOK || out.Token == "" {
		return "", fmt.Errorf("Reddit refused the client id (%d %s)", resp.StatusCode, out.Error)
	}
	h.token = out.Token
	h.expiry = time.Now().Add(time.Duration(out.Expires-60) * time.Second)
	return h.token, nil
}

var errNoClient = errors.New("Reddit does not serve anonymous clients. Create a free \"installed app\" at reddit.com/prefs/apps and add its client id as the user name of a reddit.com entry in the Account Manager")

type post map[string]any

func (p post) str(k string) string { s, _ := p[k].(string); return s }
func (p post) obj(k string) post   { m, _ := p[k].(map[string]any); return post(m) }
func (p post) list(k string) []any { l, _ := p[k].([]any); return l }

func (h *Hoster) fetchPost(ctx context.Context, c *http.Client, id string) (post, error) {
	clientID, _, ok := plugin.CredentialsFor(ctx, "reddit.com")
	if !ok || clientID == "" {
		return nil, errNoClient
	}
	token, err := h.accessToken(ctx, c, clientID)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.APIBase+"/comments/"+id+"?raw_json=1&limit=1", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "bearer "+token)
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("the post is gone, private or in a private community (%d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reddit answered %d", resp.StatusCode)
	}
	var listing []struct {
		Data struct {
			Children []struct {
				Data post `json:"data"`
			} `json:"children"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&listing); err != nil || len(listing) == 0 || len(listing[0].Data.Children) == 0 {
		return nil, errors.New("reddit sent no post")
	}
	p := listing[0].Data.Children[0].Data
	if cp := p.list("crosspost_parent_list"); len(cp) > 0 {
		if parent, ok := cp[0].(map[string]any); ok {
			return post(parent), nil
		}
	}
	return p, nil
}

func extOf(raw, mime string) string {
	if u, err := url.Parse(raw); err == nil {
		if e := strings.ToLower(path.Ext(u.Path)); e != "" {
			return e
		}
	}
	switch mime {
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	return ".jpg"
}

func (h *Hoster) audioFor(ctx context.Context, c *http.Client, dash, fallback string) string {
	if dash == "" {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dash, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	m := audioRe.FindSubmatch(b)
	if m == nil {
		return ""
	}
	base, err := url.Parse(fallback)
	if err != nil {
		return ""
	}
	ref, err := base.Parse(string(m[1]))
	if err != nil {
		return ""
	}
	ref.RawQuery = ""
	return ref.String()
}

func (h *Hoster) items(ctx context.Context, c *http.Client, p post, source string) (*plugin.Expansion, error) {
	id := p.str("id")
	title := plugin.Sanitize(p.str("title"))
	if title == "" {
		title = "reddit " + id
	}
	if len([]rune(title)) > 90 {
		title = string([]rune(title)[:90])
	}
	exp := &plugin.Expansion{Package: plugin.Sanitize("r/" + p.str("subreddit") + " " + title)}
	if sub := p.str("subreddit"); sub == "" {
		exp.Package = title
	}

	if gd := p.obj("gallery_data"); gd != nil {
		meta := p.obj("media_metadata")
		for i, it := range gd.list("items") {
			m, _ := it.(map[string]any)
			mid, _ := m["media_id"].(string)
			info := post(post(meta).obj(mid))
			if info == nil || info.str("status") != "valid" {
				continue
			}
			ext := extOf("", info.str("m"))
			if raw := post(info.obj("s")).str("u"); raw != "" {
				ext = extOf(raw, info.str("m"))
			}
			link := "https://i.redd.it/" + mid + ext
			exp.Items = append(exp.Items, &plugin.Resolved{Source: link, Name: plugin.Sanitize(fmt.Sprintf("%s %02d [%s]%s", title, i+1, id, ext)), URL: link, Kind: plugin.KindImage})
		}
		if len(exp.Items) > 0 {
			return exp, nil
		}
	}

	if rv := p.obj("media").obj("reddit_video"); rv != nil && rv.str("fallback_url") != "" {
		video := strings.SplitN(rv.str("fallback_url"), "?", 2)[0]
		audio := h.audioFor(ctx, c, rv.str("dash_url"), video)
		if audio == "" {
			exp.Items = append(exp.Items, &plugin.Resolved{Source: video, Name: plugin.Sanitize(fmt.Sprintf("%s [%s].mp4", title, id)), URL: video, Kind: plugin.KindMuxed, Group: id})
			return exp, nil
		}
		exp.Items = append(exp.Items,
			&plugin.Resolved{Source: video, Name: plugin.Sanitize(fmt.Sprintf("%s [%s video only].mp4", title, id)), URL: video, Kind: plugin.KindVideo, Group: id},
			&plugin.Resolved{Source: audio, Name: plugin.Sanitize(fmt.Sprintf("%s [%s audio only].m4a", title, id)), URL: audio, Kind: plugin.KindAudio, Group: id},
		)
		return exp, nil
	}

	dest := p.str("url_overridden_by_dest")
	if dest == "" {
		dest = p.str("url")
	}
	if u, err := url.Parse(dest); err == nil && dest != "" {
		host := strings.ToLower(u.Hostname())
		switch {
		case host == "i.redd.it" || host == "preview.redd.it" || imageExt[strings.ToLower(path.Ext(u.Path))]:
			u.RawQuery = ""
			if host == "preview.redd.it" {
				u.Host = "i.redd.it"
			}
			exp.Items = append(exp.Items, &plugin.Resolved{Source: u.String(), Name: plugin.Sanitize(fmt.Sprintf("%s [%s]%s", title, id, extOf(u.String(), ""))), URL: u.String(), Kind: plugin.KindImage})
			return exp, nil
		case !strings.HasSuffix(host, "reddit.com") && host != "redd.it" && u.String() != source:
			exp.Optional = append(exp.Optional, u.String())
			return exp, nil
		}
	}
	return nil, errors.New("this post has no image, gallery or video to download")
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	exp, err := h.Expand(ctx, c, u)
	if err != nil {
		return nil, err
	}
	if len(exp.Items) == 0 {
		return nil, errors.New("this post links to another site, add that link instead")
	}
	return exp.Items[0], nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	p, err := h.fetchPost(ctx, c, postID(u))
	if err != nil {
		return nil, err
	}
	exp, err := h.items(ctx, c, p, u.String())
	if err != nil {
		return nil, err
	}
	return exp, nil
}
