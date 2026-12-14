package main

import (
	"bufio"
	"os"
	"regexp"
	"syscall"
)

var harmlessLine = regexp.MustCompile(`GtkGizmo|Gtk-WARNING|Gdk-WARNING|Gtk-Message|Gdk-Message|libEGL warning|^MESA|accessibility bus|Overriding existing handler for signal|Bubblewrap does not work|^\s*$|\bINF\b.*AssetFileServerFS`)

// GTK, Mesa and WebKit print driver and theme chatter straight to stderr, below anything GLib can intercept.
func quietStderr() {
	if os.Getenv("GODL_VERBOSE") != "" {
		return
	}
	saved, err := syscall.Dup(2)
	if err != nil {
		return
	}
	r, w, err := os.Pipe()
	if err != nil {
		return
	}
	if syscall.Dup3(int(w.Fd()), 2, 0) != nil {
		return
	}
	w.Close()
	out := os.NewFile(uintptr(saved), "stderr")
	go func() {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			if !harmlessLine.Match(sc.Bytes()) {
				out.Write(append(sc.Bytes(), '\n'))
			}
		}
	}()
}
