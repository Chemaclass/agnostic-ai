//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <gtk/gtk.h>
#ifdef GDK_WINDOWING_X11
#include <gdk/x11/gdkx.h>
#endif

static gboolean showBubbleWithoutFocus(GtkWidget *window) {
#ifdef GDK_WINDOWING_X11
	if (!GDK_IS_X11_DISPLAY(gtk_widget_get_display(window))) {
		return FALSE;
	}
	gtk_widget_realize(window);
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(window));
	if (!GDK_IS_X11_SURFACE(surface)) {
		return FALSE;
	}
	// EWMH reserves zero to keep focus on the current window when this one maps.
	G_GNUC_BEGIN_IGNORE_DEPRECATIONS
	gdk_x11_surface_set_user_time(surface, 0);
	G_GNUC_END_IGNORE_DEPRECATIONS
	gtk_widget_set_visible(window, TRUE);
	return TRUE;
#else
	return FALSE;
#endif
}

// Wails names no window without a title bar, so GTK would fall back to the
// program id. GLib counts the name once per process, so it is set at load.
static void setCompanionApplicationName(void) {
	g_set_application_name("Agnostic Companion");
}
*/
import "C"

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const bubbleStartsHidden = true

func init() {
	C.setCompanionApplicationName()
}

func (s *shell) prepareStartupBubble(saved *point) {
	var start sync.Once
	// The webview starts loading after Wails creates its native window.
	s.bubble.OnWindowEvent(events.Linux.WindowLoadStarted, func(*application.WindowEvent) {
		start.Do(func() {
			s.placing.Lock()
			defer s.placing.Unlock()
			var placed *point
			if s.presenceNow() != hidden && !s.bubble.IsVisible() {
				if application.InvokeSyncWithResult(func() bool {
					window := (*C.GtkWidget)(s.bubble.NativeWindow())
					return window != nil && C.showBubbleWithoutFocus(window) != 0
				}) {
					s.bubble.SetAlwaysOnTop(true)
				} else {
					s.bubble.Show()
				}
				placed = s.startupBubblePosition(saved)
				if placed != nil {
					s.bubble.SetPosition(placed.X, placed.Y)
				}
			}
			s.watchX11BubbleMoves(placed)
		})
	})
}
