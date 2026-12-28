package radio

import (
	"context"
	"errors"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

var errGATTAbsent = errors.New("standard GATT field not exposed")

// standardTransport owns only its own connection request. close must cancel it
// even if open never completed; none of the calls may start a later operation.
type standardTransport interface {
	open(context.Context) error
	services(context.Context) (deviceInfo, battery bool, withings withingsServiceMask, err error)
	discover(context.Context, uint16, []uint16) error
	read(context.Context, uint16) ([]byte, error)
	close(context.Context) error
}

// wppDiscovery only discovers the fixed characteristic; it cannot exchange WPP data.
type wppDiscovery interface {
	discoverWPP(context.Context, string, string) (maxWriteLength int, err error)
}

func inspectStandard(ctx context.Context, t standardTransport, progress GATTProgress) (r GATTReport, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stop()
		progress.emit(GATTCleanup, GATTStarting)
		closeErr := t.close(cleanup)
		if closeErr != nil && cleanup.Err() != nil {
			progress.emit(GATTCleanup, progressOutcome(cleanup.Err()))
		} else {
			progress.emit(GATTCleanup, progressOutcome(closeErr))
		}
		if err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	if err = ctx.Err(); err != nil {
		return r, err
	}
	progress.emit(GATTConnection, GATTStarting)
	err = t.open(ctx)
	progress.emit(GATTConnection, progressOutcome(err))
	if err != nil {
		return r, err
	}
	if err = ctx.Err(); err != nil {
		return r, err
	}
	progress.emit(GATTServiceDiscovery, GATTStarting)
	var withings withingsServiceMask
	r.DeviceInformation, r.BatteryService, withings, err = t.services(ctx)
	if err != nil && !errors.Is(err, errGATTAbsent) {
		progress.emit(GATTServiceDiscovery, progressOutcome(err))
		return r, err
	}
	if errors.Is(err, errGATTAbsent) {
		r = GATTReport{}
	}
	progress.services(r, withings)
	for _, group := range []struct {
		present bool
		service uint16
		item    GATTItem
		first   GATTItem
		fields  []uint16
	}{
		{r.DeviceInformation, 0x180a, GATTDeviceInformation, GATTModel, []uint16{0x2a24, 0x2a26, 0x2a27, 0x2a28}},
		{r.BatteryService, 0x180f, GATTBatteryService, GATTBattery, []uint16{0x2a19}},
	} {
		if group.present {
			if err = ctx.Err(); err != nil {
				return r, err
			}
			if err = t.discover(ctx, group.service, group.fields); err != nil && !errors.Is(err, errGATTAbsent) {
				progress.emit(group.item, progressOutcome(err))
				return r, err
			}
		}
		for index, field := range group.fields {
			item := group.first + GATTItem(index)
			if !group.present || errors.Is(err, errGATTAbsent) {
				progress.emit(item, GATTNotExposed)
				continue
			}
			if err = ctx.Err(); err != nil {
				return r, err
			}
			readCtx, stop := context.WithTimeout(ctx, 4*time.Second)
			progress.emit(item, GATTStarting)
			value, readErr := t.read(readCtx, field)
			if readCtx.Err() != nil {
				readErr = readCtx.Err()
			}
			stop()
			if readErr != nil {
				progress.emit(item, progressOutcome(readErr))
				if errors.Is(readErr, errGATTAbsent) {
					continue
				}
				return r, readErr
			}
			progress.emit(item, r.collect(item, value))
		}
	}
	// Keep optional discovery after the standard reads and on this connection,
	// within the same deadline and cleanup path.
	if wpp, ok := t.(wppDiscovery); ok && progress != nil {
		inspectWPP(ctx, wpp, withings, progress)
	}
	return r, nil
}

func inspectWPP(ctx context.Context, wpp wppDiscovery, services withingsServiceMask, progress GATTProgress) {
	for i, profile := range withingsInspectionProfiles {
		if ctx.Err() != nil {
			return
		}
		if services&(1<<i) == 0 || (profile.Profile != "WBS08" && profile.Profile != scale.SharedWPPProfile && profile.Profile != "WBS13" && profile.Profile != "WSM02") {
			continue
		}
		item := gattWPPCharacteristic + GATTItem(i)
		progress.emit(item, GATTStarting)
		length, err := wpp.discoverWPP(ctx, profile.Service, profile.Characteristic)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			progress.emit(item, progressOutcome(err))
			if !errors.Is(err, errGATTAbsent) {
				return
			}
			continue
		}
		progress.emit(item, GATTPresent)
		progress.emit(gattMaxWriteLength, writeLengthOutcome(length))
	}
}

// A late operation result is not cancellation acknowledgement. Each native
// operation has an ID from Go, so an event from a timed-out operation cannot
// satisfy the next wait.
type inspectionEvent struct {
	opID           uint64
	closing        bool
	services       int
	maxWriteLength int
	valueLength    int
	value          []byte
	err            error
}

// inspectionEventBuffer holds completions from timed-out operations without
// blocking the native callback queue. An inspection starts fewer operations
// than this, and deliverInspectionEvent drops the oldest stale event if full.
const inspectionEventBuffer = 32

// deliverInspectionEvent never blocks the native delegate queue. When the
// buffer is full, the newest event (likely the active operation's completion)
// replaces the oldest queued event.
func deliverInspectionEvent(events chan inspectionEvent, e inspectionEvent) {
	select {
	case events <- e:
		return
	default:
	}
	select {
	case <-events:
	default:
	}
	select {
	case events <- e:
	default:
	}
}

func waitInspection(ctx context.Context, result <-chan inspectionEvent, opID uint64, closing bool) (inspectionEvent, error) {
	for {
		select {
		case <-ctx.Done():
			return inspectionEvent{}, ctx.Err()
		case e := <-result:
			if e.opID != opID || e.closing != closing {
				continue
			}
			if err := ctx.Err(); err != nil {
				return inspectionEvent{}, err
			}
			return e, e.err
		}
	}
}
