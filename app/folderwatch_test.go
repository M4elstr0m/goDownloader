package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParseCrawlJobFormats(t *testing.T) {
	js, err := parseCrawlJobs([]byte(`[{"text":"https://example.org/a.zip","packageName":"P","autoStart":"TRUE"},{"text":"https://example.org/b.zip","enabled":"FALSE"}]`))
	if err != nil || len(js) != 2 || js[0].PackageName != "P" || !truthy(js[0].AutoStart, false) || truthy(js[1].Enabled, true) {
		t.Fatalf("%+v %v", js, err)
	}
	pr, err := parseCrawlJobs([]byte("text=https://example.org/c.zip\npackageName=Q\nautoStart=FALSE\n->NEW ENTRY<-\ntext=https://example.org/d.zip\n"))
	if err != nil || len(pr) != 2 || pr[0].PackageName != "Q" || truthy(pr[0].AutoStart, true) {
		t.Fatalf("%+v %v", pr, err)
	}
	if _, err := parseCrawlJobs([]byte("garbage")); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestWatchFolderAddsLinksAndMarksFiles(t *testing.T) {
	_, svc := newAPI(t)
	dir := t.TempDir()
	if _, err := svc.UpdateSettings(map[string]any{"watchDir": dir}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "one.crawljob"), []byte(`{"text":"https://example.org/a.zip https://example.org/b.zip","packageName":"Watched"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "bad.crawljob"), []byte("nonsense"), 0o644)
	if n := svc.ScanWatchFolder(context.Background()); n != 2 {
		t.Fatalf("%d links", n)
	}
	for _, name := range []string{"one.crawljob.added", "bad.crawljob.failed"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	pk := 0
	for _, l := range svc.Links() {
		if l.Package == "Watched" {
			pk++
		}
	}
	if pk != 2 {
		t.Fatalf("%d in package", pk)
	}
	if n := svc.ScanWatchFolder(context.Background()); n != 0 {
		t.Fatalf("rescanned %d", n)
	}
}

func TestClipboardAddsOnlySupportedLinksOnce(t *testing.T) {
	_, svc := newAPI(t)
	ctx := context.Background()
	text := "look https://pixeldrain.com/u/abcd1234 and https://example.org/page.html"
	if n := svc.ClipboardTick(ctx, text); n != 0 {
		t.Fatalf("monitor is off by default, added %d", n)
	}
	if _, err := svc.UpdateSettings(map[string]any{"clipboardMonitor": true}); err != nil {
		t.Fatal(err)
	}
	if n := svc.ClipboardTick(ctx, text); n != 1 {
		t.Fatalf("added %d", n)
	}
	if n := svc.ClipboardTick(ctx, text); n != 0 {
		t.Fatalf("same clipboard added again: %d", n)
	}
	if n := svc.ClipboardTick(ctx, "no links"); n != 0 {
		t.Fatal(n)
	}
}
