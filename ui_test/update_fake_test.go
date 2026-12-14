package uitest

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
)

var releaseArchive []byte

func updateArchive() []byte {
	var buf bytes.Buffer
	if runtime.GOOS == "windows" {
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create("pkg/godownloader.exe")
		w.Write([]byte("new-version"))
		zw.Close()
	} else {
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		body := "new-version"
		tw.WriteHeader(&tar.Header{Name: "pkg/godownloader", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
		tw.Close()
		gz.Close()
	}
	releaseArchive = buf.Bytes()
	return releaseArchive
}

var fakeReleaseNotes = "Shiny things"

func newFakeRelease(t *testing.T, archive []byte) *httptest.Server {
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	name := fmt.Sprintf("godownloader_v9.9.9_%s_%s%s", runtime.GOOS, runtime.GOARCH, ext)
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/name/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.Marshal(fakeReleaseNotes)
		fmt.Fprintf(w, `{"tag_name":"v9.9.9","body":%s,"assets":[{"name":%q,"browser_download_url":"%s/dl/pkg"},{"name":"checksums.txt","browser_download_url":"%s/dl/sums"}]}`, body, name, srv.URL, srv.URL)
	})
	mux.HandleFunc("/dl/pkg", func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	mux.HandleFunc("/dl/sums", func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.Sum256(archive)
		fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}
