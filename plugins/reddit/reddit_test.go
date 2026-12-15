package reddit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"godownloader/plugin"
)

type creds map[string]string

func (c creds) Credentials(h string) (string, string, bool) { v, ok := c[h]; return v, "", ok }

const mpd = `<MPD><Period><AdaptationSet contentType="video"><Representation height="480" bandwidth="1"><BaseURL>DASH_480.mp4</BaseURL></Representation><Representation height="720" bandwidth="2"><BaseURL>DASH_720.mp4</BaseURL></Representation></AdaptationSet><AdaptationSet contentType="audio"><Representation><BaseURL>DASH_AUDIO_128.mp4</BaseURL></Representation></AdaptationSet></Period></MPD>`

func server(t *testing.T, posts map[string]map[string]any, tokens *int32) (*Hoster, context.Context) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/access_token", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(tokens, 1)
		user, _, _ := r.BasicAuth()
		r.ParseForm()
		if user != "myclient" || !strings.HasSuffix(r.Form.Get("grant_type"), "installed_client") || r.Form.Get("device_id") == "" || !strings.HasPrefix(r.Header.Get("User-Agent"), "godownloader") {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"access_token":"tok","expires_in":86400}`))
	})
	mux.HandleFunc("/comments/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "bearer tok" {
			w.WriteHeader(403)
			return
		}
		p, ok := posts[strings.TrimPrefix(r.URL.Path, "/comments/")]
		if !ok {
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode([]any{map[string]any{"data": map[string]any{"children": []any{map[string]any{"data": p}}}}, map[string]any{}})
	})
	mux.HandleFunc("/v/DASHPlaylist.mpd", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(mpd)) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	for _, p := range posts {
		if m, ok := p["media"].(map[string]any); ok {
			rv := m["reddit_video"].(map[string]any)
			rv["dash_url"] = srv.URL + "/v/DASHPlaylist.mpd"
			rv["fallback_url"] = srv.URL + "/v/DASH_720.mp4?source=fallback"
		}
	}
	return &Hoster{AuthBase: srv.URL, APIBase: srv.URL}, plugin.WithCredentials(context.Background(), creds{"reddit.com": "myclient"})
}

func u(s string) *url.URL { x, _ := url.Parse(s); return x }

func TestMatchesPostAddresses(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://www.reddit.com/r/pics/comments/abc123/a_title/": true,
		"https://old.reddit.com/r/pics/comments/abc123/":         true,
		"https://reddit.com/comments/abc123":                     true,
		"https://redd.it/abc123":                                 true,
		"https://www.reddit.com/r/pics/":                         false,
		"https://www.reddit.com/user/someone":                    false,
		"https://example.com/r/pics/comments/abc123/x":           false,
	} {
		if got := h.Matches(u(raw)); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}

func TestVideoPostGivesVideoAndAudioInOneGroup(t *testing.T) {
	var tokens int32
	h, ctx := server(t, map[string]map[string]any{"vid123": {
		"id": "vid123", "title": "A / clip", "subreddit": "videos",
		"media": map[string]any{"reddit_video": map[string]any{}},
	}}, &tokens)
	exp, err := h.Expand(ctx, http.DefaultClient, u("https://www.reddit.com/r/videos/comments/vid123/a_clip/"))
	if err != nil {
		t.Fatal(err)
	}
	if len(exp.Items) != 3 || exp.Items[0].Kind != plugin.KindVideo || exp.Items[2].Kind != plugin.KindAudio || exp.Items[0].Group != "vid123" || exp.Items[2].Group != "vid123" {
		t.Fatalf("%d items: %+v", len(exp.Items), exp.Items[0])
	}
	if exp.Items[0].Height != 720 || exp.Items[1].Height != 480 || exp.Items[0].Disabled || !exp.Items[1].Disabled {
		t.Fatalf("the sizes are offered best first and only the best starts on: %+v %+v", exp.Items[0], exp.Items[1])
	}
	if !strings.HasSuffix(exp.Items[2].URL, "/v/DASH_AUDIO_128.mp4") || strings.Contains(exp.Items[0].URL, "?") {
		t.Fatalf("%s %s", exp.Items[0].URL, exp.Items[2].URL)
	}
	if !strings.HasPrefix(exp.Package, "r") {
		t.Fatalf("package %q", exp.Package)
	}
	h.Expand(ctx, http.DefaultClient, u("https://www.reddit.com/r/videos/comments/vid123/a_clip/"))
	if tokens != 1 {
		t.Fatalf("the access token must be reused, asked %d times", tokens)
	}
}

func TestGalleryImagesAndCrosspostsAndLinks(t *testing.T) {
	var tokens int32
	h, ctx := server(t, map[string]map[string]any{
		"gal123": {"id": "gal123", "title": "Trip", "subreddit": "pics",
			"gallery_data":   map[string]any{"items": []any{map[string]any{"media_id": "m1"}, map[string]any{"media_id": "m2"}, map[string]any{"media_id": "gone"}}},
			"media_metadata": map[string]any{"m1": map[string]any{"status": "valid", "m": "image/jpg", "s": map[string]any{"u": "https://preview.redd.it/m1.jpg?width=1"}}, "m2": map[string]any{"status": "valid", "m": "image/png"}, "gone": map[string]any{"status": "failed"}}},
		"img123": {"id": "img123", "title": "Pic", "subreddit": "pics", "url_overridden_by_dest": "https://i.redd.it/abc.png"},
		"lnk123": {"id": "lnk123", "title": "Out", "subreddit": "pics", "url_overridden_by_dest": "https://imgur.com/a/xyz"},
		"txt123": {"id": "txt123", "title": "Text", "subreddit": "pics", "url": "https://www.reddit.com/r/pics/comments/txt123/"},
		"xpo123": {"id": "xpo123", "title": "Cross", "crosspost_parent_list": []any{map[string]any{"id": "orig", "title": "Original", "subreddit": "src", "url_overridden_by_dest": "https://i.redd.it/orig.jpg"}}},
	}, &tokens)
	g, err := h.Expand(ctx, http.DefaultClient, u("https://redd.it/gal123"))
	if err != nil || len(g.Items) != 2 || g.Items[0].URL != "https://i.redd.it/m1.jpg" || g.Items[1].URL != "https://i.redd.it/m2.png" || !strings.Contains(g.Items[1].Name, "02") {
		t.Fatalf("%v %+v", err, g)
	}
	i, err := h.Expand(ctx, http.DefaultClient, u("https://redd.it/img123"))
	if err != nil || len(i.Items) != 1 || i.Items[0].Kind != plugin.KindImage || !strings.HasSuffix(i.Items[0].Name, ".png") {
		t.Fatalf("%v %+v", err, i)
	}
	l, err := h.Expand(ctx, http.DefaultClient, u("https://redd.it/lnk123"))
	if err != nil || len(l.Items) != 0 || len(l.Optional) != 1 || l.Optional[0] != "https://imgur.com/a/xyz" {
		t.Fatalf("%v %+v", err, l)
	}
	if _, err := h.Expand(ctx, http.DefaultClient, u("https://redd.it/txt123")); err == nil {
		t.Fatal("a text post has nothing to download")
	}
	x, err := h.Expand(ctx, http.DefaultClient, u("https://redd.it/xpo123"))
	if err != nil || len(x.Items) != 1 || !strings.Contains(x.Items[0].URL, "orig.jpg") {
		t.Fatalf("%v %+v", err, x)
	}
	if _, err := h.Expand(ctx, http.DefaultClient, u("https://redd.it/nope1")); err == nil {
		t.Fatal("a missing post must fail")
	}
}

func TestWithoutAClientIDTheErrorSaysWhatToDo(t *testing.T) {
	_, err := New().Expand(context.Background(), http.DefaultClient, u("https://redd.it/abc123"))
	if err == nil || !strings.Contains(err.Error(), "Account Manager") {
		t.Fatalf("%v", err)
	}
}

func TestARefusedClientIDIsReported(t *testing.T) {
	var tokens int32
	h, _ := server(t, nil, &tokens)
	ctx := plugin.WithCredentials(context.Background(), creds{"reddit.com": "wrong"})
	if _, err := h.Expand(ctx, http.DefaultClient, u("https://redd.it/abc123")); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("%v", err)
	}
}
