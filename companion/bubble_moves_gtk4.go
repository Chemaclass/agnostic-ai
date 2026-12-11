//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#include <stdint.h>
int observeX11BubbleMoves(void *window, uintptr_t moves);
*/
import "C"

import (
	"runtime/cgo"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *shell) watchX11BubbleMoves(startup *point) {
	ctx := s.app.Context()
	moves := make(chan struct{}, 1)
	handle := cgo.NewHandle(moves)
	var last point
	if !application.InvokeSyncWithResult(func() bool {
		if C.observeX11BubbleMoves(s.bubble.NativeWindow(), C.uintptr_t(handle)) == 0 {
			return false
		}
		last.X, last.Y = s.bubble.Position()
		return true
	}) {
		handle.Delete()
		return
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case _, open := <-moves:
				if !open || ctx.Err() != nil {
					return
				}
			}
			s.placing.Lock()
			if ctx.Err() == nil && s.presenceNow() != hidden {
				x, y := s.bubble.Position()
				position := point{X: x, Y: y}
				if position != last && ctx.Err() == nil {
					last = position
					// The window manager can finish the initial move after the observer starts.
					if startup == nil || position != *startup {
						s.bubbleMoved()
					}
					startup = nil
				}
			}
			s.placing.Unlock()
		}
	}()
}

//export companionX11BubbleMoved
func companionX11BubbleMoved(handle C.uintptr_t) {
	moves := cgo.Handle(handle).Value().(chan struct{})
	select {
	case moves <- struct{}{}:
	default:
	}
}

//export companionX11BubbleMovesClosed
func companionX11BubbleMovesClosed(handle C.uintptr_t) {
	moves := cgo.Handle(handle)
	close(moves.Value().(chan struct{}))
	moves.Delete()
}
