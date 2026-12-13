package bandcamp

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestMatches(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://artist.bandcamp.com/album/some-album": true,
		"https://artist.bandcamp.com/track/a-song/":    true,
		"https://artist.bandcamp.com/":                 false,
		"https://bandcamp.com/album/x":                 false,
		"https://evil.example/album/x":                 false,
	} {
		u, _ := url.Parse(raw)
		if (Hoster{}).Matches(u) != want {
			t.Errorf("%s", raw)
		}
	}
}

func TestExpandAlbumFromEmbeddedJSON(t *testing.T) {
	data := `{"artist":"The Band","current":{"title":"First & Last"},"trackinfo":[
		{"title":"One","artist":null,"track_num":1,"file":{"mp3-128":"//t4.example/one.mp3?x=1"}},
		{"title":"Two","artist":"Guest","track_num":2,"file":{"mp3-128":"https://t4.example/two.mp3"}},
		{"title":"Locked","track_num":3,"file":null}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "empty") {
			fmt.Fprint(w, `<html>nothing</html>`)
			return
		}
		fmt.Fprintf(w, `<html><div id="pagedata" data-tralbum="%s"></div></html>`, html.EscapeString(data))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/album/x")
	exp, err := Hoster{}.Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp.Package != "The Band - First & Last" || len(exp.Items) != 2 {
		t.Fatalf("%+v %v", exp, err)
	}
	if exp.Items[0].Name != "01. The Band - One.mp3" || exp.Items[0].URL != "https://t4.example/one.mp3?x=1" {
		t.Fatalf("%+v", exp.Items[0])
	}
	if exp.Items[1].Name != "02. Guest - Two.mp3" {
		t.Fatalf("%+v", exp.Items[1])
	}
	empty, _ := url.Parse(srv.URL + "/album/empty")
	if _, err := (Hoster{}).Expand(context.Background(), http.DefaultClient, empty); err == nil {
		t.Fatal("page without data must fail")
	}
}
