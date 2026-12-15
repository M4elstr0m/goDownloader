package youtube

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"godownloader/plugin"
)

func playlistPage(entries ...[2]string) string {
	var items []any
	for _, e := range entries {
		items = append(items, map[string]any{"playlistVideoRenderer": map[string]any{"videoId": e[0], "title": map[string]any{"runs": []any{map[string]any{"text": e[1]}}}}})
	}
	data := map[string]any{
		"metadata": map[string]any{"playlistMetadataRenderer": map[string]any{"title": "Road Trip: Mix"}},
		"contents": map[string]any{"a": map[string]any{"b": []any{map[string]any{"c": items}}}},
	}
	b, _ := json.Marshal(data)
	return "<html><script>var ytInitialData = " + string(b) + ";</script></html>"
}

func playlistServer(t *testing.T, page string, broken map[string]bool) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/playlist":
			if r.URL.Query().Get("list") != "PLroadtrip0001" {
				t.Errorf("list %q", r.URL.Query().Get("list"))
			}
			w.Write([]byte(page))
		case r.URL.Path == "/watch":
			w.Write([]byte(`<html><script>var x={"jsUrl":"/s/player/abc12345/player_ias.vflset/en_US/base.js"};"VISITOR_DATA":"vis123"</script></html>`))
		case strings.HasSuffix(r.URL.Path, "/base.js"):
			w.Write([]byte(fakePlayer))
		case r.URL.Path == "/youtubei/v1/player":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if broken[fmt.Sprint(body["videoId"])] {
				json.NewEncoder(w).Encode(map[string]any{"playabilityStatus": map[string]any{"status": "ERROR", "reason": "Private video"}})
				return
			}
			p := okPlayer()
			p["videoDetails"] = map[string]any{"title": "from player " + fmt.Sprint(body["videoId"])}
			json.NewEncoder(w).Encode(p)
		default:
			w.WriteHeader(200)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPlaylistExpandsToEveryVideoWithItsStreamsGrouped(t *testing.T) {
	srv := playlistServer(t, playlistPage([2]string{"aaaaaaaaaaa", "First / song"}, [2]string{"bbbbbbbbbbb", "Second song"}, [2]string{"ccccccccccc", "[Private video]"}, [2]string{"aaaaaaaaaaa", "dup"}), map[string]bool{"ccccccccccc": true})
	u, _ := url.Parse("https://www.youtube.com/playlist?list=PLroadtrip0001")
	h := hoster(srv)
	if !h.Matches(u) {
		t.Fatal("a playlist address must match")
	}
	exp, err := h.Expand(context.Background(), http.DefaultClient, u)
	if err != nil {
		t.Fatal(err)
	}
	if exp.Package != "Road Trip Mix" && exp.Package != "Road Trip- Mix" && !strings.HasPrefix(exp.Package, "Road Trip") {
		t.Fatalf("package %q", exp.Package)
	}
	groups := map[string][]string{}
	for _, it := range exp.Items {
		groups[it.Group] = append(groups[it.Group], it.Kind)
	}
	if len(groups) != 2 || len(groups["aaaaaaaaaaa"]) == 0 || len(groups["bbbbbbbbbbb"]) == 0 {
		t.Fatalf("the private video must be skipped and the duplicate ignored: %v", groups)
	}
	var audio, video int
	for _, it := range exp.Items {
		switch it.Kind {
		case plugin.KindAudio:
			audio++
		case plugin.KindVideo:
			video++
		}
	}
	if audio != 2 || video != 2 {
		t.Fatalf("every video keeps its separate audio and video streams: %d %d", audio, video)
	}
	if !strings.HasPrefix(exp.Items[0].Name, "1 First") {
		t.Fatalf("tracks are numbered in playlist order: %q", exp.Items[0].Name)
	}
	if _, err := h.Resolve(context.Background(), http.DefaultClient, u); err == nil {
		t.Fatal("resolving a playlist as a single file must fail with a clear message")
	}
}

func TestEmptyOrUnreadablePlaylistsFailClearly(t *testing.T) {
	srv := playlistServer(t, "<html>nothing</html>", nil)
	u, _ := url.Parse("https://www.youtube.com/playlist?list=PLroadtrip0001")
	if _, err := hoster(srv).Expand(context.Background(), http.DefaultClient, u); err == nil || !strings.Contains(err.Error(), "playlist") {
		t.Fatalf("%v", err)
	}
}
