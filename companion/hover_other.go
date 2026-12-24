//go:build !darwin || !cgo

package main

import "unsafe"

func mousePressedOver(unsafe.Pointer) bool { return false }
