package all

import "testing"

func TestRouting(t *testing.T) {
	reg := Registry()
	for url, want := range map[string]string{
		"https://pixeldrain.com/u/abc123":                            "pixeldrain",
		"https://pixeldrain.com/l/LIST1":                             "pixeldrain",
		"https://www.dropbox.com/s/xyz/file.zip?dl=0":                "dropbox",
		"https://archive.org/details/some-item":                      "archive.org",
		"https://archive.org/download/some-item/file.mp4":            "directhttp",
		"https://www.mediafire.com/file/abcdef123/name.zip/file":     "mediafire",
		"https://drive.google.com/file/d/1AbCdEfGhIjKlMnOpQrSt/view": "googledrive",
		"https://cdn.example.org/video/master.m3u8?token=1":          "hls",
		"https://gofile.io/d/AbC123":                                 "gofile",
		"https://example.org/files/archive.zip":                      "directhttp",
		"http://user:pw@example.org/private/file.bin":                "directhttp",
		"https://www.dropbox.com/home":                               "directhttp",
		"https://www.pinterest.com/pin/424605071146468118/":          "pinterest",
		"https://www.reddit.com/r/videos/comments/abc123/a_clip/":    "reddit",
		"https://fitgirl-repacks.site/some-game/":                    "posts",
		"https://www.skidrowreloaded.com/some-game-gog/":             "posts",
		"https://pin.it/abc123X":                                     "pinterest",
		"https://www.pinterest.com/pinterest/":                       "directhttp",
		"https://pinterest.evil.com/pin/424605071146468118/":         "directhttp",
	} {
		h, _, err := reg.Find(url)
		if err != nil || h.Name() != want {
			t.Errorf("%s: got %v %v, want %s", url, h, err, want)
		}
	}
	if h, _, err := reg.Find("magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"); err != nil || h.Name() != "torrent" {
		t.Errorf("magnet links go to the torrent plugin: %v %v", h, err)
	}
	if _, _, err := reg.Find("magnet:?dn=no-hash"); err == nil {
		t.Error("a magnet link without an info hash has no plugin")
	}
}
