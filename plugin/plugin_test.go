package plugin

import (
	"context"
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

type named struct{ name string }

func (n named) Name() string            { return n.name }
func (n named) Matches(u *url.URL) bool { return strings.HasSuffix(u.Host, n.name+".test") }
func (n named) Resolve(context.Context, *http.Client, *url.URL) (*Resolved, error) {
	return nil, nil
}

func TestDisabledPluginsAreSkippedAndListed(t *testing.T) {
	r := &Registry{}
	r.Register(named{"alpha"})
	r.SetFallback(named{"any"})
	u := "http://x.alpha.test/f"
	if h, _, err := r.Find(u); err != nil || h.Name() != "alpha" {
		t.Fatalf("%v %v", h, err)
	}
	r.SetDisabled([]string{"alpha"})
	if _, _, err := r.Find(u); err == nil {
		t.Fatal("with the plugin disabled and a fallback that does not match, nothing handles it")
	}
	list := r.List()
	if len(list) != 2 || list[0].Name != "alpha" || list[0].Fallback || !list[1].Fallback {
		t.Fatalf("%+v", list)
	}
	r.SetDisabled(nil)
	if h, _, _ := r.Find(u); h == nil || h.Name() != "alpha" {
		t.Fatal("re-enabled")
	}
}
