package main

import (
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

const glibLogLevelWarning = 1 << 4

var glibDefaultHandler func(domain uintptr, level int32, msg uintptr, data uintptr)

func cString(p uintptr) string {
	if p == 0 {
		return ""
	}
	var b []byte
	for i := uintptr(0); ; i++ {
		c := *(*byte)(unsafe.Add(*(*unsafe.Pointer)(unsafe.Pointer(&p)), i))
		if c == 0 {
			return string(b)
		}
		b = append(b, c)
		if len(b) > 4096 {
			return string(b)
		}
	}
}

func isSliderWarning(msg string) bool { return strings.Contains(msg, "GtkGizmo") }

// WebKitGTK's overlay scrollbar reports a size of -2 on some GTK themes; the message is harmless
// noise that hides real warnings, so only that one is dropped.
func init() {
	lib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	var setHandler func(domain string, levels int32, cb uintptr, data uintptr) uint32
	purego.RegisterLibFunc(&setHandler, lib, "g_log_set_handler")
	purego.RegisterLibFunc(&glibDefaultHandler, lib, "g_log_default_handler")
	cb := purego.NewCallback(func(domain uintptr, level int32, msg uintptr, data uintptr) {
		if isSliderWarning(cString(msg)) {
			return
		}
		glibDefaultHandler(domain, level, msg, data)
	})
	setHandler("Gtk", glibLogLevelWarning, cb, 0)
}

func emitGtkTestWarnings() {
	lib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	var logf func(domain string, level int32, format string, arg string)
	purego.RegisterLibFunc(&logf, lib, "g_log")
	logf("Gtk", glibLogLevelWarning, "%s", "GtkGizmo 0x1 (slider) reported min width -2, but sizes must be >= 0")
	logf("Gtk", glibLogLevelWarning, "%s", "a real warning")
}
