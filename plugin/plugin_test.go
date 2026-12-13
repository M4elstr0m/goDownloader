package plugin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestFileName(t *testing.T) {
	u := func(s string) *url.URL { x, _ := url.Parse(s); return x }
	cases := []struct {
		cd, raw, want string
	}{
		{`attachment; filename="a b.zip"`, "http://h/x/y", "a b.zip"},
		{`attachment; filename*=UTF-8''caf%C3%A9.txt`, "http://h/x", "café.txt"},
		{"", "http://h/dir/file%20one.iso?x=1", "file one.iso"},
		{`attachment; filename="../../etc/passwd"`, "http://h/", "_.._etc_passwd"},
		{"", "http://example.org/", "example.org"},
	}
	for _, c := range cases {
		h := http.Header{}
		if c.cd != "" {
			h.Set("Content-Disposition", c.cd)
		}
		if got := FileName(h, u(c.raw)); got != c.want {
			t.Errorf("%q %q: got %q want %q", c.cd, c.raw, got, c.want)
		}
	}
}

func TestSanitizeNeverEscapes(t *testing.T) {
	for _, in := range []string{"..", "../x", `a\b`, "con:x"} {
		if got := Sanitize(in); got == ".." || got == "../x" {
			t.Errorf("unsafe %q", got)
		}
	}
}

func FuzzSanitizeNeverEscapes(f *testing.F) {
	for _, s := range []string{"a.txt", "../../etc/passwd", `..\..\x`, "con:", "\x00evil", "...", " ", strings.Repeat("a", 500) + ".zip", "日本語.txt"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := Sanitize(s)
		if strings.ContainsAny(got, `/\:*?"<>|`) || strings.Contains(got, "\x00") {
			t.Fatalf("unsafe %q from %q", got, s)
		}
		if got == "." || got == ".." || strings.HasPrefix(got, ".") {
			t.Fatalf("hidden or relative name %q from %q", got, s)
		}
		if len(got) > 200 {
			t.Fatalf("too long: %d", len(got))
		}
	})
}

func FuzzFileNameFromHeadersAndURL(f *testing.F) {
	f.Add(`attachment; filename="a.zip"`, "http://h/x/y.bin")
	f.Add(`attachment; filename*=UTF-8''%e2%82%ac.txt`, "http://h/")
	f.Add(`inline; filename="../../x"`, "http://h/%2e%2e/%2e%2e/etc")
	f.Add("garbage;;;", "http://[::1]/p")
	f.Fuzz(func(t *testing.T, cd, raw string) {
		u, err := url.Parse(raw)
		if err != nil {
			return
		}
		h := http.Header{}
		h.Set("Content-Disposition", cd)
		got := FileName(h, u)
		if got == "" || strings.ContainsAny(got, `/\`) || got == "." || got == ".." {
			t.Fatalf("unsafe file name %q from %q %q", got, cd, raw)
		}
	})
}
