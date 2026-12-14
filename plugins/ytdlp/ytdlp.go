package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"godownloader/plugin"
	"godownloader/plugins/hls"
	"godownloader/transfer"
)

// Sites that need an extractor which changes often. goDownloader does not carry such code itself:
// when the user has installed yt-dlp, it is asked for the list of files and goDownloader downloads them.
var hosts = []string{"youtube.com", "youtu.be", "youtube-nocookie.com", "twitch.tv", "tiktok.com", "x.com", "twitter.com", "reddit.com", "bilibili.com", "instagram.com", "facebook.com", "vk.com", "rumble.com", "odysee.com"}

type Hoster struct {
	Run  func(ctx context.Context, pageURL string) ([]byte, error)
	Have func() bool
}

func New() *Hoster { return &Hoster{Run: runBinary, Have: haveBinary} }

func (*Hoster) Name() string { return "ytdlp" }

func haveBinary() bool {
	_, err := exec.LookPath("yt-dlp")
	return err == nil
}

func (h *Hoster) available() bool {
	if h.Have != nil {
		return h.Have()
	}
	return haveBinary()
}

func (h *Hoster) Matches(u *url.URL) bool {
	if (u.Scheme != "http" && u.Scheme != "https") || !h.available() {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, s := range hosts {
		if host == s || strings.HasSuffix(host, "."+s) {
			return true
		}
	}
	return false
}

func runBinary(ctx context.Context, pageURL string) ([]byte, error) {
	bin, err := exec.LookPath("yt-dlp")
	if err != nil {
		return nil, errors.New("yt-dlp is not installed")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--no-playlist", "--no-warnings", "--no-call-home", "--dump-single-json", "--", pageURL)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/local/bin", "HOME=" + os.Getenv("HOME"), "LANG=C.UTF-8"}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if len(msg) > 300 {
			msg = msg[len(msg)-300:]
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("yt-dlp: %s", msg)
	}
	if out.Len() > 16<<20 {
		return nil, errors.New("yt-dlp answer too large")
	}
	return out.Bytes(), nil
}

type format struct {
	ID       string            `json:"format_id"`
	Ext      string            `json:"ext"`
	VCodec   string            `json:"vcodec"`
	ACodec   string            `json:"acodec"`
	Width    int               `json:"width"`
	Height   int               `json:"height"`
	TBR      float64           `json:"tbr"`
	ABR      float64           `json:"abr"`
	Size     int64             `json:"filesize"`
	SizeA    float64           `json:"filesize_approx"`
	URL      string            `json:"url"`
	Protocol string            `json:"protocol"`
	Headers  map[string]string `json:"http_headers"`
}

type info struct {
	Title      string `json:"title"`
	ID         string `json:"id"`
	Formats    []format
	Thumbnails []struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"thumbnails"`
	Subtitles map[string][]struct {
		Ext string `json:"ext"`
		URL string `json:"url"`
	} `json:"subtitles"`
	IsLive bool `json:"is_live"`
}

func (i *info) UnmarshalJSON(b []byte) error {
	type plain info
	aux := struct {
		*plain
		Formats []format `json:"formats"`
	}{plain: (*plain)(i)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	i.Formats = aux.Formats
	return nil
}

func isHTTP(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http")
}

// Streams maps the answer of yt-dlp to streams goDownloader can fetch itself: plain https files and HLS playlists.
func Streams(raw []byte) (string, []plugin.Stream, error) {
	var in info
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", nil, fmt.Errorf("unexpected answer from yt-dlp: %w", err)
	}
	if in.IsLive {
		return "", nil, errors.New("this is a live stream")
	}
	title := in.Title
	if title == "" {
		title = in.ID
	}
	var out []plugin.Stream
	for _, f := range in.Formats {
		if !isHTTP(f.URL) || (f.Protocol != "https" && f.Protocol != "http" && f.Protocol != "m3u8_native" && f.Protocol != "m3u8") {
			continue
		}
		hasV, hasA := f.VCodec != "" && f.VCodec != "none", f.ACodec != "" && f.ACodec != "none"
		kind := plugin.KindMuxed
		switch {
		case hasV && !hasA:
			kind = plugin.KindVideo
		case hasA && !hasV:
			kind = plugin.KindAudio
		case !hasV && !hasA:
			continue
		}
		h := http.Header{}
		for k, v := range f.Headers {
			if !strings.EqualFold(k, "accept-encoding") {
				h.Set(k, v)
			}
		}
		size := f.Size
		if size == 0 {
			size = int64(f.SizeA)
		}
		bitrate := int64(f.TBR * 1000)
		if kind == plugin.KindAudio && f.ABR > 0 {
			bitrate = int64(f.ABR * 1000)
		}
		container := f.Ext
		if strings.HasPrefix(f.Protocol, "m3u8") {
			container = "ts"
		}
		out = append(out, plugin.Stream{ID: f.ID, Kind: kind, Container: container, Width: f.Width, Height: f.Height, Bitrate: bitrate, Size: size, URL: f.URL, Header: h})
	}
	sort.SliceStable(in.Thumbnails, func(a, b int) bool {
		return in.Thumbnails[a].Width*in.Thumbnails[a].Height > in.Thumbnails[b].Width*in.Thumbnails[b].Height
	})
	thumbs := 0
	for _, t := range in.Thumbnails {
		if thumbs >= 2 || !isHTTP(t.URL) {
			continue
		}
		out = append(out, plugin.Stream{ID: fmt.Sprintf("thumb%d", thumbs), Kind: plugin.KindImage, Width: t.Width, Height: t.Height, URL: t.URL})
		thumbs++
	}
	langs := make([]string, 0, len(in.Subtitles))
	for l := range in.Subtitles {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	for _, l := range langs {
		for _, s := range in.Subtitles[l] {
			if s.Ext == "vtt" || s.Ext == "srt" {
				if isHTTP(s.URL) {
					out = append(out, plugin.Stream{ID: "sub-" + l, Kind: plugin.KindSubtitle, Container: s.Ext, Lang: l, URL: s.URL})
				}
				break
			}
		}
	}
	if len(out) == 0 {
		return "", nil, errors.New("no file that goDownloader can fetch (the site may need a login, or only offers segmented streams)")
	}
	return title, out, nil
}

func (h *Hoster) streams(ctx context.Context, u *url.URL) (string, []plugin.Stream, error) {
	run := h.Run
	if run == nil {
		run = runBinary
	}
	raw, err := run(ctx, u.String())
	if err != nil {
		return "", nil, err
	}
	return Streams(raw)
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	title, streams, err := h.streams(ctx, u)
	if err != nil {
		return nil, err
	}
	exp := plugin.BuildExpansion(title, streams)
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
	if !plugin.WantsAllStreams(ctx) {
		return nil, nil
	}
	title, streams, err := h.streams(ctx, u)
	if err != nil {
		return nil, err
	}
	return plugin.BuildExpansion(title, streams), nil
}

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	if strings.HasSuffix(strings.ToLower(r.Name), ".ts") {
		return hls.Hoster{}.Download(ctx, c, r, dest, limiter, progress)
	}
	return transfer.Download(ctx, c, transfer.Request{URL: r.URL, Header: r.Header, Dest: dest, Chunks: 4, Limiter: limiter, OnProgress: progress})
}
