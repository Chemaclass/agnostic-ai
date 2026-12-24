//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

import "testing"

func TestBetterOnX11(t *testing.T) {
	for desktop, want := range map[string]bool{
		"GNOME": true, "ubuntu:GNOME": true, "KDE": true, "sway": false, "": false,
	} {
		if got := betterOnX11(func(string) string { return desktop }); got != want {
			t.Errorf("on %q: %v, want %v", desktop, got, want)
		}
	}
}
