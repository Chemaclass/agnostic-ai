//go:build !linux || !cgo || gtk3 || android || server || purego

package main

// preferX11 does nothing here: only a Wayland desktop runs X11 apps beside its own.
func preferX11() {}
