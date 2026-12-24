//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4 x11

#include <gtk/gtk.h>
#ifdef GDK_WINDOWING_X11
#include <gdk/x11/gdkx.h>
#include <X11/XKBlib.h>
#endif

#ifdef GDK_WINDOWING_X11
// aboutToShow keeps window out of task bars and says whether it wants the keys.
// It returns NULL for a native Wayland window, which can say neither.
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

#ifdef GDK_WINDOWING_X11
// keepHeight holds list at its full height, or at most of the lowest screen's.
// Plasma on Wayland reports the free area at half its size on a 200% screen, and
// GTK cuts a window without a minimum down to that.
static void keepHeight(GtkWidget *list) {
	int height;
	gtk_window_get_default_size(GTK_WINDOW(list), NULL, &height);
	GListModel *monitors = gdk_display_get_monitors(gtk_widget_get_display(list));
	for (guint i = 0; i < g_list_model_get_n_items(monitors); i++) {
		GdkMonitor *monitor = g_list_model_get_item(monitors, i);
		GdkRectangle area;
		gdk_monitor_get_geometry(monitor, &area);
		g_object_unref(monitor);
		height = MIN(height, area.height * 9 / 10);
	}
	gtk_widget_set_size_request(list, -1, height);
}

// stopRepeats ends the repeat of each key that is down. The server drops a
// repeat when its key may no longer repeat, and the key may again right after.
static void stopRepeats(Display *display) {
	char down[XkbPerKeyBitArraySize];
	XQueryKeymap(display, down);
	XkbDescPtr keyboard = XkbAllocKeyboard();
	if (keyboard == NULL) {
		return;
	}
	if (XkbGetControls(display, XkbPerKeyRepeatMask, keyboard) == Success) {
		char allowed[XkbPerKeyBitArraySize];
		gboolean any = FALSE;
		for (int i = 0; i < XkbPerKeyBitArraySize; i++) {
			allowed[i] = keyboard->ctrls->per_key_repeat[i];
			keyboard->ctrls->per_key_repeat[i] &= ~down[i];
			any |= allowed[i] != (char)keyboard->ctrls->per_key_repeat[i];
		}
		if (any) {
			XkbSetControls(display, XkbPerKeyRepeatMask, keyboard);
			memcpy(keyboard->ctrls->per_key_repeat, allowed, sizeof allowed);
			XkbSetControls(display, XkbPerKeyRepeatMask, keyboard);
			XFlush(display);
		}
	}
	XkbFreeKeyboard(keyboard, 0, True);
}

// The keys of a shortcut reach the list within a few of these checks, and
// start to repeat much later.
enum { checkEvery = 25, checksWithKeys = 8, checksInAll = 80 };

typedef struct {
	GtkWidget *list;
	int withKeys, inAll;
} keyCheck;

static gboolean checkKeys(gpointer data) {
	keyCheck *check = data;
	if (check->list != NULL && gtk_window_is_active(GTK_WINDOW(check->list))) {
		G_GNUC_BEGIN_IGNORE_DEPRECATIONS
		stopRepeats(gdk_x11_display_get_xdisplay(gtk_widget_get_display(check->list)));
		G_GNUC_END_IGNORE_DEPRECATIONS
		check->withKeys++;
	}
	if (check->list != NULL && check->withKeys < checksWithKeys && ++check->inAll < checksInAll) {
		return G_SOURCE_CONTINUE;
	}
	g_clear_weak_pointer(&check->list);
	g_free(check);
	return G_SOURCE_REMOVE;
}

// ignoreHeldKeys keeps the keys of the shortcut that opened list out of its
// text. GNOME on Wayland hides their release from XWayland, which then repeats
// the last one until another key is pressed.
static void ignoreHeldKeys(GtkWidget *list) {
	keyCheck *check = g_new0(keyCheck, 1);
	g_set_weak_pointer(&check->list, list);
	g_timeout_add(checkEvery, checkKeys, check);
}
#endif

// repeatAfter is how many ms a held key takes until it repeats, and 0 for a
// native Wayland app. XWayland takes the times from the desktop's settings.
static unsigned int repeatAfter(void) {
	unsigned int first = 0, next = 0;
#ifdef GDK_WINDOWING_X11
	GdkDisplay *display = gdk_display_get_default();
	if (GDK_IS_X11_DISPLAY(display)) {
		G_GNUC_BEGIN_IGNORE_DEPRECATIONS
		XkbGetAutoRepeatRate(gdk_x11_display_get_xdisplay(display), XkbUseCoreKbd, &first, &next);
		G_GNUC_END_IGNORE_DEPRECATIONS
	}
#endif
	return MAX(first, next);
}

static void claimKeys(GtkWidget *list, gboolean onWayland) {
#ifdef GDK_WINDOWING_X11
	if (aboutToShow(list, TRUE) == NULL) {
		return;
	}
	keepHeight(list);
	if (onWayland) {
		ignoreHeldKeys(list);
	}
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
	"os"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func init() {
	keyRepeat = func() time.Duration {
		return application.InvokeSyncWithResult(func() time.Duration { return time.Duration(C.repeatAfter()) * time.Millisecond })
	}
}

// claimKeys lets the list take the keys as it shows. Under X11, Plasma refuses
// them to a window used before the one that has them, and neither the shortcut
// nor a second start counts as use of the list.
func claimKeys(list unsafe.Pointer) {
	if list == nil {
		return
	}
	var wayland C.gboolean
	if onWayland(os.Getenv) {
		wayland = 1
	}
	application.InvokeSync(func() { C.claimKeys((*C.GtkWidget)(list), wayland) })
}

// showQuietly shows the circle and leaves the keys with the app in front. It is
// false for a native Wayland window, since the desktop may give the keys to each new one.
func showQuietly(circle unsafe.Pointer) bool {
	return circle != nil && application.InvokeSyncWithResult(func() bool { return C.showQuietly((*C.GtkWidget)(circle)) != 0 })
}
