package mega

import (
	"bytes"
	"context"
	"crypto/aes"
	"encoding/base64"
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
)

var (
	folderPath = regexp.MustCompile(`^/folder/([A-Za-z0-9_-]{8})$`)
	folderFrag = regexp.MustCompile(`^([A-Za-z0-9_-]{22})(?:/(folder|file)/([A-Za-z0-9_-]{8}))?$`)
	oldFolder  = regexp.MustCompile(`^F!([A-Za-z0-9_-]{8})!([A-Za-z0-9_-]{22})(?:!([A-Za-z0-9_-]{8}))?$`)
)

type folderLink struct {
	folder string
	key    []byte
	node   string
	isFile bool
}

func parseFolder(u *url.URL) (folderLink, bool) {
	var fl folderLink
	var rawKey string
	if m := folderPath.FindStringSubmatch(u.Path); m != nil {
		f := folderFrag.FindStringSubmatch(u.Fragment)
		if f == nil {
			return fl, false
		}
		fl.folder, rawKey = m[1], f[1]
		fl.node, fl.isFile = f[3], f[2] == "file"
	} else if u.Path == "/" || u.Path == "" {
		m := oldFolder.FindStringSubmatch(u.Fragment)
		if m == nil {
			return fl, false
		}
		fl.folder, rawKey, fl.node = m[1], m[2], m[3]
	} else {
		return fl, false
	}
	k, err := base64.RawURLEncoding.DecodeString(rawKey)
	if err != nil || len(k) != 16 {
		return fl, false
	}
	fl.key = k
	return fl, true
}

type node struct {
	handle string
	parent string
	typ    int
	name   string
	size   int64
	key    []byte
}

func ecbDecrypt(key, data []byte) ([]byte, error) {
	if len(data)%16 != 0 || len(data) == 0 {
		return nil, errors.New("bad node key length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += 16 {
		block.Decrypt(out[i:i+16], data[i:i+16])
	}
	return out, nil
}

type rawNode struct {
	H  string `json:"h"`
	P  string `json:"p"`
	T  int    `json:"t"`
	A  string `json:"a"`
	K  string `json:"k"`
	S  int64  `json:"s"`
	Er int    `json:"e"`
}

func (h *Hoster) post(ctx context.Context, c *http.Client, folder string, cmd map[string]any) (json.RawMessage, error) {
	body, _ := json.Marshal([]map[string]any{cmd})
	endpoint := fmt.Sprintf("%s/cs?id=%d&n=%s", h.API, h.seq.Add(1), url.QueryEscape(folder))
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
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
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
	return many[0], nil
}

func (h *Hoster) listFolder(ctx context.Context, c *http.Client, fl folderLink) (map[string]*node, []string, error) {
	raw, err := h.post(ctx, c, fl.folder, map[string]any{"a": "f", "c": 1, "r": 1, "ca": 1})
	if err != nil {
		return nil, nil, err
	}
	var out struct {
		F []rawNode `json:"f"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, nil, err
	}
	nodes := map[string]*node{}
	var order []string
	for _, r := range out.F {
		n := &node{handle: r.H, parent: r.P, typ: r.T, size: r.S}
		key := h.decryptNodeKey(fl, r)
		if key == nil {
			continue
		}
		n.key = key
		name, err := decryptAttributes(r.A, attributeKey(key))
		if err != nil {
			continue
		}
		n.name = plugin.Sanitize(name)
		nodes[r.H] = n
		order = append(order, r.H)
	}
	if len(nodes) == 0 {
		return nil, nil, errors.New("the folder is empty or its key is wrong")
	}
	return nodes, order, nil
}

func attributeKey(k []byte) [16]byte {
	if len(k) == 32 {
		key, _ := aesKeyAndIV(k)
		return key
	}
	var key [16]byte
	copy(key[:], k)
	return key
}

func (h *Hoster) decryptNodeKey(fl folderLink, r rawNode) []byte {
	for _, part := range strings.Split(r.K, "/") {
		i := strings.IndexByte(part, ':')
		if i < 0 {
			continue
		}
		enc, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(part[i+1:], "="))
		if err != nil {
			continue
		}
		key, err := ecbDecrypt(fl.key, enc)
		if err != nil || (len(key) != 16 && len(key) != 32) {
			continue
		}
		return key
	}
	return nil
}

type nodeCache struct {
	mu    sync.Mutex
	nodes map[string]map[string]*node
}

func (h *Hoster) cached(folder string) map[string]*node {
	h.cache.mu.Lock()
	defer h.cache.mu.Unlock()
	return h.cache.nodes[folder]
}

func (h *Hoster) nodeInfo(ctx context.Context, c *http.Client, fl folderLink) (*node, error) {
	nodes := h.cached(fl.folder)
	if nodes == nil || nodes[fl.node] == nil {
		var err error
		nodes, _, err = h.listFolder(ctx, c, fl)
		if err != nil {
			return nil, err
		}
		h.cache.mu.Lock()
		if h.cache.nodes == nil {
			h.cache.nodes = map[string]map[string]*node{}
		}
		h.cache.nodes[fl.folder] = nodes
		h.cache.mu.Unlock()
	}
	n := nodes[fl.node]
	if n == nil || n.typ != 0 {
		return nil, errors.New("the file is not in this folder any more")
	}
	return n, nil
}

func (h *Hoster) fetchNode(ctx context.Context, c *http.Client, folder, nodeHandle string) (*fileInfo, error) {
	raw, err := h.post(ctx, c, folder, map[string]any{"a": "g", "g": 1, "n": nodeHandle})
	if err != nil {
		return nil, err
	}
	var fi fileInfo
	if err := json.Unmarshal(raw, &fi); err != nil {
		return nil, err
	}
	if fi.Err != 0 {
		return nil, apiError(fi.Err)
	}
	if fi.URL == "" {
		return nil, errors.New("Mega returned no download link for this file")
	}
	return &fi, nil
}

func (h *Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	fl, ok := parseFolder(u)
	if !ok || fl.isFile {
		return nil, nil
	}
	nodes, order, err := h.listFolder(ctx, c, fl)
	if err != nil {
		return nil, err
	}
	h.cache.mu.Lock()
	if h.cache.nodes == nil {
		h.cache.nodes = map[string]map[string]*node{}
	}
	h.cache.nodes[fl.folder] = nodes
	h.cache.mu.Unlock()

	root := fl.node
	if root == "" {
		for _, handle := range order {
			if n := nodes[handle]; n.typ == 1 && (n.parent == "" || nodes[n.parent] == nil) {
				root = handle
				break
			}
		}
	}
	exp := &plugin.Expansion{}
	if rn := nodes[root]; rn != nil {
		exp.Package = rn.name
	}
	inside := func(handle string) bool {
		for cur := nodes[handle]; cur != nil; cur = nodes[cur.parent] {
			if cur.handle == root {
				return true
			}
			if cur.parent == "" {
				break
			}
		}
		return false
	}
	for _, handle := range order {
		n := nodes[handle]
		if n.typ != 0 || !inside(handle) {
			continue
		}
		src := fmt.Sprintf("https://mega.nz/folder/%s#%s/file/%s", fl.folder, base64.RawURLEncoding.EncodeToString(fl.key), handle)
		exp.Items = append(exp.Items, &plugin.Resolved{Source: src, Name: n.name, Size: n.size})
	}
	if len(exp.Items) == 0 {
		return nil, errors.New("the folder has no files")
	}
	return exp, nil
}
