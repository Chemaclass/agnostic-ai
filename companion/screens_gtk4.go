//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <gtk/gtk.h>

// pageZoom is how much larger WebKit draws each page than the window it is in:
// the dots per inch the desktop asks for, of which 96 are the usual ones.
static double pageZoom(void) {
	int dpi = 0;
	GtkSettings *settings = gtk_settings_get_default();
	if (settings != NULL) {
		g_object_get(settings, "gtk-xft-dpi", &dpi, NULL);
	}
	return MAX(1, dpi / 1024.0 / 96);
}
*/
import "C"

import (
	"math"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// listScreens reads the screens as they are now, in the points of pointsWindow.
// Wails reads them only at the start, so it misses one plugged in later.
func listScreens(*application.App) []*application.Screen {
	return application.InvokeSyncWithResult(func() []*application.Screen {
		zoom := float64(C.pageZoom())
		monitors := C.gdk_display_get_monitors(C.gdk_display_get_default())
		screens := make([]*application.Screen, C.g_list_model_get_n_items(monitors))
		for i := range screens {
			monitor := C.g_list_model_get_item(monitors, C.guint(i))
			var area C.GdkRectangle
			C.gdk_monitor_get_geometry((*C.GdkMonitor)(monitor), &area)
			C.g_object_unref(monitor)
			screens[i] = &application.Screen{
				IsPrimary: i == 0,
				WorkArea:  inPagePoints(application.Rect{X: int(area.x), Y: int(area.y), Width: int(area.width), Height: int(area.height)}, zoom),
			}
		}
		return screens
	})
}

// pointsWindow counts its place and size in points of its page, so a page
// always gets the room it was drawn for. Wails counts the place in the X
// server's pixels, two to a GTK pixel at 200%, and the size in GTK's. Plasma's
// X11 apps at 150% get no larger pixels but a page zoom of 1.5.
type pointsWindow struct {
	application.Window
	scale func() (pixels, zoom float64)
}

func inPoints(window application.Window) application.Window {
	return pointsWindow{window, func() (pixels, zoom float64) {
		application.InvokeSync(func() {
			pixels, zoom = 1, float64(C.pageZoom())
			if native := window.NativeWindow(); native != nil {
				pixels = float64(C.gtk_widget_get_scale_factor((*C.GtkWidget)(native)))
			}
		})
		return pixels, zoom
	}}
}

func inPagePoints(area application.Rect, zoom float64) application.Rect {
	points := func(length int) int { return int(float64(length) / zoom) }
	return application.Rect{X: points(area.X), Y: points(area.Y), Width: points(area.Width), Height: points(area.Height)}
}

func scaled(length int, by float64) int { return int(math.Round(float64(length) * by)) }

// GetScreen is the window's screen, counted as listScreens counts it.
func (w pointsWindow) GetScreen() (*application.Screen, error) {
	screen, err := w.Window.GetScreen()
	if err != nil || screen == nil {
		return screen, err
	}
	_, zoom := w.scale()
	counted := *screen
	counted.WorkArea = inPagePoints(screen.WorkArea, zoom)
	return &counted, nil
}

func (w pointsWindow) Position() (x, y int) {
	x, y = w.Window.Position()
	pixels, zoom := w.scale()
	return scaled(x, 1/(pixels*zoom)), scaled(y, 1/(pixels*zoom))
}

func (w pointsWindow) SetPosition(x, y int) {
	pixels, zoom := w.scale()
	w.Window.SetPosition(scaled(x, pixels*zoom), scaled(y, pixels*zoom))
}

func (w pointsWindow) Size() (width, height int) {
	width, height = w.Window.Size()
	_, zoom := w.scale()
	return scaled(width, 1/zoom), scaled(height, 1/zoom)
}

func (w pointsWindow) SetSize(width, height int) application.Window {
	_, zoom := w.scale()
	w.Window.SetSize(scaled(width, zoom), scaled(height, zoom))
	return w
}
