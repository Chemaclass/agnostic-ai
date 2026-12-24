//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <gtk/gtk.h>
#ifdef GDK_WINDOWING_X11
#include <gdk/x11/gdkx.h>
#endif

// setLastUse tells the window manager when the person last used window. It is
// false on Wayland, where no app can.
static gboolean setLastUse(GtkWidget *window, gboolean now) {
#ifdef GDK_WINDOWING_X11
	if (!GDK_IS_X11_DISPLAY(gtk_widget_get_display(window))) {
		return FALSE;
	}
	gtk_widget_realize(window);
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(window));
	G_GNUC_BEGIN_IGNORE_DEPRECATIONS
	// Zero is no time: it asks to leave the keys where they are.
	gdk_x11_surface_set_user_time(surface, now ? gdk_x11_get_server_time(surface) : 0);
	G_GNUC_END_IGNORE_DEPRECATIONS
	return TRUE;
#else
	return FALSE;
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
	application.InvokeSync(func() { C.setLastUse((*C.GtkWidget)(list), C.TRUE) })
}

// showQuietly shows the circle and leaves the keys with the app in front. It is
// false on Wayland, where the desktop may give them to each new window.
func showQuietly(circle unsafe.Pointer) bool {
	return circle != nil && application.InvokeSyncWithResult(func() bool {
		window := (*C.GtkWidget)(circle)
		if C.setLastUse(window, C.FALSE) == 0 {
			return false
		}
		C.gtk_widget_set_visible(window, C.TRUE)
		return true
	})
}
