//go:build darwin && !ios && cgo

package radio

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework CoreBluetooth
#include <stdlib.h>
#include "inspect_darwin.h"
*/
import "C"

import (
	"context"
	"errors"
	"runtime/cgo"
	"strings"
	"unsafe"
)

const GATTInspectionAvailable = true
const GATTInspectionBackend = "macOS CoreBluetooth"

var errCoreBluetoothInspection = errors.New("CoreBluetooth inspection failed")

// InspectGATT is called only after the CLI has obtained consent, scanned, and
// prompted for a candidate. Use TinyGo's last-scan UUID, but own the connection
// on a separate manager: TinyGo cannot cancel a pending call on request, and
// its discovery callbacks discard CoreBluetooth errors.
func InspectGATT(ctx context.Context, id string, progress GATTProgress) (GATTReport, error) {
	t, release, err := newCoreInspection(ctx, id, progress != nil)
	if err != nil {
		return GATTReport{}, err
	}
	defer release()
	return inspectStandard(ctx, t, progress)
}

// InspectLayout lists the services and characteristics of a device of the last scan, over a
// connection of its own. It reads no value.
func InspectLayout(ctx context.Context, id string) (report LayoutReport, err error) {
	t, release, err := newCoreInspection(ctx, id, false)
	if err != nil {
		return LayoutReport{}, err
	}
	defer release()
	return listLayout(ctx, t)
}

func (t *coreInspection) layout(ctx context.Context) (string, error) {
	op := t.nextOperation()
	C.dx_gatt_layout(t.session, C.uint64_t(op))
	if _, err := waitInspection(ctx, t.result, op, false); err != nil {
		return "", err
	}
	text := C.dx_gatt_layout_text(t.session)
	defer C.free(unsafe.Pointer(text))
	return C.GoString(text), nil
}

// newCoreInspection makes the native session; release ends it, whatever became of its connection.
func newCoreInspection(ctx context.Context, id string, verbose bool) (t *coreInspection, release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	tiny.mu.Lock()
	address, found := tiny.seen[id]
	tiny.mu.Unlock()
	if !found {
		return nil, nil, ErrGATTTarget
	}
	result := make(chan inspectionEvent, inspectionEventBuffer)
	handle := cgo.NewHandle(result)
	session := C.dx_gatt_new(C.uintptr_t(handle))
	return &coreInspection{session, address.String(), result, verbose, 0}, func() {
		// Detach delegates on their serial queue before deleting the Go handle,
		// including when the bounded acknowledgement wait in close timed out.
		C.dx_gatt_release(session)
		handle.Delete()
	}, nil
}

type coreInspection struct {
	session unsafe.Pointer
	id      string
	result  <-chan inspectionEvent
	verbose bool
	nextOp  uint64
}

// nextOperation tags each native call so a late completion from a timed-out
// call cannot be taken as the reply of the next operation.
func (t *coreInspection) nextOperation() uint64 {
	t.nextOp++
	return t.nextOp
}

func (t *coreInspection) open(ctx context.Context) error {
	op := t.nextOperation()
	id := C.CString(t.id)
	defer C.free(unsafe.Pointer(id))
	C.dx_gatt_open(t.session, C.uint64_t(op), id)
	_, err := waitInspection(ctx, t.result, op, false)
	return err
}

func (t *coreInspection) services(ctx context.Context) (bool, bool, withingsServiceMask, error) {
	op := t.nextOperation()
	var known *C.char
	if t.verbose {
		known = C.CString(strings.Join(knownWithingsServices(), ","))
		defer C.free(unsafe.Pointer(known))
	}
	C.dx_gatt_services(t.session, C.uint64_t(op), known)
	e, err := waitInspection(ctx, t.result, op, false)
	return e.services&C.DXGATTInfoService != 0, e.services&C.DXGATTBatteryService != 0, withingsServiceMask(e.services >> C.DXGATTWithingsShift), err
}

func (t *coreInspection) discover(ctx context.Context, service uint16, fields []uint16) error {
	op := t.nextOperation()
	uuids := make([]C.uint16_t, len(fields))
	for i, f := range fields {
		uuids[i] = C.uint16_t(f)
	}
	C.dx_gatt_discover(t.session, C.uint64_t(op), C.uint16_t(service), &uuids[0], C.int(len(uuids)))
	_, err := waitInspection(ctx, t.result, op, false)
	return err
}

func (t *coreInspection) discoverWPP(ctx context.Context, service, characteristic string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	op := t.nextOperation()
	s, c := C.CString(service), C.CString(characteristic)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(c))
	C.dx_gatt_discover_wpp(t.session, C.uint64_t(op), s, c)
	e, err := waitInspection(ctx, t.result, op, false)
	return e.maxWriteLength, err
}

func (t *coreInspection) read(ctx context.Context, field uint16) ([]byte, error) {
	op := t.nextOperation()
	C.dx_gatt_read(t.session, C.uint64_t(op), C.uint16_t(field))
	e, err := waitInspection(ctx, t.result, op, false)
	return e.value, err
}

func (t *coreInspection) close(ctx context.Context) error {
	op := t.nextOperation()
	C.dx_gatt_cancel(t.session, C.uint64_t(op))
	_, err := waitInspection(ctx, t.result, op, true)
	if err != nil {
		return errors.New("CoreBluetooth disconnect was not confirmed")
	}
	return nil
}

//export dxGATTEvent
func dxGATTEvent(handle C.uintptr_t, operation C.uint64_t, closing C.bool, status, services, maxWriteLength C.int, value unsafe.Pointer, length, total C.int) {
	e := inspectionEvent{opID: uint64(operation), closing: bool(closing), services: int(services), maxWriteLength: int(maxWriteLength)}
	switch status {
	case C.DXGATTOK:
	case C.DXGATTAbsent:
		e.err = errGATTAbsent
	case C.DXGATTDenied:
		e.err = ErrGATTDenied
	case C.DXGATTTarget:
		e.err = ErrGATTTarget
	default:
		e.err = errCoreBluetoothInspection
	}
	e.valueLength = int(total)
	if value != nil && length > 0 && length <= 512 {
		e.value = C.GoBytes(value, length)
	}
	// Never block CoreBluetooth's serial callback queue. A canceled operation
	// and its terminal callback may overlap; the buffer keeps stale events
	// from hiding the active completion.
	deliverInspectionEvent(cgo.Handle(handle).Value().(chan inspectionEvent), e)
}

// InspectSleep uses the discovery session itself. Only the length and safe prefix cross into Go.
func InspectSleep(ctx context.Context, id string, full bool) (SleepReport, error) {
	t, release, err := newCoreInspection(ctx, id, false)
	if err != nil {
		return SleepReport{}, err
	}
	defer release()
	return withLayout(ctx, t, func(layout LayoutReport) (SleepReport, error) { return inspectSleep(ctx, layout, t.readSleep, full) })
}

func (t *coreInspection) readSleep(ctx context.Context, service, field string) (sleepSample, error) {
	op := t.nextOperation()
	s, c := C.CString(service), C.CString(field)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(c))
	C.dx_gatt_sleep_read(t.session, C.uint64_t(op), s, c)
	e, err := waitInspection(ctx, t.result, op, false)
	return sleepSample{length: e.valueLength, value: e.value}, err
}
