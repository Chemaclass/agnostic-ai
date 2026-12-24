//go:build linux && cgo && !android && !server && !purego

package main

/*
#cgo pkg-config: x11

#include <stdlib.h>
#include <unistd.h>
#include <X11/Xlib.h>

// waitForRelease gives up after ten seconds, in case the X server missed the release.
static void waitForRelease(const char *name) {
	Display *display = XOpenDisplay(NULL);
	if (display == NULL) {
		return;
	}
	KeyCode key = XKeysymToKeycode(display, XStringToKeysym(name));
	char down[32];
	int checks = 10 * 50;
	do {
		usleep(20000);
		XQueryKeymap(display, down);
	} while (down[key / 8] & (1 << (key % 8)) && --checks > 0);
	XCloseDisplay(display);
}
*/
import "C"

import (
	"strings"
	"unsafe"
)

func waitForRelease(keys string) {
	trigger := desktopTrigger(keys)
	name := C.CString(trigger[strings.LastIndex(trigger, "+")+1:])
	defer C.free(unsafe.Pointer(name))
	C.waitForRelease(name)
}
