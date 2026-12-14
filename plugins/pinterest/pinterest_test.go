package pinterest

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"godownloader/engine"
	"godownloader/plugin"
)

func page(pinJSON string, id string) string {
	return `<html><head></head><body><script id="__PWS_INITIAL_PROPS__" type="application/json">{"initialReduxState":{"pins":{"` + id + `":` + pinJSON + `}}}</script></body></html>`
}

const imagePin = `{"id":"111","title":"Gold <watch> / bracelet","description":"Content + Care","link":"http://shop.example/item","created_at":"Wed, 02 Dec 2026 03:09:38 +0000",
"images":{"60x60":{"width":60,"height":60,"url":"https://i.pinimg.com/60x60/a.jpg"},"736x":{"width":736,"height":900,"url":"https://i.pinimg.com/736x/a.jpg"},"orig":{"width":2000,"height":2400,"url":"https://i.pinimg.com/originals/a.jpg"}},
"videos":null,"pinner":{"username":"pinterest","full_name":"Pinterest","profile_url":"https://www.pinterest.com/pinterest/","follower_count":6275964,"about":"Find your reason"},
"closeup_attribution":{"username":"urbanoutfitters","full_name":"Urban Outfitters"},"board":{"name":"Watches","url":"/pinterest/watches/"},
"comment_count":3,"repin_count":2,"reaction_counts":{"1":1},"aggregated_pin_data":{"aggregated_stats":{"saves":8}},"rich_metadata":{"title":"Shop page","site_name":"Urban"}}`

const videoPin = `{"id":"222","title":"","description":"","images":{"orig":{"width":1080,"height":1920,"url":"https://i.pinimg.com/originals/v.jpg"}},
"videos":{"video_list":{"V_HLSV4":{"width":1080,"height":1920,"url":"https://v1.pinimg.com/videos/mc/hls/e2/c6/x.m3u8"},"V_480P":{"width":480,"height":852,"url":"https://v1.pinimg.com/videos/mc/720p/e2/c6/small.mp4"},"V_720P":{"width":1080,"height":1920,"url":"https://v1.pinimg.com/videos/mc/720p/e2/c6/x.mp4"}}},
"pinner":{"username":"someone","full_name":"Some One"},"comment_count":0}`

func site(t *testing.T, id, pinJSON string) *url.URL {
	mux := http.NewServeMux()
	mux.HandleFunc("/pin/"+id+"/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, page(pinJSON, id)) })
	mux.HandleFunc("/short", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/pin/"+id+"/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/pin/gone/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/pin/nodata/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, page(`{"id":"nodata"}`, "nodata")) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL + "/pin/" + id + "/")
	return u
}

func TestImagePinGivesTheOriginalAndAMetadataFile(t *testing.T) {
	u := site(t, "111", imagePin)
	exp, err := New().Expand(context.Background(), http.DefaultClient, u)
	if err != nil || len(exp.Items) != 2 || exp.Package != "Pinterest pinterest" {
		t.Fatalf("%+v %v", exp, err)
	}
	img, txt := exp.Items[0], exp.Items[1]
	if img.URL != "https://i.pinimg.com/originals/a.jpg" || img.Kind != plugin.KindImage || img.Name != "Gold watch bracelet [111].jpg" && !strings.HasSuffix(img.Name, "[111].jpg") {
		t.Fatalf("%+v", img)
	}
	if !strings.HasSuffix(txt.Name, "[111].txt") || strings.ContainsAny(txt.Name, "<>/") {
		t.Fatalf("%+v", txt)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(txt.URL, "data:text/plain;charset=utf-8;base64,"))
	meta := string(raw)
	for _, want := range []string{"Title: Gold <watch> / bracelet", "Description: Content + Care", "Author: Pinterest", "Author username: pinterest", "Author followers: 6275964", "Original poster username: urbanoutfitters", "Board: Watches", "Board address: https://www.pinterest.com/pinterest/watches/", "Saves: 8", "Repins: 2", "Comments: 3", "Reactions: 1=1", "Link on the pin: http://shop.example/item", "Media size: 2000x2400", "not downloaded"} {
		if !strings.Contains(meta, want) {
			t.Errorf("metadata misses %q:\n%s", want, meta)
		}
	}
	r, err := New().Resolve(context.Background(), http.DefaultClient, u)
	if err != nil || r.URL != img.URL {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestVideoPinPrefersTheBiggestMP4AndFallsBackToHLS(t *testing.T) {
	exp, err := New().Expand(context.Background(), http.DefaultClient, site(t, "222", videoPin))
	if err != nil || exp.Items[0].URL != "https://v1.pinimg.com/videos/mc/720p/e2/c6/x.mp4" || exp.Items[0].Kind != plugin.KindVideo || exp.Items[0].Name != "pin [222].mp4" {
		t.Fatalf("%+v %v", exp, err)
	}
	hlsOnly := strings.Replace(strings.Replace(videoPin, `"V_480P"`, `"V_X"`, 1), `https://v1.pinimg.com/videos/mc/720p/e2/c6/x.mp4`, `https://v1.pinimg.com/videos/mc/720p/e2/c6/x.m3u8`, 1)
	hlsOnly = strings.Replace(hlsOnly, `/small.mp4`, `/small.m3u8`, 1)
	exp, err = New().Expand(context.Background(), http.DefaultClient, site(t, "222", hlsOnly))
	if err != nil || !strings.HasSuffix(exp.Items[0].Name, ".ts") || !strings.Contains(exp.Items[0].URL, ".m3u8") {
		t.Fatalf("%+v %v", exp.Items[0], err)
	}
}

func TestShortLinksFollowTheRedirectAndErrorsAreClear(t *testing.T) {
	u := site(t, "111", imagePin)
	short, _ := url.Parse(strings.Replace(u.String(), "/pin/111/", "/short", 1))
	if r, err := New().Resolve(context.Background(), http.DefaultClient, short); err != nil || !strings.Contains(r.Name, "[111]") {
		t.Fatalf("%+v %v", r, err)
	}
	gone, _ := url.Parse(strings.Replace(u.String(), "/pin/111/", "/pin/gone/", 1))
	if _, err := New().Resolve(context.Background(), http.DefaultClient, gone); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("%v", err)
	}
	nodata, _ := url.Parse(strings.Replace(u.String(), "/pin/111/", "/pin/nodata/", 1))
	if _, err := New().Resolve(context.Background(), http.DefaultClient, nodata); err == nil || !strings.Contains(err.Error(), "private API") {
		t.Fatalf("%v", err)
	}
}

func TestDownloadWritesTheMetadataFileAndFetchesMedia(t *testing.T) {
	allowLoopbackHTTP = true
	defer func() { allowLoopbackHTTP = false }()
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "5000")
		if r.Method != http.MethodHead {
			w.Write([]byte(strings.Repeat("J", 5000)))
		}
	}))
	defer media.Close()
	exp, err := New().Expand(context.Background(), http.DefaultClient, site(t, "111", strings.Replace(imagePin, "https://i.pinimg.com/originals/a.jpg", media.URL+"/a.jpg", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if exp.Items[0].Size != 5000 {
		t.Fatalf("the media size should come from the server, got %d", exp.Items[0].Size)
	}
	dir := t.TempDir()
	var done int64
	for _, it := range exp.Items {
		dest := filepath.Join(dir, it.Name)
		if err := New().Download(context.Background(), http.DefaultClient, it, dest, nil, func(d, _ int64) { done = d }); err != nil {
			t.Fatalf("%s: %v", it.Name, err)
		}
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 2 {
		t.Fatalf("%v", files)
	}
	b, _ := os.ReadFile(filepath.Join(dir, exp.Items[1].Name))
	if !strings.Contains(string(b), "Author username: pinterest") || done == 0 {
		t.Fatalf("%s", b)
	}
	if img, _ := os.ReadFile(filepath.Join(dir, exp.Items[0].Name)); len(img) != 5000 {
		t.Fatalf("image size %d", len(img))
	}
}

func TestOnlyPinterestAddressesMatch(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://www.pinterest.com/pin/424605071146468118/":  true,
		"https://de.pinterest.com/pin/424605071146468118/":   true,
		"https://www.pinterest.co.uk/pin/424605071146468118": true,
		"https://pin.it/AbC123":                              true,
		"https://pinterest.evil.com/pin/424605071146468118/": false,
		"https://www.pinterest.com/pinterest/":               false,
		"https://example.org/pin/424605071146468118/":        false,
	} {
		u, _ := url.Parse(raw)
		if h.Matches(u) != want {
			t.Errorf("%s: want %v", raw, want)
		}
	}
}

type localHoster struct{ *Hoster }

func (localHoster) Matches(u *url.URL) bool { return true }

func TestEngineKeepsBothTheMediaAndTheMetadataLink(t *testing.T) {
	u := site(t, "111", imagePin)
	reg := &plugin.Registry{}
	reg.Register(localHoster{New()})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir(), MaxParallel: 1, Chunks: 1}, Registry: reg})
	links := e.Grab(context.Background(), []string{u.String()}, engine.Options{})
	if len(links) != 2 || links[0].Kind != plugin.KindImage || links[1].Kind != "text" || links[0].Package != links[1].Package {
		t.Fatalf("%+v", links)
	}
}

const structuredPage = `<html><head>
<script data-test-id="leaf-snippet" type="application/ld+json">{"@type":"SocialMediaPosting","author":{"@type":"Person","name":"Blume Animation Studio","alternateName":"codeanimationstudio","url":"https://fr.pinterest.com/codeanimationstudio"},"headline":"After Effects Pixel","articleBody":"17 янв. 2026 г. — Watch Dogs 2 Style Dither Effect | After Effects\n#watchdogs2","image":"https://i.pinimg.com/originals/3c/c0/f1/3cc0f1a80261ad43879d2cd29d6a4b87.jpg","datePublished":"2026-01-17T08:12:39.000Z","sharedContent":{"@type":"WebPage","url":"https://www.instagram.com/reel/DTlgzuDCBJt/"},"interactionStatistic":[{"@type":"InteractionCounter","interactionType":{"@type":"https://schema.org/LikeAction"},"userInteractionCount":608}]}</script>
<script data-test-id="video-snippet" type="application/ld+json">{"@type":"VideoObject","commentCount":4,"duration":"PT9S","width":"720 px","height":"1280 px","contentUrl":"https://v1.pinimg.com/videos/iht/expMp4/05/eb/x_720w.mp4","interactionStatistic":[{"@type":"InteractionCounter","interactionType":{"@type":"https://schema.org/WatchAction"},"userInteractionCount":42876},{"@type":"InteractionCounter","interactionType":{"@type":"https://schema.org/ShareAction"},"userInteractionCount":317}],"creator":{"@type":"Person","name":"Blume Animation Studio","alternateName":"codeanimationstudio","interactionStatistic":[{"@type":"InteractionCounter","interactionType":{"@type":"https://schema.org/FollowAction"},"userInteractionCount":107}]},"keywords":"Watch Dogs Gif, Pixel"}</script>
</head><body><script>var u=["https://v1.pinimg.com/videos/iht/hevcMp4V3/05/eb/x_720w.mp4","https://v1.pinimg.com/videos/iht/expMp4/05/eb/x_240w.mp4","https://v1.pinimg.com/videos/iht/expMp4/05/eb/x_720w.mp4"]</script></body></html>`

func TestNewerPagesAreReadFromTheStructuredData(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/pin/922463936189028126/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, structuredPage) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/pin/922463936189028126/")
	exp, err := New().Expand(context.Background(), http.DefaultClient, u)
	if err != nil || len(exp.Items) != 2 {
		t.Fatalf("%+v %v", exp, err)
	}
	if exp.Items[0].URL != "https://v1.pinimg.com/videos/iht/expMp4/05/eb/x_720w.mp4" || exp.Items[0].Kind != plugin.KindVideo || exp.Package != "Pinterest codeanimationstudio" {
		t.Fatalf("%+v", exp.Items[0])
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(exp.Items[1].URL, "data:text/plain;charset=utf-8;base64,"))
	for _, want := range []string{"Description: Watch Dogs 2 Style Dither Effect | After Effects\n#watchdogs2", "Author: Blume Animation Studio", "Author followers: 107", "Created: 2026-01-17", "Saves: 608", "Comments: 4", "Views: 42876", "Shares: 317", "Duration: PT9S", "Keywords: Watch Dogs Gif, Pixel", "Link on the pin: https://www.instagram.com/reel/DTlgzuDCBJt/", "Media size: 720x1280"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("metadata misses %q:\n%s", want, raw)
		}
	}
}
