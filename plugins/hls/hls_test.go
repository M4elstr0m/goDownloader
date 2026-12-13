package hls

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
)

func seg(n int, fill byte) []byte { return bytes.Repeat([]byte{fill}, n) }

func server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/master.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=500000\nlow/index.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=2000000,RESOLUTION=1280x720\nhigh/index.m3u8\n"))
	})
	mux.HandleFunc("/high/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-MAP:URI=\"init.bin\"\n#EXTINF:4.0,\ns1.ts\n#EXTINF:4.0,\ns2.ts\n#EXTINF:2.5,\n/abs/s3.ts\n#EXT-X-ENDLIST\n"))
	})
	mux.HandleFunc("/low/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("#EXTM3U\n#EXTINF:4.0,\nWRONG.ts\n#EXT-X-ENDLIST\n"))
	})
	mux.HandleFunc("/high/init.bin", func(w http.ResponseWriter, r *http.Request) { w.Write(seg(10, 'I')) })
	mux.HandleFunc("/high/s1.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(seg(1000, 'A')) })
	mux.HandleFunc("/high/s2.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(seg(2000, 'B')) })
	mux.HandleFunc("/abs/s3.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(seg(500, 'C')) })
	mux.HandleFunc("/enc.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF:4,\ns.ts\n#EXT-X-ENDLIST\n"))
	})
	mux.HandleFunc("/live.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("#EXTM3U\n#EXTINF:4,\ns.ts\n"))
	})
	mux.HandleFunc("/notplaylist.m3u8", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hello")) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestMatches(t *testing.T) {
	for raw, want := range map[string]bool{"https://x/a/b.m3u8": true, "https://x/a/b.M3U8?token=1": true, "https://x/a.mp4": false, "ftp://x/a.m3u8": false} {
		u, _ := url.Parse(raw)
		if (Hoster{}).Matches(u) != want {
			t.Errorf("%s", raw)
		}
	}
}

func TestMasterPlaylistPicksBestVariantAndConcatenates(t *testing.T) {
	srv := server(t)
	u, _ := url.Parse(srv.URL + "/master.m3u8")
	r, err := Hoster{}.Resolve(context.Background(), http.DefaultClient, u)
	if err != nil || r.Name != "master.ts" || r.Size != -1 {
		t.Fatalf("%+v %v", r, err)
	}
	dest := t.TempDir() + "/out.ts"
	var last int64
	err = Hoster{}.Download(context.Background(), http.DefaultClient, r, dest, nil, func(d, total int64) { last = d })
	if err != nil {
		t.Fatal(err)
	}
	want := append(append(append(seg(10, 'I'), seg(1000, 'A')...), seg(2000, 'B')...), seg(500, 'C')...)
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, want) {
		t.Fatalf("got %d bytes, want %d", len(got), len(want))
	}
	if last != int64(len(want)) {
		t.Fatalf("progress %d", last)
	}
}

func TestUnsupportedStreams(t *testing.T) {
	srv := server(t)
	for path, want := range map[string]error{"/enc.m3u8": ErrEncrypted, "/live.m3u8": ErrLive} {
		u, _ := url.Parse(srv.URL + path)
		if _, err := (Hoster{}).Resolve(context.Background(), http.DefaultClient, u); err != want {
			t.Errorf("%s: %v", path, err)
		}
	}
	u, _ := url.Parse(srv.URL + "/notplaylist.m3u8")
	if _, err := (Hoster{}).Resolve(context.Background(), http.DefaultClient, u); err == nil {
		t.Fatal("not a playlist")
	}
}

func TestThroughTheEngine(t *testing.T) {
	srv := server(t)
	reg := &plugin.Registry{}
	reg.Register(Hoster{})
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: t.TempDir()}, Registry: reg})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	l, err := e.Add(ctx, srv.URL+"/master.m3u8", engine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	defer wcancel()
	if err := e.WaitIdle(wctx); err != nil {
		t.Fatal(err)
	}
	got := e.Links()[0]
	if got.State != engine.Finished {
		t.Fatalf("%+v", got)
	}
	if fi, err := os.Stat(l.Dest); err != nil || fi.Size() != 3510 {
		t.Fatalf("%v %v", fi, err)
	}
}

func FuzzParsePlaylistNeverPanics(f *testing.F) {
	for _, s := range []string{"#EXTM3U\n#EXTINF:4,\na.ts\n#EXT-X-ENDLIST", "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=abc\nx.m3u8", "", "#EXTM3U\n#EXT-X-MAP:URI=\"", "#EXTM3U\n#EXTINF:1,\n\x00\n"} {
		f.Add(s)
	}
	base, _ := url.Parse("https://h.example/p/list.m3u8")
	f.Fuzz(func(t *testing.T, s string) {
		parse([]byte(s), base)
	})
}
