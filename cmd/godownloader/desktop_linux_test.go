package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopEntryIsWrittenOnceAndNeverOverwritesSomeoneElses(t *testing.T) {
	data := t.TempDir()
	if _, err := registerDesktopEntry(data); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(data, "applications", appID+".desktop")
	b, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Icon=" + appID, "StartupWMClass=" + appID, "Exec="} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("missing %q in %s", want, b)
		}
	}
	for _, px := range []string{"16", "32", "48", "64", "128", "256"} {
		if fi, err := os.Stat(filepath.Join(data, "icons", "hicolor", px+"x"+px, "apps", appID+".png")); err != nil || fi.Size() == 0 {
			t.Fatalf("the %s pixel icon is missing: %v", px, err)
		}
	}
	if changed, err := registerDesktopEntry(data); err != nil || changed {
		t.Fatal("a second start must change nothing", changed, err)
	}

	mine := "[Desktop Entry]\nName=custom\n"
	os.WriteFile(entry, []byte(mine), 0o644)
	registerDesktopEntry(data)
	if got, _ := os.ReadFile(entry); string(got) != mine {
		t.Fatalf("a desktop file the user wrote was replaced: %s", got)
	}
}

func TestExecWithSpacesIsQuoted(t *testing.T) {
	if got := quoteExec("/home/a b/godownloader"); got != `"/home/a b/godownloader"` {
		t.Fatal(got)
	}
}

func TestAnOlderScalableIconIsReplacedBecauseItWinsOverThePNG(t *testing.T) {
	data := t.TempDir()
	svg := filepath.Join(data, "icons", "hicolor", "scalable", "apps", appID+".svg")
	os.MkdirAll(filepath.Dir(svg), 0o755)
	os.WriteFile(svg, []byte("<svg>old logo</svg>"), 0o644)
	changed, err := registerDesktopEntry(data)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if got, _ := os.ReadFile(svg); string(got) == "<svg>old logo</svg>" || len(got) < 1000 {
		t.Fatalf("the old scalable icon must be replaced: %d bytes", len(got))
	}
	if _, err := os.Stat(filepath.Join(data, "icons", "hicolor", "scalable", "apps", "other.svg")); err == nil {
		t.Fatal("only our own icon may be touched")
	}
}

func TestBinariesFromGoRunAndGoTestNeverBecomeTheStartMenuEntry(t *testing.T) {
	tmp := os.TempDir()
	for exe, want := range map[string]bool{
		"/home/u/.cache/go-build/80/abc-d/godownloader":                  true,
		filepath.Join(tmp, "go-build123", "b001", "exe", "godownloader"): true,
		filepath.Join(tmp, "x", "godownloader"):                          true,
		"/home/u/.local/bin/godownloader":                                false,
		"/home/u/Dev/goDownloader/bin/godownloader":                      false,
	} {
		if temporaryBuild(exe) != want {
			t.Errorf("%s: want %v", exe, want)
		}
	}
}
