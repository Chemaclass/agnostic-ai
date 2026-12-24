package main

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

const bubbleStartsHidden = true

// prepareStartupBubble waits for the bubble's page: Wails centers a new
// window as the last step of making it, which undoes a place given earlier.
func (s *shell) prepareStartupBubble(saved *point) {
	s.lendKeyboard()
	s.keepKeysInCircle()
	s.insidePanel = func() bool { return frontIsInside(w32.HWND(s.panel.NativeWindow())) }
	var start sync.Once
	s.bubble.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		start.Do(func() { s.showStartupBubble(saved) })
	})
}
