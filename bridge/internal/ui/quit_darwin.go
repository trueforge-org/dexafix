//go:build darwin && !ios

package ui

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit

#import <AppKit/AppKit.h>
#import <objc/runtime.h>

static volatile int dexafixBusy;

static NSApplicationTerminateReply dexafixShouldTerminate(id self, SEL _cmd, NSApplication *sender) {
	return dexafixBusy ? NSTerminateCancel : NSTerminateNow;
}

// Gio's menu has "Quit", which ends the program without asking the window. Its application
// delegate gets the method that AppKit asks first.
static int dexafixGuardQuit(void) {
	Class delegate = objc_getClass("GioAppDelegate");
	if (delegate == nil) {
		return 0;
	}
	return class_addMethod(delegate, @selector(applicationShouldTerminate:), (IMP)dexafixShouldTerminate, "Q@:@");
}

static void dexafixSetBusy(int busy) { dexafixBusy = busy; }
*/
import "C"

import (
	"log"

	gioapp "gioui.org/app"
	"gioui.org/io/event"
)

// Quitting is held back by the application, not by a window.
func guardView(*gioapp.Window, event.Event) {}

func guardQuit() bool {
	if C.dexafixGuardQuit() == 0 {
		log.Print("Quitting from the menu cannot be held back during a firmware update")
		return false
	}
	return true
}

func setBusy(busy bool) {
	n := C.int(0)
	if busy {
		n = 1
	}
	C.dexafixSetBusy(n)
}
