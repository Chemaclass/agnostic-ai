//go:build linux && cgo && !gtk3 && !android && !server && !purego

package main

/*
#cgo pkg-config: gtk4

#include <glib.h>
*/
import "C"

import "testing"

func TestLinuxApplicationNameIsCompanion(t *testing.T) {
	if got := C.GoString(C.g_get_application_name()); got != "Agnostic Companion" {
		t.Fatalf("GTK application name = %q, want %q", got, "Agnostic Companion")
	}
}
