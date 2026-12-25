//go:build windows

package power

import (
	"syscall"
	"unsafe"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	create   = kernel32.NewProc("PowerCreateRequest")
	set      = kernel32.NewProc("PowerSetRequest")
	unset    = kernel32.NewProc("PowerClearRequest")
)

const (
	simpleString   = 1 // POWER_REQUEST_CONTEXT_SIMPLE_STRING
	systemRequired = 1 // PowerRequestSystemRequired
)

// requestContext is REASON_CONTEXT with a simple string. The rest pads it to the size of the union's
// larger member.
type requestContext struct {
	version uint32
	flags   uint32
	text    *uint16
	_       [2]uintptr
}

// KeepAwake makes a power request, which unlike SetThreadExecutionState belongs to no thread. It
// holds back idle sleep; shutting down is refused by the window.
func KeepAwake() (release func(), err error) {
	text, err := syscall.UTF16PtrFromString(reason)
	if err != nil {
		return nil, err
	}
	request := requestContext{flags: simpleString, text: text}
	handle, _, err := create.Call(uintptr(unsafe.Pointer(&request)))
	if syscall.Handle(handle) == syscall.InvalidHandle {
		return nil, err
	}
	if ok, _, err := set.Call(handle, systemRequired); ok == 0 {
		_ = syscall.CloseHandle(syscall.Handle(handle))
		return nil, err
	}
	return func() {
		_, _, _ = unset.Call(handle, systemRequired)
		_ = syscall.CloseHandle(syscall.Handle(handle))
	}, nil
}
