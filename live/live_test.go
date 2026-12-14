//go:build live

package live

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/all"
)

const (
	ovhFile    = "https://proof.ovh.net/files/1Mb.dat"
	githubFile = "https://raw.githubusercontent.com/git/git/master/README.md"
	nasaItem   = "https://archive.org/details/NIX-PIA02291"
	hlsList    = "https://devstreaming-cdn.apple.com/videos/streaming/examples/bipbop_4x3/gear1/prog_index.m3u8"
	gofileLink = "https://gofile.io/d/PkOMBAOI"
	gofileMD5  = "bbc6ce0f41f7a638f8cb0a8a9d3f696f"
)

func fetch(t *testing.T, url string) []byte {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Skipf("network unavailable: %v", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newEngine(t *testing.T, dir string, settings engine.Settings) *engine.Engine {
	settings.DownloadDir = dir
	if settings.MaxParallel == 0 {
		settings.MaxParallel = 2
	}
	if settings.Chunks == 0 {
		settings.Chunks = 4
	}
	return engine.New(engine.Config{Settings: settings, Registry: all.Registry(), StatePath: filepath.Join(dir, "queue.json")})
}

func waitIdle(t *testing.T, e *engine.Engine, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	if err := e.WaitIdle(ctx); err != nil {
		t.Fatalf("still busy after %v: %+v", d, e.Links())
	}
}

func grabAll(t *testing.T, e *engine.Engine, ctx context.Context, urls ...string) []engine.Link {
	t.Helper()
	got := e.Grab(ctx, urls, engine.Options{})
	var ids []int
	for _, l := range got {
		if !l.Online {
			t.Fatalf("%s is offline: %s", l.URL, l.Error)
		}
		ids = append(ids, l.ID)
	}
	if err := e.Commit(ids, true); err != nil {
		t.Fatal(err)
	}
	return got
}

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func TestRealHTTPFilesDownloadAndMatchAnIndependentFetch(t *testing.T) {
	for _, url := range []string{githubFile, ovhFile} {
		want := fetch(t, url)
		dir := t.TempDir()
		e := newEngine(t, dir, engine.Settings{})
		ctx, cancel := context.WithCancel(context.Background())
		e.Start(ctx)
		links := grabAll(t, e, ctx, url)
		if links[0].Size != int64(len(want)) {
			t.Errorf("%s: resolved size %d, real size %d", url, links[0].Size, len(want))
		}
		waitIdle(t, e, 60*time.Second)
		l := e.Links()[0]
		if l.State != engine.Finished {
			t.Fatalf("%s: %+v", url, l)
		}
		got, _ := os.ReadFile(l.Dest)
		if sha(got) != sha(want) {
			t.Errorf("%s: content differs from an independent download", url)
		}
		cancel()
	}
}

func TestRealStopAndResumeOnARealServer(t *testing.T) {
	want := fetch(t, ovhFile)
	dir := t.TempDir()
	settings := engine.Settings{Chunks: 4, SpeedLimitOn: true, SpeedLimit: 150 << 10, MaxParallel: 1}
	e := newEngine(t, dir, settings)
	ctx, cancel := context.WithCancel(context.Background())
	e.Start(ctx)
	links := grabAll(t, e, ctx, ovhFile)

	deadline := time.Now().Add(60 * time.Second)
	var stoppedAt int64
	for {
		l := e.Links()[0]
		if l.Done > 200_000 {
			stoppedAt = l.Done
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no progress: %+v", l)
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.StopAll()
	for e.Links()[0].State == engine.Downloading {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	part := links[0].Dest + ".part"
	if fi, err := os.Stat(part); err != nil || fi.Size() == 0 {
		t.Fatalf("partial file missing after stop: %v", err)
	}
	t.Logf("stopped after %d of %d bytes", stoppedAt, len(want))

	settings.SpeedLimitOn = false
	again := newEngine(t, dir, settings)
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	again.Start(ctx2)
	waitIdle(t, again, 90*time.Second)
	l := again.Links()[0]
	if l.State != engine.Finished {
		t.Fatalf("%+v", l)
	}
	got, _ := os.ReadFile(l.Dest)
	if !bytes.Equal(got, want) {
		t.Fatal("resumed file differs from the real file")
	}
}

func TestRealArchiveOrgItem(t *testing.T) {
	dir := t.TempDir()
	e := newEngine(t, dir, engine.Settings{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	links := grabAll(t, e, ctx, nasaItem)
	if len(links) != 1 || links[0].Name != "PIA02291.jpg" || links[0].Plugin != "archive.org" {
		t.Fatalf("%+v", links)
	}
	waitIdle(t, e, 60*time.Second)
	l := e.Links()[0]
	b, _ := os.ReadFile(l.Dest)
	if l.State != engine.Finished || len(b) != 3037 || !bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}) {
		t.Fatalf("%+v size=%d", l, len(b))
	}
}

func TestRealGoFileUploadedByTheMaintainersTestRun(t *testing.T) {
	dir := t.TempDir()
	e := newEngine(t, dir, engine.Settings{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	got := e.Grab(ctx, []string{gofileLink}, engine.Options{})
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	if !got[0].Online {
		t.Skipf("the test file is gone or GoFile rejected us: %s", got[0].Error)
	}
	if got[0].Plugin != "gofile" || got[0].Name != "livefile.txt" || got[0].Size != 40527 {
		t.Fatalf("%+v", got[0])
	}
	e.Commit([]int{got[0].ID}, true)
	waitIdle(t, e, 60*time.Second)
	l := e.Links()[0]
	b, _ := os.ReadFile(l.Dest)
	if l.State != engine.Finished || fmt.Sprintf("%x", md5.Sum(b)) != gofileMD5 {
		t.Fatalf("%+v md5=%x", l, md5.Sum(b))
	}
}

func TestRealHLSPlaylist(t *testing.T) {
	dir := t.TempDir()
	e := newEngine(t, dir, engine.Settings{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	links := grabAll(t, e, ctx, hlsList)
	if links[0].Plugin != "hls" || !strings.HasSuffix(links[0].Name, ".ts") {
		t.Fatalf("%+v", links[0])
	}
	waitIdle(t, e, 120*time.Second)
	l := e.Links()[0]
	b, _ := os.ReadFile(l.Dest)
	if l.State != engine.Finished || len(b) < 100_000 || b[0] != 0x47 {
		t.Fatalf("%+v size=%d first=%x", l, len(b), b[:1])
	}
}

func TestRealFTPDownloadFromAGNUMirror(t *testing.T) {
	const ftpURL = "ftp://ftp.gnu.org/gnu/hello/hello-2.12.1.tar.gz"
	dir := t.TempDir()
	e := newEngine(t, dir, engine.Settings{SpeedLimitOn: true, SpeedLimit: 300 << 10})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	links := grabAll(t, e, ctx, ftpURL)
	if links[0].Plugin != "ftp" || links[0].Size != 1033297 {
		t.Fatalf("%+v", links[0])
	}
	deadline := time.Now().Add(60 * time.Second)
	for e.Links()[0].Done < 150_000 {
		if time.Now().After(deadline) {
			t.Fatalf("no progress %+v", e.Links()[0])
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.StopAll()
	for e.Links()[0].State == engine.Downloading {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	fi, err := os.Stat(links[0].Dest + ".part")
	if err != nil || fi.Size() == 0 || fi.Size() >= 1033297 {
		t.Fatalf("partial file: %v %v", fi, err)
	}
	t.Logf("stopped with %d bytes on disk", fi.Size())

	again := newEngine(t, dir, engine.Settings{})
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	again.Start(ctx2)
	waitIdle(t, again, 90*time.Second)
	l := again.Links()[0]
	b, _ := os.ReadFile(l.Dest)
	if l.State != engine.Finished || len(b) != 1033297 || b[0] != 0x1f || b[1] != 0x8b {
		t.Fatalf("%+v size=%d", l, len(b))
	}
}

func TestRealWebPageWithAnHTML5Video(t *testing.T) {
	const page = "https://www.w3schools.com/html/html5_video.asp"
	dir := t.TempDir()
	e := newEngine(t, dir, engine.Settings{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := e.Grab(ctx, []string{page}, engine.Options{})
	var names []string
	var movie *engine.Link
	for i, l := range got {
		names = append(names, l.Name)
		if l.Name == "mov_bbb.mp4" && l.Online {
			movie = &got[i]
		}
	}
	if movie == nil {
		t.Skipf("the sample video was not found on the page (page changed?): %v", names)
	}
	e.Start(ctx)
	e.Commit([]int{movie.ID}, true)
	waitIdle(t, e, 60*time.Second)
	b, _ := os.ReadFile(movie.Dest)
	if len(b) < 100_000 || !bytes.Contains(b[:64], []byte("ftyp")) {
		t.Fatalf("not an mp4: %d bytes", len(b))
	}
}

func TestRealPublicPlayerMetadataResolves(t *testing.T) {
	for _, tc := range []struct{ url, plugin string }{
		{"https://www.dailymotion.com/video/x9yfz8u", "dailymotion"},
		{"https://vimeo.com/76979871", "vimeo"},
	} {
		e := newEngine(t, t.TempDir(), engine.Settings{})
		got := e.Grab(context.Background(), []string{tc.url}, engine.Options{})
		if len(got) != 1 || got[0].Plugin != tc.plugin || !got[0].Online || got[0].Name == "" || got[0].Direct == "" {
			t.Errorf("%s: %+v", tc.url, got)
			continue
		}
		t.Logf("%s resolved to %q via %s", tc.plugin, got[0].Name, got[0].Direct[:40])
	}
}

func TestRealImgurAlbumEndpointAnswersCleanlyForUnknownIDs(t *testing.T) {
	e := newEngine(t, t.TempDir(), engine.Settings{})
	got := e.Grab(context.Background(), []string{"https://imgur.com/a/zzzzzzz"}, engine.Options{})
	if len(got) != 1 || got[0].Online || got[0].Error == "" {
		t.Fatalf("an unknown album must show an error: %+v", got)
	}
}

func TestLiveMediaCCCRecipe(t *testing.T) {
	var feed struct {
		Events []struct {
			Slug string `json:"slug"`
		} `json:"events"`
	}
	raw := fetch(t, "https://media.ccc.de/public/events/recent")
	if err := json.Unmarshal(raw, &feed); err != nil || len(feed.Events) == 0 {
		t.Skipf("no event list: %v", err)
	}
	page := "https://media.ccc.de/v/" + feed.Events[0].Slug
	h, u, err := all.Registry().Find(page)
	if err != nil {
		t.Fatal(err)
	}
	if h.Name() != "recipes" {
		t.Fatalf("handled by %s", h.Name())
	}
	exp, err := h.(interface {
		Expand(context.Context, *http.Client, *url.URL) (*plugin.Expansion, error)
	}).Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp == nil || len(exp.Items) == 0 {
		t.Fatalf("%+v %v", exp, err)
	}
	req, _ := http.NewRequest("GET", exp.Items[0].URL, nil)
	req.Header.Set("Range", "bytes=0-1023")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != 206 && resp.StatusCode != 200 || len(head) != 1024 || bytes.HasPrefix(bytes.TrimSpace(head), []byte("<")) {
		t.Fatalf("not a media file: %d %q", resp.StatusCode, head[:40])
	}
	if exp.Package == "" || !strings.HasPrefix(exp.Items[0].URL, "https://cdn.media.ccc.de/") {
		t.Fatalf("%+v", exp)
	}
}

func TestLivePeerTubeRecipe(t *testing.T) {
	var feed struct {
		Data []struct {
			UUID string `json:"uuid"`
		} `json:"data"`
	}
	raw := fetch(t, "https://peertube.tv/api/v1/videos?count=8&sort=-publishedAt&nsfw=false")
	if err := json.Unmarshal(raw, &feed); err != nil || len(feed.Data) == 0 {
		t.Skipf("no video list: %v", err)
	}
	var last string
	for _, v := range feed.Data {
		page := "https://peertube.tv/w/" + v.UUID
		h, u, err := all.Registry().Find(page)
		if err != nil {
			t.Fatal(err)
		}
		if h.Name() != "recipes" {
			t.Fatalf("handled by %s", h.Name())
		}
		exp, err := h.(interface {
			Expand(context.Context, *http.Client, *url.URL) (*plugin.Expansion, error)
		}).Expand(context.Background(), http.DefaultClient, u)
		if err != nil || exp == nil || len(exp.Items) != 1 {
			last = fmt.Sprintf("%+v %v", exp, err)
			continue
		}
		it := exp.Items[0]
		if !strings.HasSuffix(it.Name, ".mp4") || !strings.Contains(it.Name, "peertube_tv") {
			t.Fatalf("name %q", it.Name)
		}
		req, _ := http.NewRequest("GET", it.URL, nil)
		req.Header.Set("Range", "bytes=0-1023")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			last = err.Error()
			continue
		}
		head, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
		if (resp.StatusCode == 206 || resp.StatusCode == 200) && len(head) >= 512 && !bytes.Contains(head[:64], []byte("<html")) {
			return
		}
		last = fmt.Sprintf("%s: %d %q", v.UUID, resp.StatusCode, head[:min(40, len(head))])
	}
	t.Fatalf("none of the %d newest videos could be fetched, last: %s", len(feed.Data), last)
}

func TestLiveDanbooruRecipe(t *testing.T) {
	reg := all.Registry()
	page := "https://danbooru.donmai.us/posts?tags=rating%3Ag"
	h, u, err := reg.Find(page)
	if err != nil || h.Name() != "recipes" {
		t.Fatalf("%v %v", h, err)
	}
	exp, err := h.(interface {
		Expand(context.Context, *http.Client, *url.URL) (*plugin.Expansion, error)
	}).Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp == nil || len(exp.Links) < 20 {
		t.Skipf("site refused or changed: %v", err)
	}
	h2, u2, err := reg.Find(exp.Links[0])
	if err != nil || h2.Name() != "recipes" {
		t.Fatalf("%v %v", h2, err)
	}
	one, err := h2.(interface {
		Expand(context.Context, *http.Client, *url.URL) (*plugin.Expansion, error)
	}).Expand(context.Background(), http.DefaultClient, u2)
	if err != nil || len(one.Items) != 1 || !strings.Contains(one.Items[0].URL, "donmai.us") {
		t.Fatalf("%+v %v", one, err)
	}
}

func TestLiveWallhavenRecipe(t *testing.T) {
	var feed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	raw := fetch(t, "https://wallhaven.cc/api/v1/search?sorting=toplist&purity=100&page=1")
	if err := json.Unmarshal(raw, &feed); err != nil || len(feed.Data) == 0 {
		t.Skipf("no list: %v", err)
	}
	h, u, err := all.Registry().Find("https://wallhaven.cc/w/" + feed.Data[0].ID)
	if err != nil || h.Name() != "recipes" {
		t.Fatalf("%v %v", h, err)
	}
	exp, err := h.(interface {
		Expand(context.Context, *http.Client, *url.URL) (*plugin.Expansion, error)
	}).Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp == nil || len(exp.Items) != 1 || !strings.HasSuffix(exp.Items[0].Name, ".jpg") && !strings.HasSuffix(exp.Items[0].Name, ".png") {
		t.Fatalf("%+v %v", exp, err)
	}
	req, _ := http.NewRequest("GET", exp.Items[0].URL, nil)
	req.Header.Set("Range", "bytes=0-15")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 16))
	if !(bytes.HasPrefix(head, []byte{0xff, 0xd8}) || bytes.HasPrefix(head, []byte("\x89PNG"))) {
		t.Fatalf("not an image: %x", head)
	}
}

func TestLiveStreamableRecipe(t *testing.T) {
	h, u, err := all.Registry().Find("https://streamable.com/moo")
	if err != nil || h.Name() != "recipes" {
		t.Fatalf("%v %v", h, err)
	}
	exp, err := h.(interface {
		Expand(context.Context, *http.Client, *url.URL) (*plugin.Expansion, error)
	}).Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp == nil || len(exp.Items) != 1 {
		t.Skipf("video gone or API changed: %v", err)
	}
	if !strings.HasPrefix(exp.Items[0].URL, "https://") || strings.Contains(exp.Items[0].URL, "https:https") || !strings.HasSuffix(exp.Items[0].Name, ".mp4") {
		t.Fatalf("%+v", exp.Items[0])
	}
	req, _ := http.NewRequest("GET", exp.Items[0].URL, nil)
	req.Header.Set("Range", "bytes=0-31")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 32))
	if len(head) < 12 || string(head[4:8]) != "ftyp" {
		t.Fatalf("not an mp4: %q", head)
	}
}

func TestLiveARDMediathekItem(t *testing.T) {
	var home struct {
		Widgets []struct {
			Teasers []struct {
				Links struct {
					Target struct {
						URL string `json:"href"`
					} `json:"target"`
				} `json:"links"`
				Type string `json:"type"`
				ID   string `json:"id"`
			} `json:"teasers"`
		} `json:"widgets"`
	}
	raw := fetch(t, "https://api.ardmediathek.de/page-gateway/pages/ard/home?embedded=true")
	if err := json.Unmarshal(raw, &home); err != nil {
		t.Skipf("home page unreadable: %v", err)
	}
	var itemID string
	for _, w := range home.Widgets {
		for _, tz := range w.Teasers {
			if tz.Type != "ondemand" {
				continue
			}
			href := tz.Links.Target.URL
			if i := strings.Index(href, "/item/"); i >= 0 {
				itemID = strings.SplitN(href[i+6:], "?", 2)[0]
				break
			}
		}
		if itemID != "" {
			break
		}
	}
	if itemID == "" {
		t.Skip("no on-demand teaser on the home page")
	}
	h, u, err := all.Registry().Find("https://www.ardmediathek.de/video/" + itemID)
	if err != nil || h.Name() != "ardmediathek" {
		t.Fatalf("%v %v", h, err)
	}
	exp, err := h.(interface {
		Expand(context.Context, *http.Client, *url.URL) (*plugin.Expansion, error)
	}).Expand(context.Background(), http.DefaultClient, u)
	if err != nil {
		t.Skipf("item not available here: %v", err)
	}
	if len(exp.Items) == 0 {
		t.Fatalf("no file: %+v", exp)
	}
	req, _ := http.NewRequest("GET", exp.Items[0].URL, nil)
	req.Header.Set("Range", "bytes=0-31")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 32))
	if len(head) < 12 || string(head[4:8]) != "ftyp" {
		t.Fatalf("not an mp4: %q", head)
	}
}
