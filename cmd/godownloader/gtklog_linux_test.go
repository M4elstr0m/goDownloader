package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestOnlyTheSliderWarningIsDropped(t *testing.T) {
	if os.Getenv("GODL_GTK_PROBE") == "1" {
		emitGtkTestWarnings()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestOnlyTheSliderWarningIsDropped")
	cmd.Env = append(os.Environ(), "GODL_GTK_PROBE=1")
	out, _ := cmd.CombinedOutput()
	got := string(out)
	if strings.Contains(got, "GtkGizmo") || !strings.Contains(got, "a real warning") {
		t.Fatalf("unexpected output: %q", got)
	}
}
