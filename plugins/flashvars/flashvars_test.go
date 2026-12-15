package flashvars

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"godownloader/plugin"
)

func TestMatchesOnlyVideoPages(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://www.pornhub.com/view_video.php?viewkey=ph5a1b2c3d4e5f6": true,
		"https://de.pornhub.org/view_video.php?viewkey=ph5a1b2c3d4e5f6":  true,
		"https://www.pornhub.com/embed/ph5a1b2c3d4e5f6":                  true,
		"https://www.pornhub.com/":                                       false,
		"https://www.pornhub.com/view_video.php":                         false,
		"https://pornhub.evil.example/view_video.php?viewkey=ph5a1b2c3":  false,
	} {
		u, _ := url.Parse(raw)
		if New().Matches(u) != want {
			t.Errorf("%s: want %v", raw, want)
		}
	}
}

const fake = `<html><head><title>Fallback</title></head><body><script>
var flashvars_123456 = {"video_title":"A &amp; B clip","mediaDefinitions":[
{"format":"hls","videoUrl":"https:\/\/cdn.example\/master.m3u8","quality":[1080,720]},
{"format":"mp4","videoUrl":"https:\/\/www.pornhub.com\/video\/get_media?s=abc","quality":"720"}
],"other":1};
var playerObjList = {};
</script></body></html>`

type rewrite struct{ server *httptest.Server }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	target, _ := url.Parse(r.server.URL)
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = target.Scheme, target.Host
	return http.DefaultTransport.RoundTrip(req)
}

func fakeSite(t *testing.T) *http.Client {
	var cookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie = r.Header.Get("Cookie")
		switch {
		case r.URL.Path == "/view_video.php" && strings.Contains(cookie, "accessAgeDisclaimerPH=1"):
			w.Write([]byte(fake))
		case r.URL.Path == "/video/get_media":
			w.Write([]byte(`[{"format":"mp4","quality":"1080","videoUrl":"https://cdn.example/1080.mp4"},{"format":"mp4","quality":"720","videoUrl":"https://cdn.example/720.mp4"},{"format":"mp4","quality":"480","videoUrl":"https://cdn.example/480.mp4"}]`))
		default:
			http.Error(w, "age gate", http.StatusForbidden)
		}
	}))
	t.Cleanup(srv.Close)
	return &http.Client{Transport: rewrite{srv}}
}

func TestResolvePicksTheBestProgressiveQuality(t *testing.T) {
	u, _ := url.Parse("https://www.pornhub.com/view_video.php?viewkey=ph5a1b2c3d4e5f6")
	r, err := New().Resolve(context.Background(), fakeSite(t), u)
	if err != nil {
		t.Fatal(err)
	}
	if r.URL != "https://cdn.example/1080.mp4" || r.Name != "A & B clip.mp4" {
		t.Fatalf("%+v", r)
	}
}

func TestExpandOffersEveryQualityAndLinkRefreshesTheChosenOne(t *testing.T) {
	c := fakeSite(t)
	u, _ := url.Parse("https://www.pornhub.com/view_video.php?viewkey=ph5a1b2c3d4e5f6")
	exp, err := New().Expand(plugin.WithOption(context.Background(), "media", "all"), c, u)
	if err != nil || exp == nil || len(exp.Items) != 3 {
		t.Fatalf("%v %+v", err, exp)
	}
	if exp.Items[0].Disabled || !exp.Items[1].Disabled || exp.Items[1].Height != 720 {
		t.Fatalf("%+v", exp.Items)
	}
	src, _ := url.Parse(exp.Items[1].Source)
	got, err := New().Link(context.Background(), c, src, exp.Items[1])
	if err != nil || got.URL != "https://cdn.example/720.mp4" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestAPageWithoutPlayerDataSaysSo(t *testing.T) {
	if _, _, err := Candidates(context.Background(), http.DefaultClient, "<html>nothing</html>", ""); err == nil {
		t.Fatal("expected an error")
	}
}
