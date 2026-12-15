package kvs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"godownloader/plugin"
)

func TestDecryptionMatchesTheUpstreamJavaImplementation(t *testing.T) {
	var vectors []struct{ URL, License, Want string }
	raw, err := os.ReadFile("testdata_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(strings.NewReplacer(`"url"`, `"URL"`, `"license"`, `"License"`, `"want"`, `"Want"`).Replace(string(raw))), &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 8 {
		t.Fatal("vectors missing")
	}
	for i, v := range vectors {
		got, err := DecryptURL(v.URL, v.License)
		if err != nil || got != v.Want {
			t.Errorf("vector %d: got %q want %q (%v)", i, got, v.Want, err)
		}
	}
}

func TestPlainURLsPassThroughAndBadInputIsRejected(t *testing.T) {
	if got, err := DecryptURL("https://x.example/a.mp4", ""); err != nil || got != "https://x.example/a.mp4" {
		t.Fatal(got, err)
	}
	if _, err := DecryptURL("function/0/https://x/get_file/1/short/", "$123456789012345"); err == nil {
		t.Fatal("short hash")
	}
	if _, err := DecryptURL("function/0/https://x.example/get_file/1/"+strings.Repeat("a", 40)+"/", ""); err == nil {
		t.Fatal("missing license")
	}
}

const page = `<html><head><title>Hot Clip &amp; More</title></head><script>
var flashvars = {
 license_code: '$945807302157368',
 video_url: 'function/0/https://cdn0.example.com/get_file/1/3706d85c524e440066559a6656c90bd53387/0/0/0.mp4/',
 video_url_text: '480p',
 video_alt_url: 'https://cdn0.example.com/get_file/1/hdhdhdhd/0/0/hd.mp4/',
 video_alt_url_text: '1080p'
};
</script></html>`

func TestPicksTheBestQualityAndDecrypts(t *testing.T) {
	got, err := FindVideoURL(page)
	if err != nil || got != "https://cdn0.example.com/get_file/1/hdhdhdhd/0/0/hd.mp4/" {
		t.Fatalf("%q %v", got, err)
	}
	only := strings.Replace(page, "video_alt_url_text: '1080p'", "", 1)
	got, err = FindVideoURL(only)
	if err != nil || got != "https://cdn0.example.com/get_file/1/6c5d96705482549c0d63ba0546650e653387/0/0/0.mp4/" {
		t.Fatalf("an encrypted url is decrypted with the license code: %q %v", got, err)
	}
	if _, err := FindVideoURL("<html>nothing</html>"); err == nil {
		t.Fatal("no video")
	}
}

func TestMatchesAndResolve(t *testing.T) {
	h := New()
	d := knownDomains[0]
	for raw, want := range map[string]bool{
		"https://" + d + "/videos/123/some-title/": true,
		"https://" + d + "/video/123/some-title":   true,
		"https://" + d + "/embed/456":              true,
		"https://" + d + "/videos/some-title-789":  true,
		"https://" + d + "/categories/":            false,
		"https://" + d + "/":                       false,
		"https://example.invalid/videos/123/x/":    false,
	} {
		u, _ := url.Parse(raw)
		if h.Matches(u) != want {
			t.Errorf("%s", raw)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "gone") {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, page)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/videos/1/x/")
	r, err := h.Resolve(context.Background(), http.DefaultClient, u)
	if err != nil || r.Name != "Hot Clip & More.mp4" || r.Header.Get("Referer") != u.String() {
		t.Fatalf("%+v %v", r, err)
	}
	gone, _ := url.Parse(srv.URL + "/videos/gone")
	if _, err := h.Resolve(context.Background(), http.DefaultClient, gone); err == nil {
		t.Fatal("404")
	}
}

func TestEveryQualityIsOfferedAndLinkFollowsTheChosenOne(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(page)) }))
	defer srv.Close()
	h := New()
	u, _ := url.Parse(srv.URL + "/videos/hot-clip/")
	ctx := plugin.WithOption(context.Background(), "media", "all")
	exp, err := h.Expand(ctx, http.DefaultClient, u)
	if err != nil || exp == nil || len(exp.Items) != 2 {
		t.Fatalf("%v %+v", err, exp)
	}
	if exp.Items[0].Height != 1080 || exp.Items[0].Disabled || exp.Items[1].Height != 480 || !exp.Items[1].Disabled {
		t.Fatalf("best first and only the best on: %+v %+v", exp.Items[0], exp.Items[1])
	}
	if exp.Items[0].Source == exp.Items[1].Source || !strings.Contains(exp.Items[1].Name, "[480p]") {
		t.Fatalf("each quality is a link of its own: %q %q", exp.Items[0].Source, exp.Items[1].Name)
	}
	src, _ := url.Parse(exp.Items[1].Source)
	got, err := h.Link(context.Background(), http.DefaultClient, src, exp.Items[1])
	if err != nil || !strings.Contains(got.URL, "/6c5d96705482549c0d63ba0546650e653387/") {
		t.Fatalf("the 480p link must resolve to the 480p file: %v %+v", err, got)
	}
	if strings.Contains(got.Header.Get("Referer"), "#") {
		t.Fatal("the referer must not carry the fragment")
	}
	plain, err := h.Expand(context.Background(), http.DefaultClient, u)
	if err != nil || plain != nil {
		t.Fatalf("without the all-formats option nothing is expanded: %v %v", err, plain)
	}
}
