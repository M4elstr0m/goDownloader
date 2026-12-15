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
	if fi, err := os.Stat(filepath.Join(data, "icons", "hicolor", "256x256", "apps", appID+".png")); err != nil || fi.Size() == 0 {
		t.Fatalf("icon missing: %v", err)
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
