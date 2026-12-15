package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const page = `<!doctype html><html><head><title>My &amp; Clip</title>
<meta property="og:title" content="Open Graph Title">
<meta property="og:video:secure_url" content="https://cdn.example/og.mp4">
<meta name="twitter:player:stream" content="/rel/stream.webm">
<script type="application/ld+json">{"@type":"VideoObject","contentUrl":"https:\/\/cdn.example\/ld.mp4","nested":[{"contentUrl":"https://cdn.example/ld2.mp4"}]}</script>
</head><body>
<video src="clip.mp4" controls><source src="clip.ogv" type="video/ogg"></video>
<audio><source src='sound.mp3'></audio>
<video src="data:video/mp4;base64,AAAA"></video>
<script>var cfg = {"hls":"https:\/\/cdn.example\/live\/master.m3u8?t=1","x":"https://cdn.example/thumb.jpg"};</script>
<a href="https://cdn.example/og.mp4">dup</a>
</body></html>`

func TestExtractFindsEveryKindOfMediaOnce(t *testing.T) {
	base, _ := url.Parse("https://site.example/watch/page.html")
	title, links := Extract(base, page)
	if title != "Open Graph Title" {
		t.Fatalf("title %q", title)
	}
	want := []string{
		"https://cdn.example/og.mp4",
		"https://site.example/rel/stream.webm",
		"https://cdn.example/ld.mp4",
		"https://cdn.example/ld2.mp4",
		"https://site.example/watch/clip.mp4",
		"https://site.example/watch/clip.ogv",
		"https://site.example/watch/sound.mp3",
		"https://cdn.example/live/master.m3u8?t=1",
	}
	if strings.Join(links, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s", strings.Join(links, "\n"))
	}
}

func TestExtractHandlesPagesWithoutMediaAndTitleFallback(t *testing.T) {
	base, _ := url.Parse("https://site.example/")
	title, links := Extract(base, `<html><title> Plain &amp; Simple </title><a href="/x.zip">zip</a></html>`)
	if title != "Plain & Simple" || len(links) != 0 {
		t.Fatalf("%q %v", title, links)
	}
}

func TestExpandOnlyActsOnHTMLPages(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><title>T</title><video src="/v.mp4"></video></html>`))
	})
	mux.HandleFunc("/empty", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html>nothing</html>`))
	})
	mux.HandleFunc("/file.bin", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "3")
		w.Write([]byte("abc"))
	})
	mux.HandleFunc("/gone", http.NotFound)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	u := func(p string) *url.URL { x, _ := url.Parse(srv.URL + p); return x }
	h := Hoster{}

	exp, err := h.Expand(context.Background(), http.DefaultClient, u("/page"))
	if err != nil || exp == nil || exp.Package != "T" || len(exp.Links) != 1 || !strings.HasSuffix(exp.Links[0], "/v.mp4") {
		t.Fatalf("%+v %v", exp, err)
	}
	if exp, err := h.Expand(context.Background(), http.DefaultClient, u("/file.bin")); exp != nil || err != nil {
		t.Fatalf("plain files are not pages: %+v %v", exp, err)
	}
	if _, err := h.Expand(context.Background(), http.DefaultClient, u("/empty")); err == nil || !strings.Contains(err.Error(), "no media") {
		t.Fatalf("%v", err)
	}
	if exp, err := h.Expand(context.Background(), http.DefaultClient, u("/gone")); exp != nil || err != nil {
		t.Fatalf("errors are reported by Resolve: %+v %v", exp, err)
	}
}

func TestExpandRecoversForbiddenWithChromeHeaders(t *testing.T) {
	mux := http.NewServeMux()
	// Simulate a site that blocks requests without browser headers.
	mux.HandleFunc("/video/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Dest") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><title>Clip</title><video src="/cdn/clip.mp4"></video></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/video/")
	h := Hoster{}

	exp, err := h.Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp == nil || exp.Package != "Clip" || len(exp.Links) == 0 {
		t.Fatalf("expected media links after 403 recovery: %+v %v", exp, err)
	}
	if !strings.HasSuffix(exp.Links[0], "/cdn/clip.mp4") {
		t.Fatalf("unexpected link: %q", exp.Links[0])
	}
}

func FuzzExtractNeverPanics(f *testing.F) {
	for _, s := range []string{page, "", "<video src=", "<meta property=og:video content=>", `<script type="application/ld+json">{</script>`, "<source src='http://[::1'>", strings.Repeat("<video src=a.mp4>", 300)} {
		f.Add(s)
	}
	base, _ := url.Parse("https://site.example/a/b")
	f.Fuzz(func(t *testing.T, s string) {
		_, links := Extract(base, s)
		if len(links) > maxLinks {
			t.Fatalf("%d links", len(links))
		}
		for _, l := range links {
			if !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
				t.Fatalf("non http link %q", l)
			}
		}
	})
}

func TestEmbeddedPlayersAreOfferedAsOptionalLinks(t *testing.T) {
	base, _ := url.Parse("https://site.example/post/1")
	got := Embeds(base, `<iframe src="https://player.other.example/embed/abc"></iframe><iframe src="/local/frame"></iframe><IFRAME data-src='//cdn.third.example/v/9' width=1></IFRAME><iframe src="javascript:alert(1)"></iframe><iframe src="https://player.other.example/embed/abc"></iframe>`)
	if strings.Join(got, ",") != "https://player.other.example/embed/abc,https://cdn.third.example/v/9" {
		t.Fatalf("%v", got)
	}
}
