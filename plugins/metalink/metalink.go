package metalink

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"

	"godownloader/plugin"
	"godownloader/transfer"
)

type Hoster struct{}

func (Hoster) Name() string { return "metalink" }

func (Hoster) Matches(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	p := strings.ToLower(u.Path)
	return strings.HasSuffix(p, ".meta4") || strings.HasSuffix(p, ".metalink")
}

type hashXML struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

type urlXML struct {
	Type     string `xml:"type,attr"`
	Priority string `xml:"priority,attr"`
	Pref     string `xml:"preference,attr"`
	Value    string `xml:",chardata"`
}

type fileXML struct {
	Name string    `xml:"name,attr"`
	Size string    `xml:"size"`
	Hash []hashXML `xml:"hash"`
	Ver  struct {
		Hash []hashXML `xml:"hash"`
	} `xml:"verification"`
	URL []urlXML `xml:"url"`
	Res struct {
		URL []urlXML `xml:"url"`
	} `xml:"resources"`
}

type docXML struct {
	Files  []fileXML `xml:"file"`
	Files3 struct {
		File []fileXML `xml:"file"`
	} `xml:"files"`
}

func rank(u urlXML) int {
	n, err := strconv.Atoi(strings.TrimSpace(u.Priority))
	if err == nil {
		return n
	}
	if p, err := strconv.Atoi(strings.TrimSpace(u.Pref)); err == nil {
		return 100 - p
	}
	return 50
}

// Parse reads Metalink 3 and 4 documents into items that carry a direct mirror and a checksum.
func Parse(r io.Reader, source string) (*plugin.Expansion, error) {
	var doc docXML
	if err := xml.NewDecoder(io.LimitReader(r, 4<<20)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("not a metalink file: %w", err)
	}
	files := append(doc.Files, doc.Files3.File...)
	exp := &plugin.Expansion{Package: strings.TrimSuffix(path.Base(source), path.Ext(source))}
	for _, f := range files {
		name := plugin.Sanitize(f.Name)
		urls := append(append([]urlXML{}, f.URL...), f.Res.URL...)
		sort.SliceStable(urls, func(i, j int) bool { return rank(urls[i]) < rank(urls[j]) })
		var mirror string
		for _, u := range urls {
			v := strings.TrimSpace(u.Value)
			t := strings.ToLower(u.Type)
			if pu, err := url.Parse(v); err == nil && (pu.Scheme == "http" || pu.Scheme == "https") && (t == "" || t == "http" || t == "https") {
				mirror = v
				break
			}
		}
		if name == "" || mirror == "" {
			continue
		}
		size := int64(-1)
		if n, err := strconv.ParseInt(strings.TrimSpace(f.Size), 10, 64); err == nil {
			size = n
		}
		var sum string
		for _, h := range append(append([]hashXML{}, f.Hash...), f.Ver.Hash...) {
			if n, ok := transfer.NormalizeHash(h.Type, h.Value); ok && (sum == "" || strings.HasPrefix(n, "sha")) {
				sum = n
			}
		}
		exp.Items = append(exp.Items, &plugin.Resolved{Source: mirror, URL: mirror, Name: name, Size: size, Hash: sum})
	}
	if len(exp.Items) == 0 {
		return nil, errors.New("the metalink file lists no downloadable http files")
	}
	return exp, nil
}

func (Hoster) Resolve(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Resolved, error) {
	return &plugin.Resolved{Source: u.String(), Name: path.Base(u.Path)}, nil
}

func (Hoster) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", resp.Status)
	}
	return Parse(resp.Body, u.Path)
}
