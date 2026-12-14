package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestStderrChatterIsDroppedButRealErrorsAreKept(t *testing.T) {
	if os.Getenv("GODL_STDERR_PROBE") == "1" {
		quietStderr()
		for _, l := range []string{
			"",
			"(godownloader:212): Gtk-WARNING **: 22:56:00.821: Unable to acquire the address of the accessibility bus",
			"libEGL warning: DRI3 error: Could not get DRI3 device",
			"10:56PM INF [AssetFileServerFS] Handling request url=/ file=.",
			"GtkGizmo 0x1 (slider) reported min width -2",
			"10:56PM ERR something real went wrong",
			"panic: a real crash",
		} {
			fmt.Fprintln(os.Stderr, l)
		}
		time.Sleep(300 * time.Millisecond)
		return
	}
	run := func(env ...string) string {
		cmd := exec.Command(os.Args[0], "-test.run=TestStderrChatterIsDroppedButRealErrorsAreKept")
		cmd.Env = append(os.Environ(), append(env, "GODL_STDERR_PROBE=1")...)
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	got := run()
	for _, noise := range []string{"Gtk-WARNING", "libEGL", "AssetFileServerFS", "GtkGizmo"} {
		if strings.Contains(got, noise) {
			t.Fatalf("%s should be hidden: %q", noise, got)
		}
	}
	for _, keep := range []string{"something real went wrong", "a real crash"} {
		if !strings.Contains(got, keep) {
			t.Fatalf("%s must stay visible: %q", keep, got)
		}
	}
	if all := run("GODL_VERBOSE=1"); !strings.Contains(all, "Gtk-WARNING") {
		t.Fatalf("GODL_VERBOSE should show everything: %q", all)
	}
}
