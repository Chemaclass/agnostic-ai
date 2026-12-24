//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <gtk/gtk.h>
#ifdef GDK_WINDOWING_X11
#include <gdk/x11/gdkx.h>
#endif

static void usedNow(GtkWidget *window) {
#ifdef GDK_WINDOWING_X11
	if (!GDK_IS_X11_DISPLAY(gtk_widget_get_display(window))) {
		return;
	}
	gtk_widget_realize(window);
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(window));
	G_GNUC_BEGIN_IGNORE_DEPRECATIONS
	gdk_x11_surface_set_user_time(surface, gdk_x11_get_server_time(surface));
	G_GNUC_END_IGNORE_DEPRECATIONS
#endif
}
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// claimKeys lets the list take the keys as it shows. Under X11, Plasma refuses
// them to a window used before the one that has them, and neither the shortcut
// nor a second start counts as use of the list.
func claimKeys(list unsafe.Pointer) {
	if list == nil {
		return
	}
	application.InvokeSync(func() { C.usedNow((*C.GtkWidget)(list)) })
}
