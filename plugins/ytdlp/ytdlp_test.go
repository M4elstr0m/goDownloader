package ytdlp

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"godownloader/plugin"
)

const sample = `{"id":"abc","title":"My: Clip/Name","is_live":false,
"formats":[
 {"format_id":"18","ext":"mp4","vcodec":"avc1","acodec":"mp4a","width":640,"height":360,"tbr":500,"url":"https://cdn.example/18.mp4","protocol":"https","filesize":1000},
 {"format_id":"22","ext":"mp4","vcodec":"avc1","acodec":"mp4a","width":1280,"height":720,"tbr":1500,"url":"https://cdn.example/22.mp4","protocol":"https","filesize_approx":5000,"http_headers":{"Referer":"https://site.example/","Accept-Encoding":"gzip"}},
 {"format_id":"137","ext":"mp4","vcodec":"avc1","acodec":"none","width":1920,"height":1080,"tbr":4000,"url":"https://cdn.example/137.mp4","protocol":"https"},
 {"format_id":"140","ext":"m4a","vcodec":"none","acodec":"mp4a","abr":128,"url":"https://cdn.example/140.m4a","protocol":"https"},
 {"format_id":"hls-720","ext":"mp4","vcodec":"avc1","acodec":"mp4a","height":720,"url":"https://cdn.example/m.m3u8","protocol":"m3u8_native"},
 {"format_id":"dash","ext":"mp4","vcodec":"avc1","acodec":"none","url":"https://cdn.example/seg","protocol":"http_dash_segments"},
 {"format_id":"sb","ext":"mhtml","vcodec":"none","acodec":"none","url":"https://cdn.example/sb","protocol":"mhtml"}
],
"thumbnails":[{"url":"https://img.example/small.jpg","width":120,"height":90},{"url":"https://img.example/big.jpg","width":1280,"height":720},{"url":"https://img.example/mid.jpg","width":640,"height":480},{"url":"javascript:alert(1)","width":9999,"height":9999}],
"subtitles":{"fr":[{"ext":"json3","url":"https://s.example/fr.json"},{"ext":"vtt","url":"https://s.example/fr.vtt"}],"en":[{"ext":"vtt","url":"https://s.example/en.vtt"}]}}`

func TestStreamsKeepOnlyWhatCanBeFetchedAndSplitKinds(t *testing.T) {
	title, streams, err := Streams([]byte(sample))
	if err != nil || title != "My: Clip/Name" {
		t.Fatalf("%q %v", title, err)
	}
	kinds := map[string]int{}
	for _, s := range streams {
		kinds[s.Kind]++
		if strings.HasPrefix(s.URL, "javascript:") || s.ID == "dash" || s.ID == "sb" {
			t.Fatalf("a stream that cannot be fetched was kept: %+v", s)
		}
	}
	if kinds[plugin.KindMuxed] != 3 || kinds[plugin.KindVideo] != 1 || kinds[plugin.KindAudio] != 1 || kinds[plugin.KindImage] != 2 || kinds[plugin.KindSubtitle] != 2 {
		t.Fatalf("%v", kinds)
	}
	for _, s := range streams {
		if s.ID == "22" && (s.Header.Get("Referer") != "https://site.example/" || s.Header.Get("Accept-Encoding") != "" || s.Size != 5000) {
			t.Fatalf("%+v", s)
		}
	}
}

func TestBuildExpansionEnablesOnlyTheBestAndNamesTheFiles(t *testing.T) {
	_, streams, _ := Streams([]byte(sample))
	exp := plugin.BuildExpansion("My: Clip/Name", streams)
	var on []string
	names := map[string]bool{}
	for _, it := range exp.Items {
		if names[it.Name] {
			t.Fatalf("duplicate name %q", it.Name)
		}
		names[it.Name] = true
		if strings.ContainsAny(it.Name, "/:") {
			t.Fatalf("unsafe file name %q", it.Name)
		}
		if it.Source == "" || it.Source != it.URL {
			t.Fatalf("each stream needs its own source: %+v", it)
		}
		if !it.Disabled {
			on = append(on, it.Name)
		}
	}
	if len(on) != 2 || !strings.Contains(on[0], "[1080p video only]") || !strings.Contains(on[1], "[audio") {
		t.Fatalf("a better video-only file wins over the muxed one and comes with the best audio: %v", on)
	}
	if exp.Items[0].Kind != plugin.KindMuxed {
		t.Fatalf("muxed files come first: %+v", exp.Items[0])
	}
	var names2 []string
	for _, it := range exp.Items {
		names2 = append(names2, it.Name)
	}
	joined := strings.Join(names2, "\n")
	for _, want := range []string{"[1080p video only].mp4", "[audio 128k].m4a", "[thumbnail 1280x720].jpg", "[subtitles fr].vtt"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in\n%s", want, joined)
		}
	}
}

func TestVideoAndAudioAreBothOnWhenNothingHasBoth(t *testing.T) {
	exp := plugin.BuildExpansion("x", []plugin.Stream{
		{Kind: plugin.KindVideo, Height: 1080, URL: "https://a/v1.mp4"}, {Kind: plugin.KindVideo, Height: 480, URL: "https://a/v2.mp4"},
		{Kind: plugin.KindAudio, Bitrate: 128000, URL: "https://a/a1.m4a"}, {Kind: plugin.KindAudio, Bitrate: 48000, URL: "https://a/a2.m4a"},
	})
	on := 0
	for _, it := range exp.Items {
		if !it.Disabled {
			on++
			if !strings.Contains(it.Name, "1080p") && !strings.Contains(it.Name, "128k") {
				t.Fatalf("the best of each kind must be on: %s", it.Name)
			}
		}
	}
	if on != 2 {
		t.Fatalf("%d on", on)
	}
}

func TestHosterUsesTheExtractorOnlyForKnownSitesAndWhenInstalled(t *testing.T) {
	h := &Hoster{Have: func() bool { return true }, Run: func(ctx context.Context, page string) ([]byte, error) {
		if page != "https://www.youtube.com/watch?v=abc" {
			t.Fatalf("unexpected page %q", page)
		}
		return []byte(sample), nil
	}}
	yt, _ := url.Parse("https://www.youtube.com/watch?v=abc")
	other, _ := url.Parse("https://example.org/video")
	if !h.Matches(yt) || h.Matches(other) {
		t.Fatal("host matching")
	}
	missing := &Hoster{Have: func() bool { return false }}
	if missing.Matches(yt) {
		t.Fatal("the plugin must stay out of the way when yt-dlp is not installed")
	}
	single, err := h.Resolve(context.Background(), nil, yt)
	if err != nil || !strings.Contains(single.Name, "[720p]") {
		t.Fatalf("%+v %v", single, err)
	}
	if exp, err := h.Expand(context.Background(), nil, yt); err != nil || exp != nil {
		t.Fatalf("without the option every format must not be offered: %v %v", exp, err)
	}
	exp, err := h.Expand(plugin.WithOption(context.Background(), "media", "all"), nil, yt)
	if err != nil || len(exp.Items) < 8 {
		t.Fatalf("%v %v", err, exp)
	}
	if _, _, err := Streams([]byte(`{"is_live":true}`)); err == nil {
		t.Fatal("live stream accepted")
	}
	if _, _, err := Streams([]byte(`{"title":"x","formats":[{"url":"https://a/b","protocol":"http_dash_segments","vcodec":"avc1","acodec":"none"}]}`)); err == nil {
		t.Fatal("a page with only segmented streams must say so")
	}
}
