//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <gtk/gtk.h>
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

// listScreens reads the screens as they are now. Wails reads them only at the
// start, so it misses one plugged in later.
func listScreens(*application.App) []*application.Screen {
	return application.InvokeSyncWithResult(func() []*application.Screen {
		monitors := C.gdk_display_get_monitors(C.gdk_display_get_default())
		screens := make([]*application.Screen, C.g_list_model_get_n_items(monitors))
		for i := range screens {
			monitor := C.g_list_model_get_item(monitors, C.guint(i))
			var area C.GdkRectangle
			C.gdk_monitor_get_geometry((*C.GdkMonitor)(monitor), &area)
			C.g_object_unref(monitor)
			screens[i] = &application.Screen{
				IsPrimary: i == 0,
				WorkArea:  application.Rect{X: int(area.x), Y: int(area.y), Width: int(area.width), Height: int(area.height)},
			}
		}
		return screens
	})
}

// pointsWindow counts its place in points, as GTK counts its size and the
// screens. Wails counts it in the X server's pixels: two to a point at 200%.
type pointsWindow struct {
	application.Window
	pixels func() int
}

func inPoints(window application.Window) application.Window {
	return pointsWindow{window, func() int {
		return application.InvokeSyncWithResult(func() int {
			if native := window.NativeWindow(); native != nil {
				return int(C.gtk_widget_get_scale_factor((*C.GtkWidget)(native)))
			}
			return 1
		})
	}}
}

func (w pointsWindow) Position() (x, y int) {
	x, y = w.Window.Position()
	pixels := w.pixels()
	return x / pixels, y / pixels
}

func (w pointsWindow) SetPosition(x, y int) {
	pixels := w.pixels()
	w.Window.SetPosition(x*pixels, y*pixels)
}
