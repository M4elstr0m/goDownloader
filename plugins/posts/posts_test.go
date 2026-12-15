package posts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const page = `<html><head><meta property="og:title" content="Fallback Title"/></head><body>
<a href="https://fitgirl-repacks.site/other-post/">other</a>
<div class="sidebar"><a href="https://twitter.com/x">tw</a><a href="https://sidebar-host.example/f1">side</a></div>
<article><h1 class="entry-title">Some Game &#8211; v1.2</h1>
<div class="entry-content"><p>
<a href="https://gog.com/game/x">store</a>
<a href="https://hoster-a.example/abc/part1.rar">1</a>
<a href="https://hoster-a.example/abc/part1.rar">1 again</a>
<a href="https://hoster-b.example/def">2</a>
<a href="magnet:?xt=urn:btih:ABC&#038;dn=x">magnet</a>
<a href="https://1337x.to/torrent/1/">1337x</a>
<a href="/relative">rel</a>
</p></div></article>
<div id="comments"><a href="https://spam.example/buy">spam</a></div>
</body></html>`

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatchesPostsOnly(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://fitgirl-repacks.site/some-game/":          true,
		"https://www.skidrowreloaded.com/some-game-gog/":   true,
		"https://fitgirl-repacks.site/":                    false,
		"https://fitgirl-repacks.site/category/news/":      false,
		"https://fitgirl-repacks.site/all-my-repacks-a-z/": false,
		"https://www.skidrowreloaded.com/page/2/":          false,
		"https://www.skidrowreloaded.com/?s=game":          false,
		"https://example.com/some-game/":                   false,
	} {
		if got := h.Matches(u(raw)); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}

func TestOnePostGivesEveryHosterLinkOfThePostOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(page)) }))
	defer srv.Close()
	exp, err := (&Hoster{}).Expand(context.Background(), http.DefaultClient, u(srv.URL+"/some-game/"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(exp.Package, "Some Game") {
		t.Fatalf("package %q", exp.Package)
	}
	want := []string{"https://hoster-a.example/abc/part1.rar", "https://hoster-b.example/def", "magnet:?xt=urn:btih:ABC&dn=x"}
	if len(exp.Hosted) != len(want) {
		t.Fatalf("%v", exp.Hosted)
	}
	for i, w := range want {
		if exp.Hosted[i] != w {
			t.Errorf("%d: %s", i, exp.Hosted[i])
		}
	}
}

func TestPagesWithoutLinksFailClearly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html><div class=\"entry-content\">hi</div></html>"))
	}))
	defer srv.Close()
	if _, err := (&Hoster{}).Expand(context.Background(), http.DefaultClient, u(srv.URL+"/x/")); err == nil {
		t.Fatal("expected an error")
	}
}
