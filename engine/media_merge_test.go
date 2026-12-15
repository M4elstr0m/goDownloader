package engine_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

type fakeTwoVideos struct{ fakeMedia }

func (fakeTwoVideos) Matches(u *url.URL) bool { return u.Hostname() == "list.invalid" }

func (f fakeTwoVideos) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	exp := &plugin.Expansion{Package: "Mix"}
	for _, id := range []string{"one", "two"} {
		part := plugin.BuildExpansion("Song "+id, []plugin.Stream{
			{Kind: plugin.KindMuxed, Height: 360, Container: "mp4", URL: f.base + "/" + id + "-360.mp4"},
			{Kind: plugin.KindVideo, Height: 1080, Container: "mp4", URL: f.base + "/" + id + "-1080.mp4"},
			{Kind: plugin.KindAudio, Bitrate: 128000, Container: "m4a", URL: f.base + "/" + id + ".m4a"},
		})
		for _, it := range part.Items {
			it.Group = id
		}
		exp.Items = append(exp.Items, part.Items...)
	}
	return exp, nil
}

func playlistEngine(t *testing.T, base string) (*engine.Engine, context.Context, string) {
	dir := t.TempDir()
	reg := &plugin.Registry{}
	reg.Register(fakeTwoVideos{fakeMedia{base: base}})
	reg.SetFallback(directhttp.Hoster{})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: dir, MaxParallel: 3}, Registry: reg, RetryDelays: []time.Duration{time.Millisecond}})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e.Start(ctx)
	return e, ctx, dir
}

func idsOf(links []engine.Link) []int {
	var ids []int
	for _, l := range links {
		ids = append(ids, l.ID)
	}
	return ids
}

func enabledNames(e *engine.Engine) []string {
	var on []string
	for _, l := range e.Links() {
		if !l.Disabled && l.Kind != "image" && l.Kind != "subtitle" {
			on = append(on, l.Name)
		}
	}
	return on
}

func TestMediaModeChoosesWhatEveryVideoOfAPlaylistKeeps(t *testing.T) {
	srv := rangeServer(randomBytes(5000))
	defer srv.Close()
	e, ctx, _ := playlistEngine(t, srv.URL)
	got := e.Grab(ctx, []string{"https://list.invalid/playlist?list=x"}, engine.Options{})
	if len(got) != 6 {
		t.Fatalf("%d links", len(got))
	}
	ids := idsOf(got)

	if _, err := e.SetMediaMode(ids, "audio"); err != nil {
		t.Fatal(err)
	}
	on := enabledNames(e)
	if len(on) != 2 || !strings.HasSuffix(on[0], ".m4a") || !strings.HasSuffix(on[1], ".m4a") {
		t.Fatalf("audio only: %v", on)
	}
	e.SetMediaMode(ids, "video")
	if on = enabledNames(e); len(on) != 2 || !strings.Contains(on[0], "1080p") {
		t.Fatalf("video only: %v", on)
	}
	e.SetMediaMode(ids, "muxed")
	if on = enabledNames(e); len(on) != 2 || !strings.Contains(on[0], "360p") {
		t.Fatalf("with sound: %v", on)
	}
	if _, err := e.SetMediaMode(ids, "bogus"); err == nil {
		t.Fatal("unknown mode must be refused")
	}
}

func TestMergeJoinsVideoAndAudioAndRemovesThePieces(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as ffmpeg")
	}
	srv := rangeServer(randomBytes(5000))
	defer srv.Close()
	e, ctx, dir := playlistEngine(t, srv.URL)
	script := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(script, []byte("#!/bin/sh\nfor a; do last=$a; done\necho merged > \"$last\"\n"), 0o755)
	e.SetFFmpeg(script)
	got := e.Grab(ctx, []string{"https://list.invalid/playlist?list=x"}, engine.Options{})
	if n, err := e.SetMediaMode(idsOf(got), "merge"); err != nil || n == 0 {
		t.Fatalf("%d %v", n, err)
	}
	e.Commit(idsOf(got), true)
	deadline := time.Now().Add(15 * time.Second)
	for {
		var merged int
		for _, l := range e.Links() {
			if l.Kind == "muxed" && !l.Disabled && strings.HasSuffix(l.Name, ".mp4") && !strings.Contains(l.Name, "[") {
				merged++
			}
		}
		if merged == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never merged: %v", enabledNames(e))
		}
		time.Sleep(50 * time.Millisecond)
	}
	var files []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() != "queue.json" {
			files = append(files, d.Name())
		}
		return nil
	})
	if len(files) != 2 || !(strings.HasPrefix(files[0], "Song ") && strings.HasSuffix(files[0], ".mp4")) {
		t.Fatalf("only the two merged files may remain: %v", files)
	}
	if len(enabledNames(e)) != 2 {
		t.Fatalf("the audio links must be gone: %v", enabledNames(e))
	}
}

func TestMergeNeedsFFmpeg(t *testing.T) {
	srv := rangeServer(randomBytes(100))
	defer srv.Close()
	e, ctx, _ := playlistEngine(t, srv.URL)
	t.Setenv("PATH", t.TempDir())
	got := e.Grab(ctx, []string{"https://list.invalid/playlist?list=x"}, engine.Options{})
	if _, err := e.SetMediaMode(idsOf(got), "merge"); err == nil || !strings.Contains(err.Error(), "ffmpeg") {
		t.Fatalf("%v", err)
	}
}

func TestSeparateVideoAndAudioAreMergedByDefaultWhenFFmpegIsThere(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as ffmpeg")
	}
	srv := rangeServer(randomBytes(100))
	defer srv.Close()
	e, ctx, _ := playlistEngine(t, srv.URL)
	script := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755)
	e.SetFFmpeg(script)
	got := e.Grab(ctx, []string{"https://list.invalid/playlist?list=x"}, engine.Options{})
	var merges int
	for _, l := range e.Links() {
		if l.Merge {
			merges++
			if l.Kind != "video" && l.Kind != "audio" {
				t.Fatalf("only the picture and sound streams are merged: %s", l.Kind)
			}
		}
	}
	if merges != 4 {
		t.Fatalf("two videos with a picture and a sound stream each: %d of %d", merges, len(got))
	}

	e2, ctx2, _ := playlistEngine(t, srv.URL)
	t.Setenv("PATH", t.TempDir())
	e2.Grab(ctx2, []string{"https://list.invalid/playlist?list=x"}, engine.Options{})
	for _, l := range e2.Links() {
		if l.Merge {
			t.Fatal("without ffmpeg nothing may be marked for merging")
		}
	}
}

type fakeLadder struct{ fakeMedia }

func (fakeLadder) Matches(u *url.URL) bool { return u.Hostname() == "ladder.invalid" }

func (f fakeLadder) Expand(ctx context.Context, c *http.Client, u *url.URL) (*plugin.Expansion, error) {
	var streams []plugin.Stream
	for _, h := range []int{1080, 720, 480, 360} {
		streams = append(streams, plugin.Stream{Kind: plugin.KindVideo, Height: h, Container: "mp4", URL: fmt.Sprintf("%s/v%d.mp4", f.base, h)})
	}
	streams = append(streams, plugin.Stream{Kind: plugin.KindAudio, Bitrate: 128000, Container: "m4a", URL: f.base + "/a.m4a"})
	exp := plugin.BuildExpansion("Clip", streams)
	for _, it := range exp.Items {
		it.Group = "clip"
	}
	return exp, nil
}

func TestQualityPicksTheWantedPictureStreamAndKeepsTheAudio(t *testing.T) {
	srv := rangeServer(randomBytes(100))
	defer srv.Close()
	reg := &plugin.Registry{}
	reg.Register(fakeLadder{fakeMedia{base: srv.URL}})
	reg.SetFallback(directhttp.Hoster{})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	got := e.Grab(context.Background(), []string{"https://ladder.invalid/watch"}, engine.Options{})
	ids := idsOf(got)
	heightOn := func() (int, int) {
		h, n := 0, 0
		for _, l := range e.Links() {
			if !l.Disabled && l.Kind == "video" {
				h = l.Height
			}
			if !l.Disabled {
				n++
			}
		}
		return h, n
	}
	for quality, want := range map[string]int{"best": 1080, "worst": 360, "720": 720, "600": 480, "240": 360, "2160": 1080} {
		if _, err := e.SetMediaQuality(ids, quality); err != nil {
			t.Fatal(err)
		}
		if h, n := heightOn(); h != want || n != 2 {
			t.Errorf("quality %s: picture %d with %d streams on, want %d and 2 (picture and sound)", quality, h, n, want)
		}
	}
	if _, err := e.SetMediaQuality(ids, "sharp"); err == nil {
		t.Fatal("unknown quality must be refused")
	}
}

func TestChoosingAVariantKeepsOnePictureAndTheSound(t *testing.T) {
	srv := rangeServer(randomBytes(100))
	defer srv.Close()
	reg := &plugin.Registry{}
	reg.Register(fakeLadder{fakeMedia{base: srv.URL}})
	reg.SetFallback(directhttp.Hoster{})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	got := e.Grab(context.Background(), []string{"https://ladder.invalid/watch"}, engine.Options{})
	var want int
	for _, l := range got {
		if l.Height == 480 {
			want = l.ID
		}
	}
	if err := e.ChooseVariant(want); err != nil {
		t.Fatal(err)
	}
	var on []string
	for _, l := range e.Links() {
		if !l.Disabled {
			on = append(on, l.Name)
		}
	}
	if len(on) != 2 || !strings.Contains(on[0]+on[1], "480p") || !strings.Contains(on[0]+on[1], ".m4a") {
		t.Fatalf("one picture of the chosen size and the sound: %v", on)
	}
	if err := e.ChooseVariant(9999); err == nil {
		t.Fatal("unknown link")
	}
}

func TestCommittingOneVersionRemovesTheOtherVersionsFromTheList(t *testing.T) {
	srv := rangeServer(randomBytes(100))
	defer srv.Close()
	reg := &plugin.Registry{}
	reg.Register(fakeLadder{fakeMedia{base: srv.URL}})
	reg.SetFallback(directhttp.Hoster{})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	got := e.Grab(context.Background(), []string{"https://ladder.invalid/watch"}, engine.Options{})
	var pick int
	for _, l := range got {
		if l.Height == 720 {
			pick = l.ID
		}
	}
	if err := e.ChooseVariant(pick); err != nil {
		t.Fatal(err)
	}
	if len(e.Links()) != 5 {
		t.Fatalf("before committing every version is still there: %d", len(e.Links()))
	}
	if err := e.Commit(idsOf(got), false); err != nil {
		t.Fatal(err)
	}
	left := e.Links()
	if len(left) != 2 {
		t.Fatalf("only the chosen picture and the sound may stay: %d", len(left))
	}
	for _, l := range left {
		if l.Disabled || (l.Kind == "video" && l.Height != 720) {
			t.Fatalf("%+v", l)
		}
	}
}
