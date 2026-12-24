//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <gtk/gtk.h>

static void resetGestures(GtkWidget *widget) {
	GListModel *controllers = gtk_widget_observe_controllers(widget);
	for (guint i = 0; i < g_list_model_get_n_items(controllers); i++) {
		GtkEventController *controller = g_list_model_get_item(controllers, i);
		if (GTK_IS_GESTURE(controller)) {
			gtk_event_controller_reset(controller);
		}
		g_object_unref(controller);
	}
	g_object_unref(controllers);
	for (GtkWidget *child = gtk_widget_get_first_child(widget); child != NULL; child = gtk_widget_get_next_sibling(child)) {
		resetGestures(child);
	}
}

static gboolean startPressAfresh(GtkEventControllerLegacy *presses, GdkEvent *event, gpointer data G_GNUC_UNUSED) {
	if (gdk_event_get_event_type(event) == GDK_BUTTON_PRESS) {
		resetGestures(gtk_event_controller_get_widget(GTK_EVENT_CONTROLLER(presses)));
	}
	return GDK_EVENT_PROPAGATE;
}

static void startPressesAfresh(GtkWidget *window) {
	GtkEventController *presses = gtk_event_controller_legacy_new();
	gtk_event_controller_set_propagation_phase(presses, GTK_PHASE_CAPTURE);
	g_signal_connect(presses, "event", G_CALLBACK(startPressAfresh), NULL);
	gtk_widget_add_controller(window, presses);
}
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

// startPressesAfresh makes each press on the circle a new one. While the
// window manager drags the circle it keeps the button's release, so GTK would
// take the next press for a part of the last one and tell the page nothing.
func (s *shell) startPressesAfresh() {
	application.InvokeSync(func() {
		if window := s.bubble.NativeWindow(); window != nil {
			C.startPressesAfresh((*C.GtkWidget)(window))
		}
	})
}
