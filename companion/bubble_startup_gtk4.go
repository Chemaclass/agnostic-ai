//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <gtk/gtk.h>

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
			s.startPressesAfresh()
			s.placing.Lock()
			defer s.placing.Unlock()
			// The desktop's scale is known only from here on.
			s.bubble.SetSize(s.bubbleSide(), s.bubbleSide())
			s.panel.SetSize(panelWidth, panelHeight)
			var placed *point
			if s.presenceNow() != hidden && !s.bubble.IsVisible() {
				s.showBubble()
				placed = s.startupBubblePosition(saved)
				if placed != nil {
					s.putShownBubble(*placed)
				}
			}
			s.watchX11BubbleMoves(placed)
		})
	})
}
