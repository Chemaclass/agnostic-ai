//go:build !linux || !cgo || gtk3 || android || server || purego

package main

import "unsafe"

// claimKeys does nothing here: only an X11 window manager compares which
// window was used last.
func claimKeys(unsafe.Pointer) {}
