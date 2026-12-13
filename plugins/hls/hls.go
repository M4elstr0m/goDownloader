package hls

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"

	"godownloader/plugin"
	"godownloader/transfer"
)

var (
	ErrEncrypted = errors.New("encrypted HLS streams are not supported")
	ErrLive      = errors.New("live streams (no end marker) are not supported")
)

type Hoster struct{}

func (Hoster) Name() string { return "hls" }

func (Hoster) Matches(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && strings.HasSuffix(strings.ToLower(u.Path), ".m3u8")
}

type playlist struct {
	variants []variant
	segments []segment
	ended    bool
}

type variant struct {
	url       *url.URL
	bandwidth int64
}

type segment struct {
	url  *url.URL
	init bool
}

func fetch(ctx context.Context, c *http.Client, u *url.URL, header http.Header) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", "godownloader/0.1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, nil, fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return b, resp.Request.URL, err
}

func parse(body []byte, base *url.URL) (*playlist, error) {
	sc := bufio.NewScanner(strings.NewReader(string(body)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	if !sc.Scan() || !strings.HasPrefix(strings.TrimSpace(sc.Text()), "#EXTM3U") {
		return nil, errors.New("not an HLS playlist")
	}
	p := &playlist{}
	var nextBandwidth int64 = -1
	pendingSegment := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			nextBandwidth = attrInt(line, "BANDWIDTH")
		case strings.HasPrefix(line, "#EXT-X-KEY:"):
			if !strings.Contains(line, "METHOD=NONE") {
				return nil, ErrEncrypted
			}
		case strings.HasPrefix(line, "#EXT-X-MAP:"):
			if uri := attrString(line, "URI"); uri != "" {
				if ref, err := base.Parse(uri); err == nil {
					p.segments = append(p.segments, segment{url: ref, init: true})
				}
			}
		case strings.HasPrefix(line, "#EXTINF:"):
			pendingSegment = true
		case strings.HasPrefix(line, "#EXT-X-ENDLIST"):
			p.ended = true
		case strings.HasPrefix(line, "#"):
		default:
			ref, err := base.Parse(line)
			if err != nil {
				continue
			}
			if nextBandwidth >= 0 {
				p.variants = append(p.variants, variant{ref, nextBandwidth})
				nextBandwidth = -1
			} else if pendingSegment {
				p.segments = append(p.segments, segment{url: ref})
				pendingSegment = false
			}
		}
	}
	return p, sc.Err()
}

func attrString(line, key string) string {
	i := strings.Index(line, key+"=\"")
	if i < 0 {
		return ""
	}
	rest := line[i+len(key)+2:]
	if j := strings.Index(rest, "\""); j >= 0 {
		return rest[:j]
	}
	return ""
}

func attrInt(line, key string) int64 {
	i := strings.Index(line, key+"=")
	if i < 0 {
		return 0
	}
	rest := line[i+len(key)+1:]
	end := strings.IndexAny(rest, ",\r\n")
	if end < 0 {
		end = len(rest)
	}
	n, _ := strconv.ParseInt(rest[:end], 10, 64)
	return n
}

func (h Hoster) media(ctx context.Context, c *http.Client, u *url.URL) (*playlist, *url.URL, error) {
	for depth := 0; depth < 3; depth++ {
		body, final, err := fetch(ctx, c, u, nil)
		if err != nil {
			return nil, nil, err
		}
		p, err := parse(body, final)
		if err != nil {
			return nil, nil, err
		}
		if len(p.variants) == 0 {
			return p, final, nil
		}
		best := p.variants[0]
		for _, v := range p.variants[1:] {
			if v.bandwidth > best.bandwidth {
				best = v
			}
		}
		u = best.url
	}
	return nil, nil, errors.New("playlist nesting too deep")
}

func (h Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	p, final, err := h.media(ctx, c, u)
	if err != nil {
		return nil, err
	}
	if !p.ended {
		return nil, ErrLive
	}
	if len(p.segments) == 0 {
		return nil, errors.New("playlist has no segments")
	}
	name := strings.TrimSuffix(path.Base(u.Path), path.Ext(u.Path))
	if name == "" || name == "." || name == "/" {
		name = u.Hostname()
	}
	return &plugin.Resolved{Name: plugin.Sanitize(name) + ".ts", Size: -1, URL: final.String()}, nil
}

func (h Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	u, err := url.Parse(r.URL)
	if err != nil {
		return err
	}
	p, _, err := h.media(ctx, c, u)
	if err != nil {
		return err
	}
	if !p.ended {
		return ErrLive
	}
	if err := os.MkdirAll(path.Dir(dest), 0o755); err != nil {
		return err
	}
	part := transfer.PartPath(dest)
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	defer f.Close()

	var done int64
	for i, seg := range p.segments {
		n, err := copySegment(ctx, c, seg.url, f, limiter, r.Header)
		if err != nil {
			return fmt.Errorf("segment %d of %d: %w", i+1, len(p.segments), err)
		}
		done += n
		progress(done, done*int64(len(p.segments))/int64(i+1))
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(part, dest)
}

func copySegment(ctx context.Context, c *http.Client, u *url.URL, w io.Writer, limiter *transfer.Limiter, header http.Header) (int64, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return 0, err
		}
		for k, v := range header {
			req.Header[k] = v
		}
		req.Header.Set("User-Agent", "godownloader/0.1")
		resp, err := c.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			continue
		}
		if resp.StatusCode >= 400 {
			resp.Body.Close()
			lastErr = fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
			if resp.StatusCode < 500 {
				break
			}
			continue
		}
		var total int64
		buf := make([]byte, 64<<10)
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				if err := limiter.WaitN(ctx, n); err != nil {
					resp.Body.Close()
					return 0, err
				}
				if _, err := w.Write(buf[:n]); err != nil {
					resp.Body.Close()
					return 0, err
				}
				total += int64(n)
			}
			if rerr == io.EOF {
				resp.Body.Close()
				return total, nil
			}
			if rerr != nil {
				resp.Body.Close()
				return 0, rerr
			}
		}
	}
	return 0, lastErr
}
