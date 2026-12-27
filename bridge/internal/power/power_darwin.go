//go:build darwin && !ios

package power

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation

#include <stdlib.h>
#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/pwr_mgt/IOPMLib.h>

static IOReturn dexafixKeepAwake(const char *reason, IOPMAssertionID *id) {
	CFStringRef name = CFStringCreateWithCString(kCFAllocatorDefault, reason, kCFStringEncodingUTF8);
	if (name == NULL) {
		return kIOReturnNoMemory;
	}
	IOReturn result = IOPMAssertionCreateWithName(kIOPMAssertionTypePreventUserIdleSystemSleep,
		kIOPMAssertionLevelOn, name, id);
	CFRelease(name);
	return result;
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// KeepAwake takes an IOKit assertion against idle sleep; release gives it back. Quitting and logging
// out are refused by the application.
func KeepAwake() (release func(), err error) {
	text := C.CString(reason)
	defer C.free(unsafe.Pointer(text))
	var id C.IOPMAssertionID
	if result := C.dexafixKeepAwake(text, &id); result != C.kIOReturnSuccess {
		return nil, fmt.Errorf("IOKit refused the power assertion (%#x)", uint32(result))
	}
	return func() { C.IOPMAssertionRelease(id) }, nil
}
