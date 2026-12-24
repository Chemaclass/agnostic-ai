//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>

static void *companionCircle;

static BOOL companionTakesKeyboard(id self, SEL _cmd) {
	return (void *)self != companionCircle;
}

// The list's window has the same class and does take the keyboard, so the
// answer depends on the window.
static void companionLeaveKeyboard(void *window) {
	Class panel = [(NSWindow *)window class];
	SEL question = @selector(canBecomeKeyWindow);
	companionCircle = window;
	class_replaceMethod(panel, question, (IMP)companionTakesKeyboard, method_getTypeEncoding(class_getInstanceMethod(panel, question)));
}
*/
import "C"

import "unsafe"

// leaveKeyboard keeps the keyboard away from the circle. Once the circle had
// been clicked, macOS gave it the keyboard each time the list hid, so typing
// and a paste into the terminal in front went nowhere until a click.
func leaveKeyboard(circle unsafe.Pointer) {
	C.companionLeaveKeyboard(circle)
}
