package main

import (
	"github.com/ebitengine/purego"
)

const transparentWindowCSS = "window.background, window.background.csd, window.background.solid-csd { background-color: transparent; background-image: none; box-shadow: none; }"

// Wails leaves the GTK 4 window background opaque, which hides the see-through Glass theme.
// Every other theme paints its own opaque page, so the window can always be transparent.
func makeWindowTransparent() {
	lib, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	var newProvider func() uintptr
	var getDisplay func() uintptr
	var addProvider func(display, provider uintptr, priority uint32)
	purego.RegisterLibFunc(&newProvider, lib, "gtk_css_provider_new")
	purego.RegisterLibFunc(&getDisplay, lib, "gdk_display_get_default")
	purego.RegisterLibFunc(&addProvider, lib, "gtk_style_context_add_provider_for_display")
	display := getDisplay()
	if display == 0 {
		return
	}
	provider := newProvider()
	if sym, err := purego.Dlsym(lib, "gtk_css_provider_load_from_string"); err == nil && sym != 0 {
		var load func(provider uintptr, css string)
		purego.RegisterFunc(&load, sym)
		load(provider, transparentWindowCSS)
	} else if sym, err := purego.Dlsym(lib, "gtk_css_provider_load_from_data"); err == nil && sym != 0 {
		var load func(provider uintptr, css string, length int64)
		purego.RegisterFunc(&load, sym)
		load(provider, transparentWindowCSS, -1)
	} else {
		return
	}
	addProvider(display, provider, 800)
}
