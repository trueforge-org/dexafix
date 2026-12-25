//go:build windows

package ui

import (
	"log"
	"sync/atomic"
	"syscall"
	"unsafe"

	gioapp "gioui.org/app"
	"gioui.org/io/event"
)

// Windows ends a program at logoff and shutdown without closing its window. It asks first, with
// WM_QUERYENDSESSION, which Gio answers with yes for us: so Gio's window procedure gets one in front.

const (
	wmQueryEndSession = 0x0011
	wmBusyChanged     = 0x8000 + 1 // WM_APP + 1; Gio's own messages start at WM_USER
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	setWindowLong   = user32.NewProc("SetWindowLongPtrW")
	callWindowProc  = user32.NewProc("CallWindowProcW")
	postMessage     = user32.NewProc("PostMessageW")
	blockReasonMake = user32.NewProc("ShutdownBlockReasonCreate")
	blockReasonDrop = user32.NewProc("ShutdownBlockReasonDestroy")
)

var (
	busy     atomic.Bool
	hooked   atomic.Uintptr // the window that has our procedure, or 0
	previous uintptr        // Gio's procedure; only used on the window's thread
	callback = syscall.NewCallback(windowProc)
)

func guardQuit() bool { return true }

// setBusy may be called from any goroutine. The reason shown at shutdown must be set by the thread
// of the window, so that thread is told.
func setBusy(v bool) {
	if busy.Swap(v) != v {
		tell()
	}
}

func tell() {
	if hwnd := hooked.Load(); hwnd != 0 {
		_, _, _ = postMessage.Call(hwnd, wmBusyChanged, 0, 0)
	}
}

// guardView takes the window from Gio's event about it.
func guardView(w *gioapp.Window, e event.Event) {
	view, ok := e.(gioapp.Win32ViewEvent)
	if !ok {
		return
	}
	if !view.Valid() {
		hooked.Store(0)
		return
	}
	if hooked.Load() == view.HWND {
		return
	}
	w.Run(func() {
		// 32-bit Windows has no SetWindowLongPtrW.
		set := setWindowLong
		if set.Find() != nil {
			set = user32.NewProc("SetWindowLongW")
		}
		index := int32(-4) // GWLP_WNDPROC
		old, _, err := set.Call(view.HWND, uintptr(index), callback)
		if old == 0 {
			log.Print("Logging off and shutting down cannot be held back during a firmware update: ", err)
			return
		}
		previous = old
		hooked.Store(view.HWND)
	})
	if busy.Load() {
		tell()
	}
}

func windowProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch uint32(msg) {
	case wmQueryEndSession:
		if busy.Load() {
			return 0 // no
		}
	case wmBusyChanged:
		if !busy.Load() {
			_, _, _ = blockReasonDrop.Call(hwnd)
			return 0
		}
		reason, _ := syscall.UTF16PtrFromString("A scale's firmware is being updated. Shutting down now can leave it unusable.")
		_, _, _ = blockReasonMake.Call(hwnd, uintptr(unsafe.Pointer(reason)))
		return 0
	}
	result, _, _ := callWindowProc.Call(previous, hwnd, msg, wParam, lParam)
	return result
}
