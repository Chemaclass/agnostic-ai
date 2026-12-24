//go:build !linux || !cgo || gtk3 || android || server || purego

package main

import "unsafe"

// claimKeys does nothing here: only an X11 window manager compares which
// window was used last.
func claimKeys(unsafe.Pointer) {}

// showQuietly is for X11 only. macOS and Windows keep the keys from the circle
// in their own way.
func showQuietly(unsafe.Pointer) bool { return false }
