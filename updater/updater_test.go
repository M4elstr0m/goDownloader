package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tarGz(files map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func zipFile(files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

type fakeGitHub struct {
	srv     *httptest.Server
	tag     string
	archive []byte
	name    string
	badSum  bool
	noSums  bool
}

func newFakeGitHub(t *testing.T, osName, arch, tag string, archive []byte) *fakeGitHub {
	g := &fakeGitHub{tag: tag, archive: archive}
	ext := ".tar.gz"
	if osName == "windows" {
		ext = ".zip"
	}
	g.name = fmt.Sprintf("godownloader_%s_%s_%s%s", tag, osName, arch, ext)
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/name/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		assets := fmt.Sprintf(`{"name":%q,"browser_download_url":"%s/dl/%s"},{"name":"godownloader_%s_other_arch.tar.gz","browser_download_url":"%s/dl/x"}`, g.name, g.srv.URL, g.name, tag, g.srv.URL)
		if !g.noSums {
			assets += fmt.Sprintf(`,{"name":"checksums.txt","browser_download_url":"%s/dl/checksums.txt"}`, g.srv.URL)
		}
		fmt.Fprintf(w, `{"tag_name":%q,"body":"Fixes things","assets":[%s]}`, g.tag, assets)
	})
	mux.HandleFunc("/dl/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.Sum256(g.archive)
		s := hex.EncodeToString(sum[:])
		if g.badSum {
			s = strings.Repeat("0", 64)
		}
		fmt.Fprintf(w, "%s  %s\n%s  other.zip\n", s, g.name, strings.Repeat("1", 64))
	})
	mux.HandleFunc("/dl/"+g.name, func(w http.ResponseWriter, r *http.Request) { w.Write(g.archive) })
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

func client(g *fakeGitHub, version, osName, arch, dir string) *Client {
	return &Client{HTTP: http.DefaultClient, Repo: "owner/name", API: g.srv.URL, Version: version, OS: osName, Arch: arch, Dir: dir, AllowUnsigned: true}
}

func TestVersionComparison(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{{"v0.2.0", "v0.1.9", true}, {"v1.0.0", "v0.9.9", true}, {"v0.1.0", "v0.1.0", false}, {"v0.1.0", "v0.2.0", false}, {"v0.1.10", "v0.1.9", true}, {"v0.1.0", "v0.1.0-3-gabc", false}} {
		l, _ := parseVersion(tc.latest)
		c, _ := parseVersion(tc.current)
		if newer(l, c) != tc.want {
			t.Errorf("%s vs %s", tc.latest, tc.current)
		}
	}
	for _, bad := range []string{"dev", "", "v1.2", "1.x.3", "327e646"} {
		if _, ok := parseVersion(bad); ok {
			t.Errorf("%q must not parse", bad)
		}
	}
}

func TestDevBuildsAndMissingRepoAreDisabled(t *testing.T) {
	g := newFakeGitHub(t, "linux", "amd64", "v0.2.0", nil)
	if _, _, err := client(g, "dev", "linux", "amd64", t.TempDir()).Check(context.Background()); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("%v", err)
	}
	c := client(g, "v0.1.0", "linux", "amd64", t.TempDir())
	c.Repo = ""
	if _, _, err := c.Check(context.Background()); err != ErrDisabled {
		t.Fatalf("%v", err)
	}
}

func TestCheckReportsAvailability(t *testing.T) {
	g := newFakeGitHub(t, "linux", "amd64", "v0.2.0", tarGz(map[string]string{"x/godl": "new"}))
	info, _, err := client(g, "v0.1.0", "linux", "amd64", t.TempDir()).Check(context.Background())
	if err != nil || !info.Available || info.Latest != "v0.2.0" || info.Notes != "Fixes things" {
		t.Fatalf("%+v %v", info, err)
	}
	info, _, _ = client(g, "v0.2.0", "linux", "amd64", t.TempDir()).Check(context.Background())
	if info.Available {
		t.Fatal("same version is not an update")
	}
}

func TestApplyReplacesInstalledBinariesOnly(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "godl"), []byte("old-cli"), 0o755)
	os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("keep"), 0o644)
	arch := tarGz(map[string]string{
		"godownloader_v0.2.0_linux_amd64/godl":         "new-cli",
		"godownloader_v0.2.0_linux_amd64/godownloader": "new-ui",
		"godownloader_v0.2.0_linux_amd64/../../evil":   "attack",
		"godownloader_v0.2.0_linux_amd64/README.md":    "docs",
	})
	g := newFakeGitHub(t, "linux", "amd64", "v0.2.0", arch)
	c := client(g, "v0.1.0", "linux", "amd64", dir)
	_, rel, err := c.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	replaced, err := c.Apply(context.Background(), rel)
	if err != nil || len(replaced) != 1 || replaced[0] != "godl" {
		t.Fatalf("%v %v", replaced, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "godl")); string(b) != "new-cli" {
		t.Fatalf("binary not replaced: %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "godl.old")); string(b) != "old-cli" {
		t.Fatal("the previous binary must be kept as .old for rollback")
	}
	if _, err := os.Stat(filepath.Join(dir, "godownloader")); err == nil {
		t.Fatal("a program that was not installed must not be created")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "unrelated.txt")); string(b) != "keep" {
		t.Fatal("other files must stay")
	}
	if fi, _ := os.Stat(filepath.Join(dir, "godl")); fi.Mode()&0o111 == 0 {
		t.Fatal("new binary must be executable")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil")); err == nil {
		t.Fatal("path traversal entry was written")
	}
}

func TestApplyRefusesBadChecksumAndMissingChecksums(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "godl"), []byte("old"), 0o755)
	g := newFakeGitHub(t, "linux", "amd64", "v0.2.0", tarGz(map[string]string{"godl": "new"}))
	g.badSum = true
	c := client(g, "v0.1.0", "linux", "amd64", dir)
	_, rel, _ := c.Check(context.Background())
	if _, err := c.Apply(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("%v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "godl")); string(b) != "old" {
		t.Fatal("a failed update must not touch the installation")
	}
	g.badSum, g.noSums = false, true
	_, rel, _ = c.Check(context.Background())
	if _, err := c.Apply(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "checksums.txt") {
		t.Fatalf("%v", err)
	}
}

func TestWindowsZipAndMissingPlatform(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "godl.exe"), []byte("old"), 0o755)
	g := newFakeGitHub(t, "windows", "amd64", "v0.3.0", zipFile(map[string]string{"pkg/godl.exe": "new-win"}))
	c := client(g, "v0.1.0", "windows", "amd64", dir)
	_, rel, _ := c.Check(context.Background())
	if r, err := c.Apply(context.Background(), rel); err != nil || len(r) != 1 {
		t.Fatalf("%v %v", r, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "godl.exe")); string(b) != "new-win" {
		t.Fatal("zip update failed")
	}
	other := client(g, "v0.1.0", "plan9", "mips", dir)
	if _, err := other.Apply(context.Background(), rel); err != ErrNoAsset {
		t.Fatalf("%v", err)
	}
}

func signedRelease(t *testing.T, tamper bool, omitSig bool) (*fakeGitHub, *Client, string) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "godl"), []byte("old"), 0o755)
	archive := tarGz(map[string]string{"godl": "new"})
	g := &fakeGitHub{tag: "v0.2.0", archive: archive}
	g.name = fmt.Sprintf("godownloader_v0.2.0_linux_amd64.tar.gz")
	sum := sha256.Sum256(archive)
	sums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), g.name)
	sig := ed25519.Sign(priv, []byte(sums))
	if tamper {
		sums = strings.Replace(sums, g.name, g.name, 1) + "\n"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/name/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		assets := fmt.Sprintf(`{"name":%q,"browser_download_url":"%s/dl/pkg"},{"name":"checksums.txt","browser_download_url":"%s/dl/sums"}`, g.name, g.srv.URL, g.srv.URL)
		if !omitSig {
			assets += fmt.Sprintf(`,{"name":"checksums.txt.sig","browser_download_url":"%s/dl/sig"}`, g.srv.URL)
		}
		fmt.Fprintf(w, `{"tag_name":"v0.2.0","assets":[%s]}`, assets)
	})
	mux.HandleFunc("/dl/pkg", func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	mux.HandleFunc("/dl/sums", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sums)) })
	mux.HandleFunc("/dl/sig", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(base64.StdEncoding.EncodeToString(sig))) })
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	c := client(g, "v0.1.0", "linux", "amd64", dir)
	c.PubKey = base64.StdEncoding.EncodeToString(pub)
	return g, c, dir
}

func TestSignedReleaseIsInstalled(t *testing.T) {
	_, c, dir := signedRelease(t, false, false)
	_, rel, _ := c.Check(context.Background())
	if _, err := c.Apply(context.Background(), rel); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "godl")); string(b) != "new" {
		t.Fatal("not installed")
	}
}

func TestUnsignedOrTamperedReleaseIsRefused(t *testing.T) {
	for name, tc := range map[string][2]bool{"tampered": {true, false}, "unsigned": {false, true}} {
		_, c, dir := signedRelease(t, tc[0], tc[1])
		_, rel, _ := c.Check(context.Background())
		if _, err := c.Apply(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "signature") && !strings.Contains(err.Error(), "not signed") {
			t.Errorf("%s: %v", name, err)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "godl")); string(b) != "old" {
			t.Errorf("%s: installation was touched", name)
		}
	}
	_, c, _ := signedRelease(t, false, false)
	c.PubKey = "not-base64!!"
	_, rel, _ := c.Check(context.Background())
	if _, err := c.Apply(context.Background(), rel); err == nil {
		t.Fatal("an invalid built-in key must fail closed")
	}
}

func TestOnlyGitHubHostsOverHTTPSAreTrusted(t *testing.T) {
	c := &Client{API: defaultAPI}
	for _, bad := range []string{"http://github.com/a", "https://evil.example/a", "https://github.com.evil.example/a", "https://notgithub.com/a", "file:///etc/passwd"} {
		if c.allowedURL(bad) == nil {
			t.Errorf("%s was allowed", bad)
		}
	}
	for _, ok := range []string{"https://github.com/o/r/releases/download/v1/x.tar.gz", "https://objects.githubusercontent.com/x", "https://api.github.com/repos/o/r/releases/latest"} {
		if err := c.allowedURL(ok); err != nil {
			t.Errorf("%s was refused: %v", ok, err)
		}
	}
}

func TestBuildWithoutSigningKeyDoesNotInstall(t *testing.T) {
	g := newFakeGitHub(t, "linux", "amd64", "v0.2.0", tarGz(map[string]string{"godl": "new"}))
	c := client(g, "v0.1.0", "linux", "amd64", t.TempDir())
	c.AllowUnsigned = false
	_, rel, _ := c.Check(context.Background())
	if _, err := c.Apply(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "signing key") {
		t.Fatalf("got %v", err)
	}
}
