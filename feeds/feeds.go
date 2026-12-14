package feeds

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

type Item struct {
	ID    string
	Title string
	Links []string
}

type rssItem struct {
	Title     string `xml:"title"`
	Link      string `xml:"link"`
	GUID      string `xml:"guid"`
	Desc      string `xml:"description"`
	Enclosure struct {
		URL string `xml:"url,attr"`
	} `xml:"enclosure"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

type atomEntry struct {
	ID      string     `xml:"id"`
	Title   string     `xml:"title"`
	Links   []atomLink `xml:"link"`
	Content string     `xml:"content"`
	Summary string     `xml:"summary"`
}

type doc struct {
	XMLName xml.Name
	Items   []rssItem   `xml:"channel>item"`
	Entries []atomEntry `xml:"entry"`
}

const maxFeed = 4 << 20

func Parse(r io.Reader) ([]Item, error) {
	var d doc
	if err := xml.NewDecoder(io.LimitReader(r, maxFeed)).Decode(&d); err != nil {
		return nil, err
	}
	var out []Item
	for _, it := range d.Items {
		links := []string{}
		for _, l := range []string{it.Enclosure.URL, it.Link} {
			if l = strings.TrimSpace(l); l != "" {
				links = append(links, l)
			}
		}
		links = append(links, hrefs(it.Desc)...)
		id := firstNonEmpty(it.GUID, it.Link, it.Enclosure.URL, it.Title)
		out = append(out, Item{ID: id, Title: strings.TrimSpace(it.Title), Links: dedupe(links)})
	}
	for _, e := range d.Entries {
		var links []string
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" || l.Rel == "enclosure" {
				links = append(links, strings.TrimSpace(l.Href))
			}
		}
		links = append(links, hrefs(e.Content)...)
		links = append(links, hrefs(e.Summary)...)
		id := firstNonEmpty(e.ID, firstOf(links), e.Title)
		out = append(out, Item{ID: id, Title: strings.TrimSpace(e.Title), Links: dedupe(links)})
	}
	if len(out) == 0 && d.XMLName.Local != "rss" && d.XMLName.Local != "feed" && d.XMLName.Local != "RDF" {
		return nil, errors.New("this is not an RSS or Atom feed")
	}
	return out, nil
}

func hrefs(s string) []string {
	var out []string
	for _, field := range strings.FieldsFunc(s, func(r rune) bool {
		return r == '"' || r == '\'' || r == ' ' || r == '<' || r == '>' || r == '\n' || r == '\t'
	}) {
		if strings.HasPrefix(field, "http://") || strings.HasPrefix(field, "https://") || strings.HasPrefix(field, "magnet:") {
			out = append(out, strings.TrimSuffix(field, "&gt;"))
		}
	}
	return out
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

func firstOf(v []string) string {
	if len(v) > 0 {
		return v[0]
	}
	return ""
}
