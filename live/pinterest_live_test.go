//go:build live

package live

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/pinterest"
)

const pinterestImagePin = "https://www.pinterest.com/pin/424605071146468118/"

func TestPinterestImagePinDownloadsTheImageAndItsMetadata(t *testing.T) {
	dir := t.TempDir()
	e := newEngine(t, dir, engine.Settings{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	got := e.Grab(ctx, []string{pinterestImagePin}, engine.Options{})
	if len(got) != 2 || !got[0].Online {
		t.Skipf("Pinterest changed or is unreachable: %+v", got)
	}
	var ids []int
	for _, l := range got {
		ids = append(ids, l.ID)
	}
	e.Commit(ids, true)
	waitIdle(t, e, 90*time.Second)
	var jpg, txt string
	for _, l := range e.Links() {
		if l.State != engine.Finished {
			t.Fatalf("%+v", l)
		}
		switch filepath.Ext(l.Dest) {
		case ".jpg", ".png", ".webp":
			jpg = l.Dest
		case ".txt":
			txt = l.Dest
		}
	}
	img, _ := os.ReadFile(jpg)
	if len(img) < 5000 || !(bytes.HasPrefix(img, []byte{0xff, 0xd8, 0xff}) || bytes.HasPrefix(img, []byte("\x89PNG")) || bytes.HasPrefix(img, []byte("RIFF"))) {
		t.Fatalf("not an image: %d bytes", len(img))
	}
	meta, _ := os.ReadFile(txt)
	for _, want := range []string{"Title: ", "Author username: pinterest", "Created: ", "Board: ", "Comments: "} {
		if !strings.Contains(string(meta), want) {
			t.Errorf("metadata misses %q:\n%s", want, meta)
		}
	}
	t.Logf("%s (%d bytes)\n%s", filepath.Base(jpg), len(img), meta)
}

func TestPinterestVideoFileDownloadsThroughThePlugin(t *testing.T) {
	raw := fetch(t, "https://www.pinterest.com/pinterest/pinterest-tv/")
	mp4 := regexp.MustCompile(`"V_720P":\{[^{}]*?"url":"(https:[^"]+\.mp4)"`).FindSubmatch(raw)
	if mp4 == nil {
		t.Skip("no video found on Pinterest's own video board")
	}
	var link string
	if json.Unmarshal([]byte(`"`+string(mp4[1])+`"`), &link) != nil {
		link = string(mp4[1])
	}
	dest := filepath.Join(t.TempDir(), "pinterest.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var done int64
	err := pinterest.New().Download(ctx, http.DefaultClient, &plugin.Resolved{URL: link, Name: "pinterest.mp4"}, dest, nil, func(d, _ int64) { done = d })
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(dest)
	head := make([]byte, 12)
	io.ReadFull(f, head)
	fi, _ := f.Stat()
	f.Close()
	if !bytes.Contains(head, []byte("ftyp")) || fi.Size() < 100_000 {
		t.Fatalf("not an mp4: %q, %d bytes", head, fi.Size())
	}
	t.Logf("video %d bytes, progress %d", fi.Size(), done)
}
