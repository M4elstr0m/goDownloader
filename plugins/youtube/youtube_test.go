package youtube

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"godownloader/plugin"
)

const fakePlayer = `var Xy={rv:function(a){a.reverse()},sw:function(a,b){var c=a[0];a[0]=a[b%a.length];a[b%a.length]=c}};
Aa=function(a){a=a.split("");Xy.rv(a,2);Xy.sw(a,3);return a.join("")};
sts:20000,
;
nf=function(a){var b=a.split(""),c=["enhanced_"];try{b.reverse()}catch(d){return c[0]+a}return b.join("")};
`

func server(t *testing.T, player map[string]any) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/watch":
			w.Write([]byte(`<html><script>var x={"jsUrl":"/s/player/abc12345/player_ias.vflset/en_US/base.js"};"VISITOR_DATA":"vis123"</script></html>`))
		case strings.HasSuffix(r.URL.Path, "/base.js"):
			w.Write([]byte(fakePlayer))
		case r.URL.Path == "/youtubei/v1/player":
			if r.Header.Get("X-Goog-Visitor-Id") != "vis123" {
				t.Errorf("visitor id header: %q", r.Header.Get("X-Goog-Visitor-Id"))
			}
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["videoId"] != "dQw4w9WgXcQ" {
				t.Errorf("video id %v", body["videoId"])
			}
			json.NewEncoder(w).Encode(player)
		case strings.HasSuffix(r.URL.Path, "maxresdefault.jpg"):
			http.NotFound(w, r)
		case strings.HasSuffix(r.URL.Path, "hqdefault.jpg"):
			w.WriteHeader(200)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func hoster(srv *httptest.Server) *Hoster {
	h := New()
	h.Base, h.ImageCDN = srv.URL, srv.URL
	return h
}

func okPlayer() map[string]any {
	cipher := url.Values{"url": {"https://v.example/videoplayback?id=1&n=abc"}, "s": {"abcdef"}, "sp": {"sig"}}.Encode()
	return map[string]any{
		"playabilityStatus": map[string]any{"status": "OK"},
		"videoDetails":      map[string]any{"title": "Test: Movie"},
		"streamingData": map[string]any{
			"formats": []any{map[string]any{"itag": 18, "url": "https://v.example/videoplayback?id=2&n=xyz", "mimeType": `video/mp4; codecs="avc1.42001E, mp4a.40.2"`, "width": 640, "height": 360, "bitrate": 500000, "contentLength": "1000"}},
			"adaptiveFormats": []any{
				map[string]any{"itag": 137, "signatureCipher": cipher, "mimeType": `video/mp4; codecs="avc1.640028"`, "width": 1920, "height": 1080, "averageBitrate": 4000000, "contentLength": "5000"},
				map[string]any{"itag": 140, "url": "https://v.example/videoplayback?id=3", "mimeType": `audio/mp4; codecs="mp4a.40.2"`, "averageBitrate": 128000, "contentLength": "300"},
				map[string]any{"itag": 99, "url": "https://v.example/x", "mimeType": `video/mp4; codecs="avc1"`, "drmFamilies": []any{"WIDEVINE"}},
			},
		},
		"captions": map[string]any{"playerCaptionsTracklistRenderer": map[string]any{"captionTracks": []any{map[string]any{"baseUrl": "https://c.example/timedtext?v=1", "languageCode": "en"}}}},
	}
}

func TestSignatureAndThrottleAreComputedByThePlayerScript(t *testing.T) {
	srv := server(t, okPlayer())
	u, _ := url.Parse("https://youtu.be/dQw4w9WgXcQ")
	ctx := plugin.WithOption(context.Background(), "media", "all")
	exp, err := hoster(srv).Expand(ctx, http.DefaultClient, u)
	if err != nil {
		t.Fatal(err)
	}
	var video, audio, thumb, sub, muxed *plugin.Resolved
	for _, it := range exp.Items {
		switch it.Kind {
		case plugin.KindVideo:
			video = it
		case plugin.KindAudio:
			audio = it
		case plugin.KindImage:
			thumb = it
		case plugin.KindSubtitle:
			sub = it
		case plugin.KindMuxed:
			muxed = it
		}
	}
	if video == nil || audio == nil || thumb == nil || sub == nil || muxed == nil {
		t.Fatalf("items: %+v", exp.Items)
	}
	if len(exp.Items) != 5 {
		t.Errorf("DRM stream and missing maxres thumbnail must be skipped, got %d items", len(exp.Items))
	}
	vu, _ := url.Parse(video.URL)
	if vu.Query().Get("sig") != "cedfba" || vu.Query().Get("n") != "cba" {
		t.Errorf("video url %s", video.URL)
	}
	mu, _ := url.Parse(muxed.URL)
	if mu.Query().Get("n") != "zyx" {
		t.Errorf("muxed url %s", muxed.URL)
	}
	if !strings.Contains(sub.URL, "fmt=vtt") || !strings.HasSuffix(thumb.URL, "hqdefault.jpg") {
		t.Errorf("sub %s thumb %s", sub.URL, thumb.URL)
	}
	if video.Size != 5000 || audio.Size != 300 {
		t.Errorf("sizes: %+v %+v", video, audio)
	}
	if video.Disabled || audio.Disabled || !muxed.Disabled {
		t.Errorf("1080p video with audio beats the 360p file with sound: muxed off=%v video off=%v audio off=%v", muxed.Disabled, video.Disabled, audio.Disabled)
	}
}

func TestResolveGivesTheBestPlayableFile(t *testing.T) {
	srv := server(t, okPlayer())
	u, _ := url.Parse("https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=PL1")
	r, err := hoster(srv).Resolve(context.Background(), http.DefaultClient, u)
	if err != nil || r.Kind != plugin.KindMuxed || r.Disabled || !strings.Contains(r.URL, "n=zyx") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestUnavailableVideosReportYouTubesReason(t *testing.T) {
	srv := server(t, map[string]any{"playabilityStatus": map[string]any{"status": "ERROR", "reason": "Video unavailable"}})
	u, _ := url.Parse("https://youtu.be/dQw4w9WgXcQ")
	_, err := hoster(srv).Resolve(context.Background(), http.DefaultClient, u)
	if err == nil || !strings.Contains(err.Error(), "Video unavailable") {
		t.Fatalf("%v", err)
	}
}

func TestMatchesSingleVideosOnly(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ": true,
		"https://youtu.be/dQw4w9WgXcQ":                true,
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":  true,
		"https://www.youtube.com/embed/dQw4w9WgXcQ":   true,
		"https://www.youtube.com/playlist?list=PL1":   false,
		"https://www.youtube.com/@channel":            false,
		"https://example.org/watch?v=dQw4w9WgXcQ":     false,
		"https://www.youtube.com/watch?v=short":       false,
	} {
		u, _ := url.Parse(raw)
		if h.Matches(u) != want {
			t.Errorf("%s: want %v", raw, want)
		}
	}
}

func TestStaticPlayerWithoutHelpersFailsCleanly(t *testing.T) {
	p := newPlayer("nothing here")
	if _, err := p.Signature("abc"); err == nil {
		t.Error("signature")
	}
	if _, err := p.Throttle("abc"); err == nil {
		t.Error("throttle")
	}
}

func TestPlayerPullsInMissingHelperVariables(t *testing.T) {
	p := newPlayer(`var Zz="a,b,c".split(",");
Qq=function(a){a=a.split("");a.push(Zz[1]);return a.join("")};
`)
	got, err := p.Signature("xy")
	if err != nil || got != "xyb" {
		t.Fatalf("%q %v", got, err)
	}
}
