//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <gtk/gtk.h>
#ifdef GDK_WINDOWING_X11
#include <gdk/x11/gdkx.h>
#endif

#ifdef GDK_WINDOWING_X11
// aboutToShow keeps window out of task bars and says whether it wants the keys.
// It returns NULL on Wayland, where an app can say neither.
static GdkSurface *aboutToShow(GtkWidget *window, gboolean wantsKeys) {
	if (!GDK_IS_X11_DISPLAY(gtk_widget_get_display(window))) {
		return NULL;
	}
	gtk_widget_realize(window);
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(window));
	G_GNUC_BEGIN_IGNORE_DEPRECATIONS
	gdk_x11_surface_set_skip_taskbar_hint(surface, TRUE);
	gdk_x11_surface_set_skip_pager_hint(surface, TRUE);
	// A window manager compares when each window was used last. Zero asks to
	// leave the keys where they are.
	gdk_x11_surface_set_user_time(surface, wantsKeys ? gdk_x11_get_server_time(surface) : 0);
	G_GNUC_END_IGNORE_DEPRECATIONS
	return surface;
}
#endif

static void claimKeys(GtkWidget *list) {
#ifdef GDK_WINDOWING_X11
	aboutToShow(list, TRUE);
#endif
}

static gboolean showQuietly(GtkWidget *circle) {
#ifdef GDK_WINDOWING_X11
	const guint32 everyWorkspace = 0xFFFFFFFF;
	GdkSurface *surface = aboutToShow(circle, FALSE);
	if (surface != NULL) {
		gtk_widget_set_visible(circle, TRUE);
		G_GNUC_BEGIN_IGNORE_DEPRECATIONS
		gdk_x11_surface_move_to_desktop(surface, everyWorkspace);
		G_GNUC_END_IGNORE_DEPRECATIONS
		return TRUE;
	}
#endif
	return FALSE;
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
	application.InvokeSync(func() { C.claimKeys((*C.GtkWidget)(list)) })
}

// showQuietly shows the circle and leaves the keys with the app in front. It is
// false on Wayland, where the desktop may give them to each new window.
func showQuietly(circle unsafe.Pointer) bool {
	return circle != nil && application.InvokeSyncWithResult(func() bool { return C.showQuietly((*C.GtkWidget)(circle)) != 0 })
}
