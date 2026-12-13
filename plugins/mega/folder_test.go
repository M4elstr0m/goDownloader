package mega

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"godownloader/plugin"
	"godownloader/transfer"
)

func ecbEncrypt(key, data []byte) []byte {
	block, _ := aes.NewCipher(key)
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += 16 {
		block.Encrypt(out[i:i+16], data[i:i+16])
	}
	return out
}

func folderAttributes(key16 []byte, name string) string {
	block, _ := aes.NewCipher(key16)
	body, _ := json.Marshal(map[string]string{"n": name})
	raw := append([]byte("MEGA"), body...)
	for len(raw)%16 != 0 {
		raw = append(raw, 0)
	}
	out := make([]byte, len(raw))
	cipher.NewCBCEncrypter(block, make([]byte, 16)).CryptBlocks(out, raw)
	return base64.RawURLEncoding.EncodeToString(out)
}

type folderFixture struct {
	folderKey []byte
	content   map[string][]byte
	h         *Hoster
	link      string
	srv       *httptest.Server
}

func newFolderFixture(t *testing.T) *folderFixture {
	t.Helper()
	f := &folderFixture{folderKey: make([]byte, 16), content: map[string][]byte{}}
	rand.Read(f.folderKey)
	fileKeys := map[string][]byte{"FILE0001": make([]byte, 32), "FILE0002": make([]byte, 32)}
	data := map[string][]byte{}
	for h, k := range fileKeys {
		rand.Read(k)
		plain := make([]byte, 5000)
		rand.Read(plain)
		f.content[h] = plain
		data[h] = encrypt(k, plain)
	}
	subKey := make([]byte, 16)
	rand.Read(subKey)
	enc := func(key []byte) string {
		return "OWNER:" + base64.RawURLEncoding.EncodeToString(ecbEncrypt(f.folderKey, key))
	}
	nodes := []map[string]any{
		{"h": "ROOTNODE", "p": "", "t": 1, "a": folderAttributes(f.folderKey, "Shared Stuff"), "k": enc(f.folderKey)},
		{"h": "SUBNODE1", "p": "ROOTNODE", "t": 1, "a": folderAttributes(subKey, "Sub"), "k": enc(subKey)},
		{"h": "FILE0001", "p": "ROOTNODE", "t": 0, "s": 5000, "a": attributes(fileKeys["FILE0001"], "a.bin"), "k": enc(fileKeys["FILE0001"])},
		{"h": "FILE0002", "p": "SUBNODE1", "t": 0, "s": 5000, "a": attributes(fileKeys["FILE0002"], "b.bin"), "k": enc(fileKeys["FILE0002"])},
	}
	mux := http.NewServeMux()
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	mux.HandleFunc("/cs", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("n") != "FOLDER01" {
			w.Write([]byte("-9"))
			return
		}
		var cmds []map[string]any
		json.NewDecoder(r.Body).Decode(&cmds)
		switch cmds[0]["a"] {
		case "f":
			json.NewEncoder(w).Encode([]any{map[string]any{"f": nodes}})
		case "g":
			h, _ := cmds[0]["n"].(string)
			if _, ok := data[h]; !ok {
				w.Write([]byte("[-9]"))
				return
			}
			json.NewEncoder(w).Encode([]any{map[string]any{"g": f.srv.URL + "/dl/" + h, "s": 5000}})
		}
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		h := strings.TrimPrefix(r.URL.Path, "/dl/")
		http.ServeContent(w, r, h, timeZero, strings.NewReader(string(data[h])))
	})
	f.h = &Hoster{API: f.srv.URL}
	f.link = "https://mega.nz/folder/FOLDER01#" + base64.RawURLEncoding.EncodeToString(f.folderKey)
	return f
}

func TestFolderLinkFormats(t *testing.T) {
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 16))
	for raw, want := range map[string]bool{
		"https://mega.nz/folder/ABCDEFGH#" + key:                      true,
		"https://mega.nz/folder/ABCDEFGH#" + key + "/folder/12345678": true,
		"https://mega.nz/folder/ABCDEFGH#" + key + "/file/12345678":   true,
		"https://mega.nz/#F!ABCDEFGH!" + key:                          true,
		"https://mega.nz/#F!ABCDEFGH!" + key + "!12345678":            true,
		"https://mega.nz/folder/ABCDEFGH":                             false,
		"https://mega.nz/folder/ABCDEFGH#short":                       false,
		"https://example.com/folder/ABCDEFGH#" + key:                  false,
	} {
		u, _ := url.Parse(raw)
		if got := New().Matches(u); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}

func TestFolderExpandsAndEveryFileDownloadsDecrypted(t *testing.T) {
	f := newFolderFixture(t)
	u, _ := url.Parse(f.link)
	exp, err := f.h.Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp.Package != "Shared Stuff" || len(exp.Items) != 2 {
		t.Fatalf("%+v %v", exp, err)
	}
	dir := t.TempDir()
	for _, it := range exp.Items {
		src, _ := url.Parse(it.Source)
		linked, err := f.h.Link(context.Background(), http.DefaultClient, src, it)
		if err != nil || !strings.HasPrefix(linked.URL, f.srv.URL+"/dl/") {
			t.Fatalf("%+v %v", linked, err)
		}
		dest := filepath.Join(dir, it.Name)
		if err := f.h.Download(context.Background(), http.DefaultClient, linked, dest, transfer.NewLimiter(), func(int64, int64) {}); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(dest)
		handle := it.Source[strings.LastIndex(it.Source, "/")+1:]
		if string(got) != string(f.content[handle]) {
			t.Fatalf("%s decrypted wrongly", it.Name)
		}
	}
}

func TestFolderSubfolderOnlyAndErrors(t *testing.T) {
	f := newFolderFixture(t)
	u, _ := url.Parse(f.link + "/folder/SUBNODE1")
	exp, err := f.h.Expand(context.Background(), http.DefaultClient, u)
	if err != nil || exp.Package != "Sub" || len(exp.Items) != 1 || exp.Items[0].Name != "b.bin" {
		t.Fatalf("%+v %v", exp, err)
	}
	bad, _ := url.Parse("https://mega.nz/folder/NOPE0000#" + base64.RawURLEncoding.EncodeToString(f.folderKey))
	if _, err := f.h.Expand(context.Background(), http.DefaultClient, bad); err == nil {
		t.Fatal("missing folder expanded")
	}
	wrongKey, _ := url.Parse("https://mega.nz/folder/FOLDER01#" + base64.RawURLEncoding.EncodeToString(make([]byte, 16)))
	if _, err := f.h.Expand(context.Background(), http.DefaultClient, wrongKey); err == nil {
		t.Fatal("wrong key expanded")
	}
	_ = io.EOF
	_ = plugin.ErrTemporary
}

var timeZero = time.Time{}
