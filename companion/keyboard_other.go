//go:build !darwin || !cgo

package main

import "unsafe"

// leaveKeyboard does nothing here: only on macOS does the circle's window
// answer whether it can take the keyboard.
func leaveKeyboard(unsafe.Pointer) {}
