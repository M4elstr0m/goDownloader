package engine

import (
	"strings"
	"testing"
)

func FuzzExtractLinks(f *testing.F) {
	for _, s := range []string{"http://a/b", "see (https://x.y/z?q=1).", "ftp://h:21/p", "<a href=\"http://q\">", "", "http://", "https://[::1]:80/x", strings.Repeat("http://a ", 50)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		seen := map[string]bool{}
		for _, l := range ExtractLinks(s) {
			if seen[l] {
				t.Fatalf("duplicate %q", l)
			}
			seen[l] = true
			if !strings.Contains(l, "://") || strings.ContainsAny(l, " \t\n<>\"'") {
				t.Fatalf("bad link %q from %q", l, s)
			}
		}
	})
}
