package plugin

import (
	"net/http"
	"net/url"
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
