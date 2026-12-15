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

// Wails does not set a title on frameless GTK windows, so Wayland shells show the application id in the taskbar.
func setWindowTitles(title string) {
	gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	gio, err := purego.Dlopen("libgio-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	var toplevels func() uintptr
	var count func(model uintptr) uint32
	var item func(model uintptr, i uint32) uintptr
	var setTitle func(window uintptr, title string)
	var unref func(obj uintptr)
	purego.RegisterLibFunc(&toplevels, gtk, "gtk_window_get_toplevels")
	purego.RegisterLibFunc(&setTitle, gtk, "gtk_window_set_title")
	purego.RegisterLibFunc(&count, gio, "g_list_model_get_n_items")
	purego.RegisterLibFunc(&item, gio, "g_list_model_get_item")
	if gobj, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
		purego.RegisterLibFunc(&unref, gobj, "g_object_unref")
	}
	model := toplevels()
	if model == 0 {
		return
	}
	for i := uint32(0); i < count(model); i++ {
		if w := item(model, i); w != 0 {
			setTitle(w, title)
			if unref != nil {
				unref(w)
			}
		}
	}
}
