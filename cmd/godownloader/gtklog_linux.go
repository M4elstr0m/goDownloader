package main

/*
#cgo pkg-config: glib-2.0
#include <glib.h>
#include <string.h>

static void dropSliderWarning(const gchar *domain, GLogLevelFlags level, const gchar *msg, gpointer data) {
	if (msg != NULL && strstr(msg, "GtkGizmo") != NULL) {
		return;
	}
	g_log_default_handler(domain, level, msg, data);
}

static void installGtkLogFilter(void) {
	g_log_set_handler("Gtk", G_LOG_LEVEL_WARNING, dropSliderWarning, NULL);
}

static void emitTestWarnings(void) {
	g_log("Gtk", G_LOG_LEVEL_WARNING, "GtkGizmo 0x1 (slider) reported min width -2, but sizes must be >= 0");
	g_log("Gtk", G_LOG_LEVEL_WARNING, "a real warning");
}
*/
import "C"

// WebKitGTK's overlay scrollbar reports a size of -2 on some GTK themes; the message is harmless
// noise that hides real warnings, so only that one is dropped.
func init() { C.installGtkLogFilter() }

func emitGtkTestWarnings() { C.emitTestWarnings() }
