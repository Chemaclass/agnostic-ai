//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>
#include <stdlib.h>

static void companionSayAloud(const char *sentence) {
	NSString *text = [[NSString alloc] initWithUTF8String:sentence];
	dispatch_async(dispatch_get_main_queue(), ^{
		if (text != nil) {
			NSAccessibilityPostNotificationWithUserInfo(NSApp, NSAccessibilityAnnouncementRequestedNotification, @{
				NSAccessibilityAnnouncementKey: text,
				NSAccessibilityPriorityKey: @(NSAccessibilityPriorityHigh),
			});
		}
		[text release];
	});
}
*/
import "C"

import "unsafe"

// sayAloud has VoiceOver read a sentence. The companion is never the app
// in front, so VoiceOver skips what changes on its pages, and any
// sentence below the high priority.
func sayAloud(sentence string) bool {
	text := C.CString(sentence)
	defer C.free(unsafe.Pointer(text))
	C.companionSayAloud(text)
	return true
}
