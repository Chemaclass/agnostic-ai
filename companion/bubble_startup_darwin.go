//go:build darwin && cgo

package main

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const bubbleStartsHidden = true

// eventPointer says the pointer entered or left the bubble window; its data is true while it is over it.
const eventPointer = "pointer"

// prepareStartupBubble waits for the bubble's page. Wails makes each window
// in its own goroutine, on a busy Mac sometimes after it reports the start of
// the app. What is asked of a window before that has no effect.
func (s *shell) prepareStartupBubble(saved *point) {
	var start sync.Once
	s.bubble.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, func(*application.WindowEvent) {
		start.Do(func() {
			leaveKeyboard(s.bubble.NativeWindow())
			watchPointer(s.bubble.NativeWindow(), func(over bool) {
				s.app.Event.Emit(eventPointer, over)
			})
			s.showStartupBubble(saved)
		})
	})
}
