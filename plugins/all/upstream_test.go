package all

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const upstreamDir = "../../upstream/trunk/src/jd/plugins"

var (
	annotation = regexp.MustCompile(`(?s)@(?:Host|Decrypter)Plugin\((.*?)\)\s*public class`)
	urlsField  = regexp.MustCompile(`(?s)urls\s*=\s*\{(.*?)\}\s*(?:,|$)`)
	javaString = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
	namesField = regexp.MustCompile(`(?s)names\s*=\s*\{(.*?)\}`)
)

func javaUnescape(s string) string {
	return strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(s)
}

func upstreamPatterns(t *testing.T, file string) []*regexp.Regexp {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(upstreamDir, file))
	if err != nil {
		t.Skipf("upstream source not available (%v)", err)
	}
	m := annotation.FindStringSubmatch(string(b))
	if m == nil {
		t.Fatalf("%s: no plugin annotation found", file)
	}
	u := urlsField.FindStringSubmatch(m[1])
	if u == nil {
		t.Fatalf("%s: no urls field", file)
	}
	var out []*regexp.Regexp
	for _, lit := range javaString.FindAllStringSubmatch(u[1], -1) {
		src := javaUnescape(lit[1])
		if src == "" {
			continue
		}
		re, err := regexp.Compile("(?i)" + src)
		if err != nil {
			t.Fatalf("%s: upstream pattern %q does not compile in Go: %v", file, src, err)
		}
		out = append(out, re)
	}
	return out
}

func upstreamNames(t *testing.T, file string) []string {
	b, err := os.ReadFile(filepath.Join(upstreamDir, file))
	if err != nil {
		t.Skip("upstream source not available")
	}
	m := annotation.FindStringSubmatch(string(b))
	if m == nil {
		return nil
	}
	n := namesField.FindStringSubmatch(m[1])
	var out []string
	if n != nil {
		for _, lit := range javaString.FindAllStringSubmatch(n[1], -1) {
			out = append(out, lit[1])
		}
	}
	return out
}

func matchedByUpstream(res []*regexp.Regexp, url string) bool {
	for _, re := range res {
		if re.MatchString(url) {
			return true
		}
	}
	return false
}

func TestOurRoutingAgreesWithUpstreamPatterns(t *testing.T) {
	reg := Registry()
	cases := []struct {
		file    string
		wantFor string
		urls    []string
	}{
		{"decrypter/DropBoxComCrawler.java", "dropbox", []string{
			"https://www.dropbox.com/s/abc123/file.zip?dl=0",
			"https://www.dropbox.com/sh/abc123/AADxyz?dl=0",
			"https://www.dropbox.com/scl/fi/abc123/file.zip?rlkey=k&dl=0",
			"https://www.dropbox.com/scl/fo/abc123/folder?rlkey=k&dl=0",
		}},
		{"decrypter/GoFileIoCrawler.java", "gofile", []string{
			"https://gofile.io/d/AbC123",
			"https://gofile.io/?c=AbC123",
		}},
		{"decrypter/ArchiveOrgCrawler.java", "archive.org", []string{
			"https://archive.org/details/some-item",
		}},
		{"hoster/ArchiveOrg.java", "directhttp", []string{
			"https://archive.org/download/some-item/file.mp4",
		}},
	}
	for _, c := range cases {
		res := upstreamPatterns(t, c.file)
		for _, url := range c.urls {
			if !matchedByUpstream(res, url) {
				t.Logf("note: upstream pattern of %s does not match %s (sample may be outdated)", c.file, url)
				continue
			}
			h, _, err := reg.Find(url)
			if err != nil || h.Name() != c.wantFor {
				got := "<none>"
				if h != nil {
					got = h.Name()
				}
				t.Errorf("%s: upstream handles %s but we route it to %s (want %s)", c.file, url, got, c.wantFor)
			}
		}
	}
}

func TestOurHostsCoverUpstreamPixeldrainDomains(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(upstreamDir, "hoster/PixeldrainCom.java"))
	if err != nil {
		t.Skip("upstream source not available")
	}
	m := regexp.MustCompile(`ret\.add\(new String\[\] \{(.*?)\}\)`).FindStringSubmatch(string(b))
	if m == nil {
		t.Fatal("domain list not found upstream")
	}
	reg := Registry()
	for _, lit := range javaString.FindAllStringSubmatch(m[1], -1) {
		url := "https://" + lit[1] + "/u/abc123"
		if h, _, err := reg.Find(url); err != nil || h.Name() != "pixeldrain" {
			t.Errorf("upstream supports %s but we do not route it to pixeldrain", lit[1])
		}
	}
}
