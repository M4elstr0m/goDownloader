package metalink

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const v4 = `<?xml version="1.0"?>
<metalink xmlns="urn:ietf:params:xml:ns:metalink">
 <file name="disc.iso"><size>1234</size>
  <hash type="md5">d41d8cd98f00b204e9800998ecf8427e</hash>
  <hash type="sha-256">%s</hash>
  <url priority="2">https://slow.example/disc.iso</url>
  <url priority="1">https://fast.example/disc.iso</url>
  <url priority="1" type="ftp">ftp://ftp.example/disc.iso</url>
 </file>
 <file name="../evil.txt"><url>https://x.example/e.txt</url></file>
 <file name="nourl.bin"><url>magnet:?xt=urn:btih:abc</url></file>
</metalink>`

const v3 = `<?xml version="1.0"?>
<metalink version="3.0" xmlns="http://www.metalinker.org/">
 <files><file name="old.zip"><size>10</size>
  <verification><hash type="sha1">da39a3ee5e6b4b0d3255bfef95601890afd80709</hash></verification>
  <resources><url type="http" preference="90">http://a.example/old.zip</url><url type="http" preference="100">http://b.example/old.zip</url></resources>
 </file></files></metalink>`

func TestMetalink4PicksBestMirrorAndStrongestChecksum(t *testing.T) {
	sum := hex.EncodeToString(sha256.New().Sum(nil))
	exp, err := Parse(strings.NewReader(strings.Replace(v4, "%s", sum, 1)), "/dl/disc.meta4")
	if err != nil {
		t.Fatal(err)
	}
	if exp.Package != "disc" || len(exp.Items) != 2 {
		t.Fatalf("%+v %d", exp, len(exp.Items))
	}
	it := exp.Items[0]
	if it.URL != "https://fast.example/disc.iso" || it.Name != "disc.iso" || it.Size != 1234 || it.Hash != "sha256:"+sum {
		t.Fatalf("%+v", it)
	}
	if exp.Items[1].Name == "../evil.txt" || strings.Contains(exp.Items[1].Name, "/") {
		t.Fatalf("file name not sanitised: %q", exp.Items[1].Name)
	}
}

func TestMetalink3AndServerFetch(t *testing.T) {
	exp, err := Parse(strings.NewReader(v3), "/x.metalink")
	if err != nil || len(exp.Items) != 1 || exp.Items[0].URL != "http://b.example/old.zip" || exp.Items[0].Hash != "sha1:da39a3ee5e6b4b0d3255bfef95601890afd80709" {
		t.Fatalf("%v %+v", err, exp)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(v3)) }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/pack.metalink")
	if !(Hoster{}).Matches(u) {
		t.Fatal("not matched")
	}
	got, err := Hoster{}.Expand(context.Background(), srv.Client(), u)
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("%v", err)
	}
	if _, err := Parse(strings.NewReader("<html/>"), "x.meta4"); err == nil {
		t.Fatal("a non metalink document was accepted")
	}
}
