//go:build live

package live

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"godownloader/plugin"
	"godownloader/plugins/youtube"
)

func TestYouTubeNativeListsAndFetchesBlenderFilm(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ctx = plugin.WithOption(ctx, "media", "all")
	u, _ := url.Parse("https://www.youtube.com/watch?v=YE7VzlLtp-4")
	exp, err := youtube.New().Expand(ctx, http.DefaultClient, u)
	if err != nil {
		t.Skipf("YouTube not reachable or changed: %v", err)
	}
	kinds := map[string]int{}
	var sample *plugin.Resolved
	for _, it := range exp.Items {
		kinds[it.Kind]++
		if it.Kind == plugin.KindAudio && sample == nil {
			sample = it
		}
	}
	t.Logf("package %q kinds %v", exp.Package, kinds)
	if kinds[plugin.KindVideo]+kinds[plugin.KindMuxed] == 0 || kinds[plugin.KindAudio] == 0 || kinds[plugin.KindImage] == 0 {
		t.Fatalf("missing kinds: %v", kinds)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, sample.URL, nil)
	req.Header = sample.Header.Clone()
	req.Header.Set("Range", "bytes=0-65535")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusPartialContent || len(b) < 1000 {
		t.Fatalf("audio stream answered %d with %d bytes", resp.StatusCode, len(b))
	}
}
