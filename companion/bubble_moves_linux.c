//go:build linux && cgo && !gtk3 && !android && !server && !purego

#include <gtk/gtk.h>
#include "_cgo_export.h"

#ifdef GDK_WINDOWING_X11
#include <gdk/x11/gdkx.h>

static const char move_handle[] = "agnostic-companion-move-handle";

static gboolean bubbleXEvent(GdkX11Display *display G_GNUC_UNUSED, gpointer raw, GtkWidget *window) {
	const XEvent *event = raw;
	if (event == NULL || event->type != ConfigureNotify || !gtk_widget_get_mapped(window)) {
		return FALSE;
	}

	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(window));
	if (GDK_IS_X11_SURFACE(surface)) {
		G_GNUC_BEGIN_IGNORE_DEPRECATIONS
		Window xid = gdk_x11_surface_get_xid(surface);
		G_GNUC_END_IGNORE_DEPRECATIONS
		if (event->xconfigure.window == xid) {
			companionX11BubbleMoved((uintptr_t)g_object_get_data(G_OBJECT(window), move_handle));
		}
	}
	return FALSE;
}

static void releaseBubbleMoves(gpointer handle) {
	companionX11BubbleMovesClosed((uintptr_t)handle);
}
#endif

int observeX11BubbleMoves(void *native, uintptr_t handle) {
#ifdef GDK_WINDOWING_X11
	GtkWidget *window = native;
	if (window == NULL) {
		return 0;
	}
	GdkDisplay *display = gtk_widget_get_display(window);
	if (!GDK_IS_X11_DISPLAY(display)) {
		return 0;
	}
	g_object_set_data_full(G_OBJECT(window), move_handle, (gpointer)handle, releaseBubbleMoves);
	g_signal_connect_object(display, "xevent", G_CALLBACK(bubbleXEvent), G_OBJECT(window), 0);
	return 1;
#else
	return 0;
#endif
}
