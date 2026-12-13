package recipe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

func TestRecipeFilesDownloadThroughTheEngineWithTheReferer(t *testing.T) {
	payload := []byte("the real file bytes")
	mux := http.NewServeMux()
	var referer string
	mux.HandleFunc("/watch/7", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<title>Clip Seven</title><a class="dl" href="/files/clip7.bin">download</a>`))
	})
	mux.HandleFunc("/files/clip7.bin", func(w http.ResponseWriter, r *http.Request) {
		referer = r.Header.Get("Referer")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(payload)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	r := &Recipe{Name: "integration", Hosts: []string{"127.0.0.1"}, Match: `/watch/(\d+)`, Steps: []Step{
		{Op: "get", URL: "{url}"},
		{Op: "re", Re: `<title>([^<]+)</title>`, Var: "title"},
		{Op: "re", Re: `class="dl" href="([^"]+)"`, Var: "dl"},
		{Op: "file", URL: "{dl}", Name: "{title}.bin"},
	}}
	if err := r.compile(); err != nil {
		t.Fatal(err)
	}
	reg := &plugin.Registry{}
	reg.Register(&Hoster{Recipes: []*Recipe{r}})
	reg.SetFallback(directhttp.Hoster{})
	dir := t.TempDir()
	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: dir, Chunks: 1, MaxParallel: 1}, Registry: reg, StatePath: filepath.Join(dir, "queue.json")})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Spawn(ctx)
	links := e.Grab(ctx, []string{srv.URL + "/watch/7"}, engine.Options{})
	if len(links) != 1 || links[0].Name != "Clip Seven.bin" {
		t.Fatalf("%+v", links)
	}
	if err := e.Commit([]int{links[0].ID}, true); err != nil {
		t.Fatal(err)
	}
	wait, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	if err := e.WaitIdle(wait); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "Clip Seven.bin"))
	if err != nil || string(got) != string(payload) {
		t.Fatalf("%q %v", got, err)
	}
	if referer != srv.URL+"/watch/7" {
		t.Fatalf("referer %q", referer)
	}
}
