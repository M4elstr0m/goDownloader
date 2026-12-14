package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"godownloader/accounts"
)

func newThemeService(t *testing.T) (*Service, string) {
	cfg := t.TempDir()
	svc, err := NewService("t", Paths{Config: cfg, Downloads: t.TempDir(), Secrets: &accounts.MemoryStore{}})
	if err != nil {
		t.Fatal(err)
	}
	return svc, cfg
}

func TestValidateThemeCSS(t *testing.T) {
	ok := []string{
		":root { --color-window: #000; }",
		"body { background: url(data:image/png;base64,AAAA); }",
		"body { background: url(\"data:image/svg+xml;utf8,<svg/>\"); }",
		"/* name: x */ .tb { width: 40px }",
	}
	for _, css := range ok {
		if err := ValidateThemeCSS(css); err != nil {
			t.Errorf("%q: %v", css, err)
		}
	}
	bad := map[string]string{
		`@import "https://evil.example/x.css";`:                 "@import",
		`@IMPORT url(a.css);`:                                   "@import",
		`body { background: url(https://x.example/t.png); }`:    "internet",
		`body { background: url( 'http://x.example/t.png' ); }`: "internet",
		`body { background: url(//x.example/t.png); }`:          "internet",
		`a { width: expression(alert(1)); }`:                    "script",
		`a { background: url(javascript:alert(1)); }`:           "internet",
		"</style><script>alert(1)</script>":                     "script",
		strings.Repeat("a", maxThemeBytes+1):                    "512",
	}
	for css, want := range bad {
		if err := ValidateThemeCSS(css); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40q: %v", css, err)
		}
	}
}

func TestInstallListExportDelete(t *testing.T) {
	svc, cfg := newThemeService(t)
	list := svc.Themes()
	if len(list) < 6 || list[0].ID != "" || !list[0].Builtin || list[5].ID != "light" {
		t.Fatalf("built-ins: %+v", list)
	}
	if list[2].Name != "Classic Light" {
		t.Fatalf("metadata not parsed: %+v", list[2])
	}
	info, err := svc.InstallTheme("ocean", "/* name: Ocean\n author: me\n description: Blue */\n:root { --color-window: #012; }")
	if err != nil || info.Name != "Ocean" || info.Author != "me" || info.Description != "Blue" {
		t.Fatalf("%+v %v", info, err)
	}
	if got := svc.Themes(); len(got) != 5 || got[4].ID != "ocean" || got[4].Builtin {
		t.Fatalf("%+v", got)
	}
	css, err := svc.ThemeCSS("ocean")
	if err != nil || !strings.Contains(css, "#012") {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg, "themes", "ocean.css")); err != nil {
		t.Fatal(err)
	}
	svc.UpdateSettings(map[string]any{"theme": "ocean"})
	if err := svc.DeleteTheme("ocean"); err != nil {
		t.Fatal(err)
	}
	if svc.Settings().Theme != "" {
		t.Fatal("deleting the active theme must fall back to the default")
	}
	if _, err := svc.ThemeCSS("ocean"); err == nil {
		t.Fatal("deleted")
	}
}

func TestThemeNamesAndBuiltinsAreProtected(t *testing.T) {
	svc, _ := newThemeService(t)
	for _, id := range []string{"../x", "a/b", "", ".hidden", "with space", strings.Repeat("a", 65)} {
		if _, err := svc.InstallTheme(id, "a{}"); err == nil {
			t.Errorf("%q must be rejected", id)
		}
		if _, err := svc.ThemeCSS(id); id != "" && err == nil {
			t.Errorf("%q must not be readable", id)
		}
	}
	if _, err := svc.InstallTheme("light", "a{}"); err == nil {
		t.Fatal("built-in names are reserved")
	}
	if err := svc.DeleteTheme("light"); err == nil {
		t.Fatal("built-ins cannot be deleted")
	}
	if _, err := svc.InstallTheme("evil", "@import 'x';"); err == nil {
		t.Fatal("invalid css must not be stored")
	}
	if css, err := svc.ThemeCSS(""); err != nil || css != "" {
		t.Fatal("default theme is the base stylesheet, nothing to overlay")
	}
}

func TestTemplateAndCustomCSS(t *testing.T) {
	svc, _ := newThemeService(t)
	tpl := svc.ThemeTemplate()
	if !strings.Contains(tpl, "--color-window") || !strings.Contains(tpl, "name: My theme") {
		t.Fatal("template must list the variables")
	}
	if err := ValidateThemeCSS(tpl); err != nil {
		t.Fatalf("the template must itself be valid: %v", err)
	}
	if svc.CustomCSS() != "" {
		t.Fatal("empty at start")
	}
	if err := svc.SetCustomCSS("body{outline:1px solid red}"); err != nil || svc.CustomCSS() == "" {
		t.Fatalf("%v", err)
	}
	if err := svc.SetCustomCSS("@import 'x';"); err == nil {
		t.Fatal("custom css is validated too")
	}
}

func TestBrokenUserThemeFilesAreIgnored(t *testing.T) {
	svc, cfg := newThemeService(t)
	os.MkdirAll(filepath.Join(cfg, "themes"), 0o755)
	os.WriteFile(filepath.Join(cfg, "themes", "good.css"), []byte("a{}"), 0o644)
	os.WriteFile(filepath.Join(cfg, "themes", "bad name.css"), []byte("a{}"), 0o644)
	os.WriteFile(filepath.Join(cfg, "themes", "light.css"), []byte("a{}"), 0o644)
	os.WriteFile(filepath.Join(cfg, "themes", "readme.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(cfg, "themes", "tainted.css"), []byte("@import 'x';"), 0o644)
	var ids []string
	for _, th := range svc.Themes() {
		ids = append(ids, th.ID)
	}
	if got := strings.Join(ids, ","); got != ",arasaka,ctos,cyberpunk,glass,light,netwatch,obsidian,good,tainted" {
		t.Fatalf("%s", got)
	}
	if _, err := svc.ThemeCSS("tainted"); err == nil {
		t.Fatal("a theme file that was edited by hand to include @import must not load")
	}
}

func FuzzValidateThemeCSSNeverPanics(f *testing.F) {
	for _, s := range []string{"a{}", "@import 'x'", "url(", "/* name: ", strings.Repeat("{", 1000)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if ValidateThemeCSS(s) == nil {
			info := themeMeta("x", s)
			if info.ID != "x" {
				t.Fatal("metadata parsing must keep the id")
			}
		}
	})
}
