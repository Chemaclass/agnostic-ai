//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <gtk/gtk.h>
#ifdef GDK_WINDOWING_X11
#include <gdk/x11/gdkx.h>
#endif

static void preferX11(void) {
	gdk_set_allowed_backends("x11,wayland,*");
}

static gboolean windowsOnX11(void) {
#ifdef GDK_WINDOWING_X11
	return GDK_IS_X11_DISPLAY(gdk_display_get_default());
#else
	return FALSE;
#endif
}
*/
import "C"

import (
	"os"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func init() {
	windowsOnX11 = func() bool {
		return application.InvokeSyncWithResult(func() bool { return C.windowsOnX11() != 0 })
	}
}

// preferX11 runs the companion through XWayland on a Wayland desktop where that
// helps. There an app can keep its place, stay over other windows and leave the
// keys alone, which Wayland leaves to the desktop. Call it before GTK starts.
// GDK_BACKEND in the environment still wins; setting it here instead would
// also reach each browser and terminal the companion opens.
func preferX11() {
	if betterOnX11(os.Getenv) {
		C.preferX11()
	}
}

// betterOnX11 is true on GNOME and Plasma. Others, such as Sway, place X11
// windows themselves too, and blur them on a scaled screen.
func betterOnX11(getenv func(string) string) bool {
	desktops := strings.Split(getenv("XDG_CURRENT_DESKTOP"), ":")
	return slices.Contains(desktops, "GNOME") || slices.Contains(desktops, "KDE")
}
