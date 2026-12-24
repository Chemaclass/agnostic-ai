package main

import (
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
)

// systemShortcuts asks the desktop for the shortcuts on Wayland, where
// no app can take keys, and takes them from the X server otherwise.
func (s *shell) systemShortcuts() shortcuts {
	if !onWayland(os.Getenv) {
		return pressedOnce{libraryShortcuts{s.app.GlobalShortcut}, waitForRelease, &s.shortcutsHeld}
	}
	desktop := newDesktopShortcuts(func() (sessionBus, error) { return dbus.ConnectSessionBus() }, s.shortcutAnswered)
	desktop.onRelease, desktop.keyRepeat = windowsOnX11, keyRepeat
	return desktop
}

// windowsOnX11 reports whether the windows are X11 windows, which they can be
// on Wayland too.
var windowsOnX11 = func() bool { return false }

// keyRepeat is how long a held key takes until it repeats, 0 when unknown.
var keyRepeat = func() time.Duration { return 0 }

func onWayland(getenv func(string) string) bool {
	switch strings.ToLower(getenv("XDG_SESSION_TYPE")) {
	case "wayland":
		return true
	case "x11":
		return false
	}
	return getenv("WAYLAND_DISPLAY") != ""
}

// pressedOnce counts keys held down as one press. The X server repeats a press
// until the key is up, so a held shortcut opened and closed the list over and over.
type pressedOnce struct {
	shortcuts
	// waitForRelease returns once the last of keys, such as Space in
	// "Ctrl+Alt+Space", is up.
	waitForRelease func(keys string)
	held           *atomic.Int32
}

func (p pressedOnce) Register(shortcut globalShortcut) error {
	pressed := shortcut.pressed
	var down atomic.Bool
	shortcut.pressed = func() {
		if down.Swap(true) {
			return
		}
		p.held.Add(1)
		go func() {
			p.waitForRelease(shortcut.keys)
			p.held.Add(-1)
			down.Store(false)
		}()
		pressed()
	}
	return p.shortcuts.Register(shortcut)
}
