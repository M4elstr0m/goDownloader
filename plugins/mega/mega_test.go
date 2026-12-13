package mega

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"godownloader/plugin"
	"godownloader/transfer"
)

type fixture struct {
	key       []byte
	plain     []byte
	encrypted []byte
	link      string
	api       *httptest.Server
	cutAt     int
	requests  []string
}

func encrypt(k, plain []byte) []byte {
	key, iv := aesKeyAndIV(k)
	block, _ := aes.NewCipher(key[:])
	out := make([]byte, len(plain))
	cipher.NewCTR(block, iv[:]).XORKeyStream(out, plain)
	return out
}

func attributes(k []byte, name string) string {
	key, _ := aesKeyAndIV(k)
	block, _ := aes.NewCipher(key[:])
	body, _ := json.Marshal(map[string]string{"n": name})
	raw := append([]byte("MEGA"), body...)
	for len(raw)%16 != 0 {
		raw = append(raw, 0)
	}
	out := make([]byte, len(raw))
	cipher.NewCBCEncrypter(block, make([]byte, 16)).CryptBlocks(out, raw)
	return base64.RawURLEncoding.EncodeToString(out)
}

func newFixture(t *testing.T, size int) (*fixture, *Hoster) {
	f := &fixture{key: make([]byte, 32), plain: make([]byte, size)}
	rand.Read(f.key)
	rand.Read(f.plain)
	f.encrypted = encrypt(f.key, f.plain)
	mux := http.NewServeMux()
	mux.HandleFunc("/cs", func(w http.ResponseWriter, r *http.Request) {
		var req []map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		switch req[0]["p"] {
		case "GONEFILE":
			w.Write([]byte(`[-9]`))
		case "BUSYFILE":
			w.Write([]byte(`[-3]`))
		default:
			fmt.Fprintf(w, `[{"s":%d,"at":%q,"g":"%s/dl/file"}]`, size, attributes(f.key, "secret movie.bin"), f.api.URL)
		}
	})
	mux.HandleFunc("/dl/file", func(w http.ResponseWriter, r *http.Request) {
		start := 0
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &start)
		f.requests = append(f.requests, r.Header.Get("Range"))
		body := f.encrypted[start:]
		if r.Header.Get("Range") != "" {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(f.encrypted)-1, len(f.encrypted)))
			w.WriteHeader(http.StatusPartialContent)
		}
		if f.cutAt > 0 && len(body) > f.cutAt {
			w.Write(body[:f.cutAt])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Write(body)
	})
	f.api = httptest.NewServer(mux)
	t.Cleanup(f.api.Close)
	f.link = "https://mega.nz/file/ABCDEFGH#" + base64.RawURLEncoding.EncodeToString(f.key)
	return f, &Hoster{API: f.api.URL}
}

func parse(s string) *url.URL { u, _ := url.Parse(s); return u }

func TestMatchesBothLinkFormats(t *testing.T) {
	h := New()
	k := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	for raw, want := range map[string]bool{
		"https://mega.nz/file/ABCDEFGH#" + k:     true,
		"https://mega.nz/#!ABCDEFGH!" + k:        true,
		"https://mega.co.nz/#!ABCDEFGH!" + k:     true,
		"https://mega.nz/folder/ABCDEFGH#" + k:   false,
		"https://mega.nz/#F!ABCDEFGH!" + k:       false,
		"https://mega.nz/file/ABCDEFGH":          false,
		"https://mega.nz/file/ABCDEFGH#short":    false,
		"https://example.com/file/ABCDEFGH#" + k: false,
	} {
		if h.Matches(parse(raw)) != want {
			t.Errorf("%s", raw)
		}
	}
}

func TestResolveDecryptsTheNameAndDownloadDecryptsTheFile(t *testing.T) {
	f, h := newFixture(t, 300_001)
	r, err := h.Resolve(context.Background(), http.DefaultClient, parse(f.link))
	if err != nil || r.Name != "secret movie.bin" || r.Size != 300_001 {
		t.Fatalf("%+v %v", r, err)
	}
	r.Source = f.link
	dest := filepath.Join(t.TempDir(), "out.bin")
	var last int64
	if err := h.Download(context.Background(), http.DefaultClient, r, dest, nil, func(d, _ int64) { last = d }); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, f.plain) || last != 300_001 {
		t.Fatal("decrypted content differs")
	}
	if bytes.Equal(f.encrypted, f.plain) {
		t.Fatal("fixture must be encrypted")
	}
}

func TestWrongKeyIsReportedNotDownloaded(t *testing.T) {
	f, h := newFixture(t, 100)
	bad := make([]byte, 32)
	rand.Read(bad)
	link := "https://mega.nz/file/ABCDEFGH#" + base64.RawURLEncoding.EncodeToString(bad)
	if _, err := h.Resolve(context.Background(), http.DefaultClient, parse(link)); err == nil || !strings.Contains(err.Error(), "wrong key") {
		t.Fatalf("%v", err)
	}
	_ = f
}

func TestResumeContinuesAtABlockBoundary(t *testing.T) {
	f, h := newFixture(t, 400_000)
	r, _ := h.Resolve(context.Background(), http.DefaultClient, parse(f.link))
	r.Source = f.link
	dest := filepath.Join(t.TempDir(), "r.bin")
	f.cutAt = 123_457
	if err := h.Download(context.Background(), http.DefaultClient, r, dest, nil, func(int64, int64) {}); err == nil {
		t.Fatal("a cut connection is an error")
	}
	fi, _ := os.Stat(transfer.PartPath(dest))
	if fi == nil || fi.Size() != 123_457 {
		t.Fatalf("partial data must be kept: %v", fi)
	}
	f.cutAt = 0
	if err := h.Download(context.Background(), http.DefaultClient, r, dest, nil, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, f.plain) {
		t.Fatal("resumed decryption is wrong")
	}
	last := f.requests[len(f.requests)-1]
	var start int
	fmt.Sscanf(last, "bytes=%d-", &start)
	if start == 0 || start%16 != 0 || start > 123_457 {
		t.Fatalf("resume must restart at a 16-byte block boundary inside the saved data: %q", last)
	}
}

func TestApiErrors(t *testing.T) {
	f, h := newFixture(t, 10)
	_ = f
	if _, err := h.Resolve(context.Background(), http.DefaultClient, parse("https://mega.nz/file/GONEFILE#"+base64.RawURLEncoding.EncodeToString(make([]byte, 32)))); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("%v", err)
	}
	_, err := h.Resolve(context.Background(), http.DefaultClient, parse("https://mega.nz/file/BUSYFILE#"+base64.RawURLEncoding.EncodeToString(make([]byte, 32))))
	if err != plugin.ErrTemporary {
		t.Fatalf("%v", err)
	}
	_ = binary.BigEndian
}
