package youtube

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
	"strings"
	"sync"

	"godownloader/plugin"
	"godownloader/transfer"
)

const apiUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_7_3) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"

var (
	idRe        = regexp.MustCompile(`^[\w-]{11}$`)
	pathIDRe    = regexp.MustCompile(`^/(?:shorts|embed|live|v)/([\w-]{11})`)
	playerJSRe  = regexp.MustCompile(`"(?:jsUrl|PLAYER_JS_URL)"\s*:\s*"([^"]+?/base\.js)"`)
	playerIDRe  = regexp.MustCompile(`/player/([^/]+)/`)
	stsRe       = regexp.MustCompile(`(?:signatureTimestamp|sts)\s*[:=]\s*"?(\d{5})`)
	visitorRe   = regexp.MustCompile(`"(?:visitor_data|VISITOR_DATA)"\s*(?:,\s*"value")?\s*:\s*"([^"]+)"`)
	playerRespR = regexp.MustCompile(`ytInitialPlayerResponse\s*=\s*\{`)
)

type Hoster struct {
	Base     string
	ImageCDN string
	Fallback plugin.Hoster

	mu      sync.Mutex
	players map[string]*player
}

func New() *Hoster {
	return &Hoster{Base: "https://www.youtube.com", ImageCDN: "https://i.ytimg.com", players: map[string]*player{}}
}

func (*Hoster) Name() string { return "youtube" }

func videoID(u *url.URL) string {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch {
	case host == "youtu.be":
		if id := strings.Trim(u.Path, "/"); idRe.MatchString(id) {
			return id
		}
	case host == "youtube.com" || host == "m.youtube.com" || host == "music.youtube.com" || host == "youtube-nocookie.com":
		if u.Path == "/watch" {
			if id := u.Query().Get("v"); idRe.MatchString(id) {
				return id
			}
		}
		if m := pathIDRe.FindStringSubmatch(u.Path); m != nil {
			return m[1]
		}
	}
	return ""
}

func (*Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && (videoID(u) != "" || playlistID(u) != "")
}

func get(ctx context.Context, c *http.Client, raw string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", req.URL.Host, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func (h *Hoster) playerFor(ctx context.Context, c *http.Client, page string) (*player, string, error) {
	m := playerJSRe.FindStringSubmatch(page)
	if m == nil {
		return nil, "", errors.New("the page names no player script")
	}
	rel := strings.ReplaceAll(m[1], `\/`, "/")
	base, _ := url.Parse(h.Base)
	ref, err := base.Parse(rel)
	if err != nil {
		return nil, "", err
	}
	key := ref.Path
	if id := playerIDRe.FindStringSubmatch(ref.Path); id != nil {
		key = id[1]
	}
	h.mu.Lock()
	p := h.players[key]
	h.mu.Unlock()
	if p == nil {
		src, err := get(ctx, c, ref.String(), 16<<20)
		if err != nil {
			return nil, "", err
		}
		p = newPlayer(string(src))
		h.mu.Lock()
		if h.players == nil {
			h.players = map[string]*player{}
		}
		if len(h.players) > 4 {
			h.players = map[string]*player{}
		}
		h.players[key] = p
		h.mu.Unlock()
	}
	sts := ""
	if s := stsRe.FindStringSubmatch(p.src); s != nil {
		sts = s[1]
	}
	return p, sts, nil
}

func embeddedJSON(page string, loc *regexp.Regexp) map[string]any {
	idx := loc.FindStringIndex(page)
	if idx == nil {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(page[idx[1]-1:]))
	var out map[string]any
	if dec.Decode(&out) != nil {
		return nil
	}
	return out
}

type response map[string]any

func (r response) str(path ...string) string {
	var cur any = map[string]any(r)
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = m[k]
	}
	s, _ := cur.(string)
	return s
}

func (r response) list(path ...string) []any {
	var cur any = map[string]any(r)
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[k]
	}
	l, _ := cur.([]any)
	return l
}

func (h *Hoster) apiResponse(ctx context.Context, c *http.Client, id, sts, visitor string) (response, error) {
	ctxPB := map[string]any{"html5Preferences": "HTML5_PREF_WANTS"}
	if sts != "" {
		ctxPB["signatureTimestamp"] = json.Number(sts)
	}
	body, _ := json.Marshal(map[string]any{
		"context": map[string]any{"client": map[string]any{
			"clientName": "VISIONOS", "clientVersion": "1.02", "deviceMake": "Apple", "deviceModel": "RealityDevice17,1",
			"userAgent": apiUserAgent, "osName": "visionOS", "osVersion": "26.5.23O471",
			"hl": "en", "timeZone": "UTC", "utcOffsetMinutes": 0,
		}},
		"videoId":         id,
		"playbackContext": map[string]any{"contentPlaybackContext": ctxPB},
		"contentCheckOk":  true,
		"racyCheckOk":     true,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.Base+"/youtubei/v1/player?prettyPrint=false", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", apiUserAgent)
	req.Header.Set("X-Youtube-Client-Name", "101")
	req.Header.Set("X-Youtube-Client-Version", "1.02")
	req.Header.Set("Origin", "https://www.youtube.com")
	if visitor != "" {
		req.Header.Set("X-Goog-Visitor-Id", visitor)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the player service answered %d", resp.StatusCode)
	}
	var out response
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func playability(r response) error {
	switch status := r.str("playabilityStatus", "status"); status {
	case "", "OK":
		return nil
	default:
		reason := r.str("playabilityStatus", "reason")
		if reason == "" {
			reason = r.str("playabilityStatus", "errorScreen", "playerErrorMessageRenderer", "reason", "simpleText")
		}
		if reason == "" {
			reason = status
		}
		return fmt.Errorf("YouTube says: %s", reason)
	}
}

func (h *Hoster) streams(ctx context.Context, c *http.Client, id string) (string, []plugin.Stream, error) {
	raw, err := get(ctx, c, h.Base+"/watch?v="+id+"&bpctr=9999999999&has_verified=1", 8<<20)
	if err != nil {
		return "", nil, err
	}
	page := string(raw)
	pl, sts, err := h.playerFor(ctx, c, page)
	if err != nil {
		return "", nil, err
	}
	visitor := ""
	if m := visitorRe.FindStringSubmatch(page); m != nil {
		visitor = m[1]
	}
	var chosen response
	var lastErr error
	if api, err := h.apiResponse(ctx, c, id, sts, visitor); err == nil {
		if e := playability(api); e != nil {
			lastErr = e
		} else if len(api.list("streamingData", "adaptiveFormats"))+len(api.list("streamingData", "formats")) > 0 {
			chosen = api
		}
	} else {
		lastErr = err
	}
	if chosen == nil {
		web := response(embeddedJSON(page, playerRespR))
		if web == nil {
			if lastErr != nil {
				return "", nil, lastErr
			}
			return "", nil, errors.New("the page has no player data")
		}
		if e := playability(web); e != nil {
			return "", nil, e
		}
		chosen = web
	}
	if chosen.str("videoDetails", "isLiveContent") == "true" || isLive(chosen) {
		return "", nil, errors.New("this is a live stream")
	}
	title := chosen.str("videoDetails", "title")
	if title == "" {
		title = id
	}
	var out []plugin.Stream
	hdr := http.Header{"User-Agent": []string{apiUserAgent}}
	for _, group := range []string{"formats", "adaptiveFormats"} {
		for _, f := range chosen.list("streamingData", group) {
			if s, ok := h.format(pl, f, group == "formats", hdr); ok {
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 {
		return "", nil, errors.New("no stream could be read (the video may be protected or the player changed)")
	}
	out = append(out, h.thumbnails(ctx, c, id)...)
	out = append(out, subtitles(chosen)...)
	return title, out, nil
}

func isLive(r response) bool {
	d, _ := r["videoDetails"].(map[string]any)
	b, _ := d["isLive"].(bool)
	return b
}

func num(m map[string]any, key string) int64 {
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case string:
		var n int64
		fmt.Sscan(v, &n)
		return n
	}
	return 0
}

func (h *Hoster) format(pl *player, raw any, muxed bool, hdr http.Header) (plugin.Stream, bool) {
	f, ok := raw.(map[string]any)
	if !ok {
		return plugin.Stream{}, false
	}
	if _, drm := f["drmFamilies"]; drm {
		return plugin.Stream{}, false
	}
	if t, _ := f["type"].(string); t == "FORMAT_STREAM_TYPE_OTF" {
		return plugin.Stream{}, false
	}
	link, _ := f["url"].(string)
	if link == "" {
		cipher, _ := f["signatureCipher"].(string)
		if cipher == "" {
			cipher, _ = f["cipher"].(string)
		}
		q, err := url.ParseQuery(cipher)
		if err != nil || q.Get("url") == "" {
			return plugin.Stream{}, false
		}
		link = q.Get("url")
		sig := q.Get("sig")
		if sig == "" {
			sig = q.Get("signature")
		}
		if sig == "" && q.Get("s") != "" {
			dec, err := pl.Signature(q.Get("s"))
			if err != nil {
				return plugin.Stream{}, false
			}
			sig = dec
		}
		if sig == "" {
			return plugin.Stream{}, false
		}
		param := q.Get("sp")
		if param == "" {
			param = "signature"
		}
		link += "&" + param + "=" + url.QueryEscape(sig)
	}
	if strings.Contains(link, "source=yt_live_broadcast") {
		return plugin.Stream{}, false
	}
	if u, err := url.Parse(link); err == nil {
		if n := u.Query().Get("n"); n != "" {
			if dec, err := pl.Throttle(n); err == nil {
				q := u.Query()
				q.Set("n", dec)
				u.RawQuery = q.Encode()
				link = u.String()
			}
		}
	}
	mime, _ := f["mimeType"].(string)
	kind, container, codec := classify(mime, muxed)
	if kind == "" {
		return plugin.Stream{}, false
	}
	bitrate := num(f, "averageBitrate")
	if bitrate == 0 {
		bitrate = num(f, "bitrate")
	}
	return plugin.Stream{
		ID: fmt.Sprint(num(f, "itag")), Kind: kind, Container: container, Codec: codec,
		Width: int(num(f, "width")), Height: int(num(f, "height")),
		Bitrate: bitrate, Size: num(f, "contentLength"), URL: link, Header: hdr,
	}, true
}

func classify(mime string, muxed bool) (kind, container, codec string) {
	main, params, _ := strings.Cut(mime, ";")
	typ, sub, _ := strings.Cut(strings.TrimSpace(main), "/")
	codecs := ""
	if _, after, ok := strings.Cut(params, `codecs="`); ok {
		codecs, _, _ = strings.Cut(after, `"`)
	}
	first, _, _ := strings.Cut(codecs, ",")
	codec, _, _ = strings.Cut(strings.TrimSpace(first), ".")
	switch typ {
	case "video":
		kind = plugin.KindVideo
		if muxed && strings.Contains(codecs, ",") {
			kind = plugin.KindMuxed
		}
		return kind, sub, codec
	case "audio":
		if sub == "mp4" {
			sub = "m4a"
		}
		return plugin.KindAudio, sub, codec
	}
	return "", "", ""
}

func (h *Hoster) thumbnails(ctx context.Context, c *http.Client, id string) []plugin.Stream {
	var out []plugin.Stream
	for _, t := range []struct {
		name string
		w, h int
	}{{"maxresdefault", 1280, 720}, {"hqdefault", 480, 360}} {
		link := fmt.Sprintf("%s/vi/%s/%s.jpg", h.ImageCDN, id, t.name)
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, link, nil)
		if err != nil {
			continue
		}
		resp, err := c.Do(req)
		if err != nil {
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			out = append(out, plugin.Stream{ID: t.name, Kind: plugin.KindImage, Container: "jpg", Width: t.w, Height: t.h, URL: link})
		}
	}
	return out
}

func subtitles(r response) []plugin.Stream {
	var out []plugin.Stream
	seen := map[string]bool{}
	for _, t := range r.list("captions", "playerCaptionsTracklistRenderer", "captionTracks") {
		m, _ := t.(map[string]any)
		base, _ := m["baseUrl"].(string)
		lang, _ := m["languageCode"].(string)
		if base == "" || lang == "" || seen[lang] {
			continue
		}
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		q := u.Query()
		q.Set("fmt", "vtt")
		u.RawQuery = q.Encode()
		seen[lang] = true
		out = append(out, plugin.Stream{ID: "sub-" + lang, Kind: plugin.KindSubtitle, Container: "vtt", Lang: lang, URL: u.String()})
	}
	return out
}

func (h *Hoster) expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	title, streams, err := h.streams(ctx, c, videoID(u))
	if err != nil {
		return nil, err
	}
	exp := plugin.BuildExpansion(title, streams)
	for _, it := range exp.Items {
		it.Group = videoID(u)
	}
	return exp, nil
}

func (h *Hoster) fallback(u *url.URL) plugin.Hoster {
	if h.Fallback != nil && h.Fallback.Matches(u) {
		return h.Fallback
	}
	return nil
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	if playlistID(u) != "" {
		return nil, errors.New("this is a playlist, add it as a list of videos")
	}
	exp, err := h.expand(ctx, c, u)
	if err != nil {
		if fb := h.fallback(u); fb != nil {
			return fb.Resolve(ctx, c, u)
		}
		return nil, err
	}
	for _, kind := range []string{plugin.KindMuxed, plugin.KindVideo} {
		for _, it := range exp.Items {
			if it.Kind == kind {
				it.Disabled = false
				return it, nil
			}
		}
	}
	return nil, errors.New("no video found")
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	if id := playlistID(u); id != "" {
		return h.expandPlaylist(ctx, c, id)
	}
	if !plugin.WantsAllStreams(ctx) {
		return nil, nil
	}
	exp, err := h.expand(ctx, c, u)
	if err != nil {
		if fb := h.fallback(u); fb != nil {
			if ex, ok := fb.(plugin.Expander); ok {
				return ex.Expand(ctx, c, u)
			}
		}
		return nil, err
	}
	return exp, nil
}

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	return transfer.Download(ctx, c, transfer.Request{URL: r.URL, Header: r.Header, Dest: dest, Chunks: 4, Limiter: limiter, OnProgress: progress})
}
