package feeds

import (
	"strings"
	"testing"
)

func TestRSSItemsCarryEnclosureLinkAndLinksInTheDescription(t *testing.T) {
	items, err := Parse(strings.NewReader(`<?xml version="1.0"?><rss version="2.0"><channel><title>t</title>
<item><title>Ep 1</title><link>https://site.example/ep1</link><guid>g1</guid><enclosure url="https://cdn.example/ep1.mkv" type="video/x-matroska"/><description>&lt;a href="https://host.example/f/1"&gt;mirror&lt;/a&gt;</description></item>
<item><title>Ep 2</title><link>https://site.example/ep2</link></item></channel></rss>`))
	if err != nil || len(items) != 2 {
		t.Fatalf("%v %d", err, len(items))
	}
	if items[0].ID != "g1" || len(items[0].Links) != 3 || items[0].Links[0] != "https://cdn.example/ep1.mkv" || items[0].Links[2] != "https://host.example/f/1" {
		t.Fatalf("%+v", items[0])
	}
	if items[1].ID != "https://site.example/ep2" {
		t.Fatalf("%+v", items[1])
	}
}

func TestAtomAndRejectingOtherDocuments(t *testing.T) {
	items, err := Parse(strings.NewReader(`<feed xmlns="http://www.w3.org/2005/Atom"><entry><id>urn:1</id><title>One</title><link rel="alternate" href="https://a.example/1"/><link rel="enclosure" href="https://a.example/1.zip"/><link rel="self" href="https://a.example/self"/></entry></feed>`))
	if err != nil || len(items) != 1 || len(items[0].Links) != 2 || items[0].ID != "urn:1" {
		t.Fatalf("%v %+v", err, items)
	}
	if _, err := Parse(strings.NewReader(`<html><body>hi</body></html>`)); err == nil {
		t.Fatal("html accepted as feed")
	}
}
