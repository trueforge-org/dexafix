//go:build darwin && !ios

package radio

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework IOBluetooth
#include <stdlib.h>
#include "radio_darwin_classic.h"
*/
import "C"

import (
	"sync"
	"sync/atomic"
	"unsafe"

	bridgeclassic "github.com/trueforge-org/dexafix/pkg/yow/bridge/classic"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func classicRadio(logf func(string, ...any)) scale.Backend {
	return &bridgeclassic.Backend{Radio: &bridgeclassic.IOBluetooth{Mac: ioBluetooth{}}, Logf: logf}
}

// The sessions of radio_darwin_classic.m: a number for each, and where its events go.
var (
	lastSession atomic.Uint64
	sessions    sync.Map // uint64 -> func(bridgeclassic.MacEvent)
)

func newSession(report func(bridgeclassic.MacEvent)) C.uint64_t {
	id := lastSession.Add(1)
	sessions.Store(id, report)
	return C.uint64_t(id)
}

func endSession(id C.uint64_t) {
	sessions.Delete(uint64(id))
	C.dx_classic_close(id)
}

func deliver(id C.uint64_t, e bridgeclassic.MacEvent) {
	if report, ok := sessions.Load(uint64(id)); ok {
		report.(func(bridgeclassic.MacEvent))(e)
	}
}

type ioBluetooth struct{}

func (ioBluetooth) Inquiry(seconds int, report func(bridgeclassic.MacEvent)) func() {
	id := newSession(report)
	C.dx_classic_inquiry(id, C.int(seconds))
	return func() { endSession(id) }
}

func (ioBluetooth) Channel(address string, report func(bridgeclassic.MacEvent)) bridgeclassic.MacChannel {
	id := newSession(report)
	text := C.CString(address)
	defer C.free(unsafe.Pointer(text))
	C.dx_classic_open(id, text)
	return macChannel(id)
}

type macChannel C.uint64_t

func (c macChannel) Poll() { C.dx_classic_poll(C.uint64_t(c)) }

func (c macChannel) Write(p []byte) {
	if len(p) == 0 {
		deliver(C.uint64_t(c), bridgeclassic.MacEvent{Kind: bridgeclassic.MacWritten})
		return
	}
	C.dx_classic_write(C.uint64_t(c), unsafe.Pointer(&p[0]), C.size_t(len(p)))
}

func (c macChannel) Close() { endSession(C.uint64_t(c)) }

// What follows is called by radio_darwin_classic.m on the main thread: it must not block.

//export dxClassicDevice
func dxClassicDevice(id C.uint64_t, address, name *C.char, heard, paired, connected C.int) {
	deliver(id, bridgeclassic.MacEvent{Kind: bridgeclassic.MacDevice, Device: bridgeclassic.Device{
		Address: C.GoString(address), Name: C.GoString(name),
		Seen: heard != 0, Paired: paired != 0, Connected: connected != 0,
	}})
}

//export dxClassicHeard
func dxClassicHeard(id C.uint64_t) {
	deliver(id, bridgeclassic.MacEvent{Kind: bridgeclassic.MacHeard})
}

//export dxClassicInquiryDone
func dxClassicInquiryDone(id C.uint64_t, status C.int) {
	deliver(id, bridgeclassic.MacEvent{Kind: bridgeclassic.MacInquiryDone, Status: int(status)})
}

//export dxClassicOpening
func dxClassicOpening(id C.uint64_t) {
	deliver(id, bridgeclassic.MacEvent{Kind: bridgeclassic.MacOpening})
}

//export dxClassicOpened
func dxClassicOpened(id C.uint64_t, mtu C.int) {
	deliver(id, bridgeclassic.MacEvent{Kind: bridgeclassic.MacOpened, MTU: int(mtu)})
}

//export dxClassicData
func dxClassicData(id C.uint64_t, data unsafe.Pointer, length C.int) {
	deliver(id, bridgeclassic.MacEvent{Kind: bridgeclassic.MacData, Data: C.GoBytes(data, length)})
}

//export dxClassicWritten
func dxClassicWritten(id C.uint64_t, status C.int) {
	deliver(id, bridgeclassic.MacEvent{Kind: bridgeclassic.MacWritten, Status: int(status)})
}

//export dxClassicClosed
func dxClassicClosed(id C.uint64_t) {
	deliver(id, bridgeclassic.MacEvent{Kind: bridgeclassic.MacClosed})
}

//export dxClassicFailed
func dxClassicFailed(id C.uint64_t, message *C.char) {
	deliver(id, bridgeclassic.MacEvent{Kind: bridgeclassic.MacFailed, Message: C.GoString(message)})
}
