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
	} {
		h, _, err := reg.Find(url)
		if err != nil || h.Name() != want {
			t.Errorf("%s: got %v %v, want %s", url, h, err, want)
		}
	}
	if _, _, err := reg.Find("magnet:?xt=urn:btih:abc"); err == nil {
		t.Error("magnet links have no plugin")
	}
}
