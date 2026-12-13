package imgur

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatches(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://imgur.com/AbC12dE":         true,
		"https://imgur.com/gallery/AbC12dE": true,
		"https://imgur.com/about":           false,
		"https://imgur.com/a/AbC12dE":       true,
		"https://i.imgur.com/AbC12dE.jpg":   false,
		"https://example.com/AbC12dE":       false,
	} {
		if (&Hoster{}).Matches(u(raw)) != want {
			t.Errorf("%s", raw)
		}
	}
}

func TestPicksVideoThenImageAndStripsTracking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/vid":
			fmt.Fprint(w, `<meta property="og:title" content="Funny &amp; Clip"><meta property="og:image" content="https://i.imgur.com/x.jpg?fb"><meta property="og:video:secure_url" content="https://i.imgur.com/x.mp4">`)
		case "/img":
			fmt.Fprint(w, `<meta property="og:image" content="https://i.imgur.com/y.png?fb&amp;x=1">`)
		case "/gifv":
			fmt.Fprint(w, `<meta property="og:video" content="https://i.imgur.com/z.gifv">`)
		case "/gallery/AlbumID1/album_images/hit.json":
			fmt.Fprint(w, `{"success":true,"data":{"images":[{"hash":"aaa111","ext":".jpg"},{"hash":"bbb222","ext":".gifv"},{"hash":"ccc333","ext":""}]}}`)
		case "/ajaxalbums/getimages/OldAlbum/hit.json":
			fmt.Fprint(w, `{"success":true,"data":{"images":[{"hash":"ddd444","ext":".png"}]}}`)
		case "/gallery/NoSuchId/album_images/hit.json":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"data":{"error":"Invalid gallery hash"},"success":false,"status":404}`)
		case "/gone":
			http.Redirect(w, r, "/removed", 302)
		case "/removed":
			fmt.Fprint(w, "removed")
		default:
			fmt.Fprint(w, "<html>nothing</html>")
		}
	}))
	defer srv.Close()
	for path, want := range map[string]string{"/vid": "https://i.imgur.com/x.mp4", "/img": "https://i.imgur.com/y.png", "/gifv": "https://i.imgur.com/z.mp4"} {
		exp, err := (&Hoster{}).Expand(context.Background(), http.DefaultClient, u(srv.URL+path))
		if err != nil || len(exp.Links) != 1 || exp.Links[0] != want {
			t.Errorf("%s: %+v %v", path, exp, err)
		}
	}
	exp, _ := (&Hoster{}).Expand(context.Background(), http.DefaultClient, u(srv.URL+"/vid"))
	if exp.Package != "Funny & Clip" {
		t.Fatal(exp.Package)
	}
	if _, err := (&Hoster{}).Expand(context.Background(), http.DefaultClient, u(srv.URL+"/gone")); err == nil || !strings.Contains(err.Error(), "removed") {
		t.Fatalf("%v", err)
	}
	if _, err := (&Hoster{}).Expand(context.Background(), http.DefaultClient, u(srv.URL+"/empty")); err == nil {
		t.Fatal("no media")
	}
}

func TestAlbumsUseTheKeylessListingEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gallery/AlbumID1/album_images/hit.json":
			fmt.Fprint(w, `{"success":true,"data":{"images":[{"hash":"aaa111","ext":".jpg"},{"hash":"bbb222","ext":".gifv"},{"hash":"ccc333","ext":""}]}}`)
		case "/ajaxalbums/getimages/OldAlbum/hit.json":
			fmt.Fprint(w, `{"success":true,"data":{"images":[{"hash":"ddd444","ext":".png"}]}}`)
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"data":{"error":"Invalid gallery hash"},"success":false,"status":404}`)
		}
	}))
	defer srv.Close()
	h := &Hoster{Base: srv.URL}
	exp, err := h.Expand(context.Background(), http.DefaultClient, u("https://imgur.com/a/AlbumID1"))
	want := "https://i.imgur.com/aaa111.jpg,https://i.imgur.com/bbb222.mp4,https://i.imgur.com/ccc333.jpg"
	if err != nil || strings.Join(exp.Links, ",") != want {
		t.Fatalf("%+v %v", exp, err)
	}
	exp, err = h.Expand(context.Background(), http.DefaultClient, u("https://imgur.com/a/OldAlbum"))
	if err != nil || len(exp.Links) != 1 || exp.Links[0] != "https://i.imgur.com/ddd444.png" {
		t.Fatalf("the older listing is the fallback: %+v %v", exp, err)
	}
}
