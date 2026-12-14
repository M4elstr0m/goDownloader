package updater

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

var (
	Repo      string
	PublicKey string
)

const defaultAPI = "https://api.github.com"

var (
	ErrDisabled = errors.New("updates are not available in this build")
	ErrNoAsset  = errors.New("the release has no package for this platform")
)

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type Release struct {
	Tag    string  `json:"tag_name"`
	Notes  string  `json:"body"`
	Assets []Asset `json:"assets"`
}

type Info struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Notes     string `json:"notes"`
}

type Client struct {
	HTTP    *http.Client
	Repo    string
	API     string
	Version string
	OS      string
	Arch    string
	Dir     string
	PubKey  string

	AllowUnsigned bool
}

func New(version string) *Client {
	exe, _ := os.Executable()
	return &Client{HTTP: &http.Client{CheckRedirect: httpsOnly}, Repo: Repo, API: defaultAPI, Version: version, OS: runtime.GOOS, Arch: runtime.GOARCH, Dir: filepath.Dir(exe), PubKey: PublicKey}
}

func parseVersion(v string) ([3]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func newer(latest, current [3]int) bool {
	for i := range latest {
		if latest[i] != current[i] {
			return latest[i] > current[i]
		}
	}
	return false
}

func (c *Client) enabled() error {
	if c.Repo == "" {
		return ErrDisabled
	}
	if _, ok := parseVersion(c.Version); !ok {
		return fmt.Errorf("%w (development build %q)", ErrDisabled, c.Version)
	}
	return nil
}

func httpsOnly(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != "https" && req.URL.Hostname() != via[0].URL.Hostname() {
		return errors.New("refusing a redirect to a non-https address")
	}
	return nil
}

func trustedHost(h string) bool {
	h = strings.ToLower(h)
	return h == "github.com" || h == "api.github.com" || strings.HasSuffix(h, ".github.com") || strings.HasSuffix(h, ".githubusercontent.com")
}

func (c *Client) allowedURL(raw string) error {
	u, err := neturl.Parse(raw)
	if err != nil {
		return err
	}
	if api, err := neturl.Parse(c.API); err == nil && api.Host == u.Host && (c.API != defaultAPI || u.Scheme == "https") {
		return nil
	}
	if u.Scheme != "https" || !trustedHost(u.Hostname()) {
		return fmt.Errorf("refusing to download from %q: updates only come from GitHub over https", u.Host)
	}
	return nil
}

func (c *Client) get(ctx context.Context, url string) (*http.Response, error) {
	if err := c.allowedURL(url); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "godownloader-updater")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp, nil
}

func (c *Client) Latest(ctx context.Context) (*Release, error) {
	if err := c.enabled(); err != nil {
		return nil, err
	}
	resp, err := c.get(ctx, c.API+"/repos/"+c.Repo+"/releases/latest")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var rel Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

func (c *Client) Check(ctx context.Context) (Info, *Release, error) {
	rel, err := c.Latest(ctx)
	if err != nil {
		return Info{Current: c.Version}, nil, err
	}
	cur, _ := parseVersion(c.Version)
	lat, ok := parseVersion(rel.Tag)
	if !ok {
		return Info{Current: c.Version}, nil, fmt.Errorf("latest release has an unusable tag %q", rel.Tag)
	}
	return Info{Current: c.Version, Latest: rel.Tag, Available: newer(lat, cur), Notes: rel.Notes}, rel, nil
}

func (c *Client) pick(rel *Release) (pkg, sums *Asset, err error) {
	suffix := fmt.Sprintf("_%s_%s.", c.OS, c.Arch)
	for i := range rel.Assets {
		a := &rel.Assets[i]
		switch {
		case a.Name == "checksums.txt":
			sums = a
		case strings.Contains(a.Name, suffix) && (strings.HasSuffix(a.Name, ".tar.gz") || strings.HasSuffix(a.Name, ".zip")):
			pkg = a
		}
	}
	if pkg == nil {
		return nil, nil, ErrNoAsset
	}
	if sums == nil {
		return nil, nil, errors.New("the release has no checksums.txt, refusing to install unverified files")
	}
	return pkg, sums, nil
}

func (c *Client) verifySignature(ctx context.Context, rel *Release, sums []byte) error {
	if c.PubKey == "" {
		return nil
	}
	pub, err := base64.StdEncoding.DecodeString(c.PubKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("the built-in update key is invalid")
	}
	var sig *Asset
	for i := range rel.Assets {
		if rel.Assets[i].Name == "checksums.txt.sig" {
			sig = &rel.Assets[i]
		}
	}
	if sig == nil {
		return errors.New("the release is not signed (checksums.txt.sig missing), refusing to install")
	}
	resp, err := c.get(ctx, sig.URL)
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if err != nil {
		return err
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || !ed25519.Verify(pub, sums, signature) {
		return errors.New("the update signature does not match, refusing to install")
	}
	return nil
}

func expectedSum(sums io.Reader, name string) (string, error) {
	sc := bufio.NewScanner(sums)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum listed for %s", name)
}

func (c *Client) Apply(ctx context.Context, rel *Release) ([]string, error) {
	if err := c.enabled(); err != nil {
		return nil, err
	}
	if c.PubKey == "" && !c.AllowUnsigned {
		return nil, fmt.Errorf("%w (this build has no update signing key)", ErrDisabled)
	}
	pkg, sums, err := c.pick(rel)
	if err != nil {
		return nil, err
	}
	sresp, err := c.get(ctx, sums.URL)
	if err != nil {
		return nil, err
	}
	sumsBody, err := io.ReadAll(io.LimitReader(sresp.Body, 1<<20))
	sresp.Body.Close()
	if err != nil {
		return nil, err
	}
	if err := c.verifySignature(ctx, rel, sumsBody); err != nil {
		return nil, err
	}
	want, err := expectedSum(bytes.NewReader(sumsBody), pkg.Name)
	if err != nil {
		return nil, err
	}

	tmp, err := os.MkdirTemp("", "godl-update-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	archive := filepath.Join(tmp, pkg.Name)
	if err := c.download(ctx, pkg.URL, archive, want); err != nil {
		return nil, err
	}
	staged, err := c.extract(archive, tmp)
	if err != nil {
		return nil, err
	}
	return c.install(staged)
}

func (c *Client) download(ctx context.Context, url, dest, wantSum string) error {
	resp, err := c.get(ctx, url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != wantSum {
		return fmt.Errorf("checksum mismatch for the downloaded update (got %s)", got)
	}
	return nil
}

func (c *Client) binaryNames() map[string]bool {
	names := map[string]bool{}
	for _, n := range []string{"godl", "godownloader"} {
		if c.OS == "windows" {
			n += ".exe"
		}
		names[n] = true
	}
	return names
}

func (c *Client) extract(archive, tmp string) (map[string]string, error) {
	want := c.binaryNames()
	out := map[string]string{}
	save := func(name string, r io.Reader) error {
		dest := filepath.Join(tmp, "staged-"+name)
		f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := io.Copy(f, io.LimitReader(r, 512<<20)); err != nil {
			return err
		}
		out[name] = dest
		return nil
	}
	if strings.HasSuffix(archive, ".zip") {
		z, err := zip.OpenReader(archive)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		for _, f := range z.File {
			if base := filepath.Base(f.Name); !f.FileInfo().IsDir() && want[base] {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				err = save(base, rc)
				rc.Close()
				if err != nil {
					return nil, err
				}
			}
		}
	} else {
		f, err := os.Open(archive)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if base := filepath.Base(h.Name); h.Typeflag == tar.TypeReg && want[base] {
				if err := save(base, tr); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the update package contains no program files")
	}
	return out, nil
}

func (c *Client) install(staged map[string]string) ([]string, error) {
	var replaced []string
	for name, src := range staged {
		target := filepath.Join(c.Dir, name)
		if _, err := os.Stat(target); err != nil {
			continue
		}
		next := target + ".new"
		if err := copyFile(src, next); err != nil {
			return replaced, err
		}
		old := target + ".old"
		os.Remove(old)
		if err := os.Rename(target, old); err != nil {
			os.Remove(next)
			return replaced, err
		}
		if err := os.Rename(next, target); err != nil {
			os.Rename(old, target)
			return replaced, err
		}
		replaced = append(replaced, name)
	}
	if len(replaced) == 0 {
		return nil, errors.New("none of the program files are installed next to this program, nothing was replaced")
	}
	return replaced, nil
}

func CleanupOld() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exe)
	for _, n := range []string{"godl", "godownloader", "godl.exe", "godownloader.exe"} {
		os.Remove(filepath.Join(dir, n+".old"))
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
