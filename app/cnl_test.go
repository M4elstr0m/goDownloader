package app

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func cnlEncrypt(t *testing.T, keyHex, text string) string {
	t.Helper()
	key, _ := hex.DecodeString(keyHex)
	block, _ := aes.NewCipher(key)
	data := []byte(text)
	if pad := aes.BlockSize - len(data)%aes.BlockSize; pad != aes.BlockSize {
		data = append(data, make([]byte, pad)...)
	}
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, key).CryptBlocks(out, data)
	return base64.StdEncoding.EncodeToString(out)
}

func startCNL(t *testing.T) (*Service, string) {
	t.Helper()
	_, svc := newAPI(t)
	svc.cnlListen = "127.0.0.1:0"
	if _, err := svc.UpdateSettings(map[string]any{"clickNLoad": true}); err != nil {
		t.Fatal(err)
	}
	svc.cnlMu.Lock()
	port := svc.cnlAddr
	svc.cnlMu.Unlock()
	if port == "" || strings.HasSuffix(port, ":0") {
		t.Fatalf("server not listening: %q", port)
	}
	t.Cleanup(func() { svc.UpdateSettings(map[string]any{"clickNLoad": false}) })
	return svc, "http://" + port
}

func TestClickNLoadAnswersTheCheckScript(t *testing.T) {
	_, base := startCNL(t)
	resp, err := http.Get(base + "/jdcheck.js")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "jdownloader=true") || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("%q %v", b, resp.Header)
	}
}

func TestClickNLoadAddsPlainAndEncryptedLinks(t *testing.T) {
	svc, base := startCNL(t)
	resp, err := http.PostForm(base+"/flash/add", url.Values{"urls": {"https://example.org/a.zip\nhttps://example.org/b.zip"}, "package": {"Pack"}, "source": {"https://site.example/page"}})
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", resp, err)
	}
	key := "00112233445566778899aabbccddeeff"
	resp, err = http.PostForm(base+"/flash/addcrypted2", url.Values{
		"jk":      {"function f(){ return '" + key + "'; }"},
		"crypted": {cnlEncrypt(t, key, "https://example.org/c.zip\r\nhttps://example.org/d.zip")},
		"package": {"Enc"},
	})
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", resp, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(svc.Links()) < 4 {
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(svc.Links()); n != 4 {
		t.Fatalf("%d links", n)
	}
	pk := map[string]int{}
	for _, l := range svc.Links() {
		pk[l.Package]++
	}
	if pk["Pack"] != 2 || pk["Enc"] != 2 {
		t.Fatalf("%v", pk)
	}
}

func TestClickNLoadRejectsBadInputAndForeignHosts(t *testing.T) {
	_, base := startCNL(t)
	for _, tc := range []struct {
		path string
		form url.Values
	}{
		{"/flash/addcrypted2", url.Values{"jk": {"nothing"}, "crypted": {"AAAA"}}},
		{"/flash/addcrypted2", url.Values{"jk": {"'00112233445566778899aabbccddeeff'"}, "crypted": {"@@@"}}},
		{"/flash/add", url.Values{"urls": {"no links here"}}},
	} {
		resp, err := http.PostForm(base+tc.path, tc.form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s %v: status %d", tc.path, tc.form, resp.StatusCode)
		}
	}
	req, _ := http.NewRequest("GET", base+"/jdcheck.js", nil)
	req.Host = "evil.example"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign host got %d", resp.StatusCode)
	}
}

func TestClickNLoadStopsWhenDisabled(t *testing.T) {
	svc, base := startCNL(t)
	svc.UpdateSettings(map[string]any{"clickNLoad": false})
	if _, err := http.Get(base + "/jdcheck.js"); err == nil {
		t.Fatal("still listening")
	}
}
