package main

import (
	"os"
	"strings"

	"github.com/godbus/dbus/v5"
)

// systemShortcuts asks the desktop for the shortcuts on Wayland, where
// no app can take keys, and takes them from the X server otherwise.
func (s *shell) systemShortcuts() shortcuts {
	if !onWayland(os.Getenv) {
		return libraryShortcuts{s.app.GlobalShortcut}
	}
	return newDesktopShortcuts(func() (sessionBus, error) { return dbus.ConnectSessionBus() }, s.shortcutAnswered)
}

func onWayland(getenv func(string) string) bool {
	switch strings.ToLower(getenv("XDG_SESSION_TYPE")) {
	case "wayland":
		return true
	case "x11":
		return false
	}
	return getenv("WAYLAND_DISPLAY") != ""
}
