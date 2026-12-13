package mega

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"godownloader/plugin"
	"godownloader/transfer"
)

var (
	newLink    = regexp.MustCompile(`^/file/([A-Za-z0-9_-]{8})$`)
	oldFrag    = regexp.MustCompile(`^!([A-Za-z0-9_-]{8})!([A-Za-z0-9_-]{43})$`)
	keyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

type Hoster struct {
	API   string
	seq   atomic.Int64
	cache nodeCache
}

func New() *Hoster { return &Hoster{API: "https://g.api.mega.co.nz"} }

func (*Hoster) Name() string { return "mega" }

func parseLink(u *url.URL) (id string, key []byte, ok bool) {
	var raw string
	if m := newLink.FindStringSubmatch(u.Path); m != nil && keyPattern.MatchString(u.Fragment) {
		id, raw = m[1], u.Fragment
	} else if u.Path == "/" || u.Path == "" {
		if m := oldFrag.FindStringSubmatch(u.Fragment); m != nil {
			id, raw = m[1], m[2]
		}
	}
	if id == "" {
		return "", nil, false
	}
	k, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(k) != 32 {
		return "", nil, false
	}
	return id, k, true
}

func (*Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if h := u.Hostname(); h != "mega.nz" && h != "www.mega.nz" && h != "mega.co.nz" && h != "www.mega.co.nz" {
		return false
	}
	if _, _, ok := parseLink(u); ok {
		return true
	}
	_, ok := parseFolder(u)
	return ok
}

func aesKeyAndIV(k []byte) (key [16]byte, iv [16]byte) {
	for i := 0; i < 16; i++ {
		key[i] = k[i] ^ k[i+16]
	}
	copy(iv[:8], k[16:24])
	return
}

func decryptAttributes(at string, key [16]byte) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(at, "="))
	if err != nil || len(raw) == 0 || len(raw)%16 != 0 {
		return "", errors.New("unreadable file attributes")
	}
	block, _ := aes.NewCipher(key[:])
	out := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, make([]byte, 16)).CryptBlocks(out, raw)
	if !bytes.HasPrefix(out, []byte("MEGA")) {
		return "", errors.New("wrong key: the attributes could not be decrypted")
	}
	var a struct {
		Name string `json:"n"`
	}
	if err := json.Unmarshal(bytes.TrimRight(out[4:], "\x00"), &a); err != nil || a.Name == "" {
		return "", errors.New("file attributes have no name")
	}
	return a.Name, nil
}

type fileInfo struct {
	Size int64  `json:"s"`
	At   string `json:"at"`
	URL  string `json:"g"`
	Err  int    `json:"e"`
}

func (h *Hoster) fetch(ctx context.Context, c *http.Client, id string) (*fileInfo, error) {
	body, _ := json.Marshal([]map[string]any{{"a": "g", "g": 1, "p": id}})
	endpoint := fmt.Sprintf("%s/cs?id=%d", h.API, h.seq.Add(1))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var many []json.RawMessage
	if err := json.Unmarshal(raw, &many); err != nil || len(many) == 0 {
		var code int
		if json.Unmarshal(raw, &code) == nil {
			return nil, apiError(code)
		}
		return nil, errors.New("unexpected answer from Mega")
	}
	var code int
	if json.Unmarshal(many[0], &code) == nil {
		return nil, apiError(code)
	}
	var fi fileInfo
	if err := json.Unmarshal(many[0], &fi); err != nil {
		return nil, err
	}
	if fi.Err != 0 {
		return nil, apiError(fi.Err)
	}
	return &fi, nil
}

func apiError(code int) error {
	switch code {
	case -9, -8:
		return errors.New("file not found or removed")
	case -16:
		return errors.New("the file was taken down")
	case -17, -18:
		return errors.New("transfer quota exceeded or temporarily unavailable")
	case -4, -3:
		return plugin.ErrTemporary
	}
	return fmt.Errorf("mega error %d", code)
}

func (h *Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	if fl, ok := parseFolder(u); ok {
		if fl.node == "" || !fl.isFile {
			return nil, errors.New("Mega folders are expanded, not resolved")
		}
		node, err := h.nodeInfo(ctx, c, fl)
		if err != nil {
			return nil, err
		}
		return &plugin.Resolved{Source: u.String(), Name: node.name, Size: node.size}, nil
	}
	id, k, ok := parseLink(u)
	if !ok {
		return nil, errors.New("not a Mega file link")
	}
	fi, err := h.fetch(ctx, c, id)
	if err != nil {
		return nil, err
	}
	key, _ := aesKeyAndIV(k)
	name, err := decryptAttributes(fi.At, key)
	if err != nil {
		return nil, err
	}
	return &plugin.Resolved{Name: name, Size: fi.Size, URL: fi.URL}, nil
}

func (h *Hoster) Link(ctx context.Context, c *http.Client, source *url.URL, r *plugin.Resolved) (*plugin.Resolved, error) {
	if fl, ok := parseFolder(source); ok && fl.isFile {
		fi, err := h.fetchNode(ctx, c, fl.folder, fl.node)
		if err != nil {
			return nil, err
		}
		out := *r
		out.URL, out.Size = fi.URL, fi.Size
		return &out, nil
	}
	id, _, ok := parseLink(source)
	if !ok {
		return nil, errors.New("not a Mega file link")
	}
	fi, err := h.fetch(ctx, c, id)
	if err != nil {
		return nil, err
	}
	out := *r
	out.URL, out.Size = fi.URL, fi.Size
	return &out, nil
}

func (h *Hoster) Download(ctx context.Context, c *http.Client, r *plugin.Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error {
	source, err := url.Parse(r.Source)
	if err != nil {
		return err
	}
	var k []byte
	if fl, isFolder := parseFolder(source); isFolder && fl.isFile {
		node, nerr := h.nodeInfo(ctx, c, fl)
		if nerr != nil {
			return nerr
		}
		k = node.key
	} else {
		var ok bool
		_, k, ok = parseLink(source)
		if !ok {
			return errors.New("not a Mega file link")
		}
	}
	key, iv := aesKeyAndIV(k)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return err
	}
	part := transfer.PartPath(dest)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	var offset int64
	if fi, err := os.Stat(part); err == nil && (r.Size < 0 || fi.Size() < r.Size) {
		offset = fi.Size() &^ 15
	}
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Truncate(offset); err != nil {
		return err
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if offset > 0 && resp.StatusCode != http.StatusPartialContent {
		return errors.New("server ignored the resume request, restart the download")
	}
	if resp.StatusCode >= 400 {
		return &transfer.StatusError{Code: resp.StatusCode, Status: resp.Status}
	}

	counter := make([]byte, 16)
	copy(counter, iv[:])
	binary.BigEndian.PutUint64(counter[8:], uint64(offset/16))
	stream := cipher.NewCTR(block, counter)
	done := offset
	buf := make([]byte, 64<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if err := limiter.WaitN(ctx, n); err != nil {
				return err
			}
			stream.XORKeyStream(buf[:n], buf[:n])
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			progress(done, r.Size)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if r.Size >= 0 && done != r.Size {
		return fmt.Errorf("transfer ended early: %d of %d bytes", done, r.Size)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(part, dest)
}
