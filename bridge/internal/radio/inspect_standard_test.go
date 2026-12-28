package radio

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

type standardFake struct {
	calls      []uint16
	readErr    error
	closeErr   error
	openErr    error
	cancel     context.CancelFunc
	noServices bool
}

func (f *standardFake) open(context.Context) error {
	f.calls = append(f.calls, 1)
	if f.cancel != nil {
		f.cancel()
	}
	return f.openErr
}
func (f *standardFake) services(context.Context) (bool, bool, withingsServiceMask, error) {
	f.calls = append(f.calls, 2)
	return !f.noServices, !f.noServices, knownWithingsMask("00000020-5749-5448-000a-000000000000"), nil
}
func (f *standardFake) discover(_ context.Context, service uint16, _ []uint16) error {
	f.calls = append(f.calls, service)
	return nil
}
func (f *standardFake) read(_ context.Context, uuid uint16) ([]byte, error) {
	f.calls = append(f.calls, uuid)
	if f.readErr != nil {
		return nil, f.readErr
	}
	switch uuid {
	case 0x2a24:
		return []byte("WBS13"), nil
	case 0x2a26:
		return []byte("1.2"), nil
	case 0x2a27:
		return nil, errGATTAbsent
	case 0x2a28:
		return []byte("untrusted string"), nil
	case 0x2a19:
		return []byte{0}, nil
	default:
		panic("unexpected characteristic")
	}
}
func (f *standardFake) close(ctx context.Context) error {
	f.calls = append(f.calls, 3)
	if err := ctx.Err(); err != nil {
		return err
	}
	return f.closeErr
}

func TestStandardInspectionOnlyReadsAllowedFields(t *testing.T) {
	f := new(standardFake)
	r, err := inspectStandard(context.Background(), f, nil)
	want := []uint16{1, 2, 0x180a, 0x2a24, 0x2a26, 0x2a27, 0x2a28, 0x180f, 0x2a19, 3}
	if err != nil || !slices.Equal(f.calls, want) || !r.DeviceInformation || !r.BatteryService || r.Model != "WBS13" || r.Firmware != "1.2" || r.Hardware != "" || r.Software != "" || r.Battery == nil || *r.Battery != 0 {
		t.Fatalf("report=%+v calls=%x err=%v", r, f.calls, err)
	}
}

func TestStandardInspectionDistinguishesAbsenceFromDenial(t *testing.T) {
	for _, tc := range []struct {
		name string
		fake standardFake
		want []uint16
		err  error
	}{
		{"absent", standardFake{noServices: true}, []uint16{1, 2, 3}, nil},
		{"denied", standardFake{readErr: ErrGATTDenied}, []uint16{1, 2, 0x180a, 0x2a24, 3}, ErrGATTDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := inspectStandard(context.Background(), &tc.fake, nil)
			if !errors.Is(err, tc.err) || !slices.Equal(tc.want, tc.fake.calls) || r.DeviceInformation == tc.fake.noServices || r.BatteryService == tc.fake.noServices {
				t.Fatalf("report=%+v calls=%x err=%v", r, tc.fake.calls, err)
			}
		})
	}
}

func TestStandardInspectionIgnoresLateEventFromPreviousOperation(t *testing.T) {
	events := make(chan inspectionEvent, 2)
	events <- inspectionEvent{opID: 1, services: 3, maxWriteLength: 185, value: []byte("old"), err: ErrGATTDenied}
	events <- inspectionEvent{opID: 2, services: 1, maxWriteLength: 185, value: []byte("new")}
	e, err := waitInspection(context.Background(), events, 2, false)
	if err != nil || e.opID != 2 || e.services != 1 || e.maxWriteLength != 185 || string(e.value) != "new" {
		t.Fatalf("event=%+v err=%v", e, err)
	}
}

func TestStandardInspectionAcceptsCurrentOperationError(t *testing.T) {
	events := make(chan inspectionEvent, 1)
	events <- inspectionEvent{opID: 7, err: ErrGATTDenied}
	e, err := waitInspection(context.Background(), events, 7, false)
	if !errors.Is(err, ErrGATTDenied) || e.opID != 7 {
		t.Fatalf("event=%+v err=%v", e, err)
	}
}

func TestStandardInspectionDoesNotTreatLateConnectionAsDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name string
		late []inspectionEvent
	}{
		{"late non-close completion", []inspectionEvent{{opID: 1, services: 3, closing: false}}},
		{"old close acknowledgement", []inspectionEvent{{opID: 1, closing: true}}},
		{"non-closing event for close operation", []inspectionEvent{{opID: 2, closing: false}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := make(chan inspectionEvent, len(tc.late)+1)
			for _, late := range tc.late {
				events <- late
			}
			events <- inspectionEvent{opID: 2, closing: true}
			e, err := waitInspection(context.Background(), events, 2, true)
			if err != nil || !e.closing || e.opID != 2 || e.services != 0 {
				t.Fatalf("event=%+v err=%v", e, err)
			}
		})
	}
}

func TestStandardInspectionDoesNotAcceptCallbackAfterDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	events := make(chan inspectionEvent, 1)
	events <- inspectionEvent{opID: 1, services: 3}
	if _, err := waitInspection(ctx, events, 1, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want deadline exceeded", err)
	}
}

func TestInspectionEventDeliveryKeepsNewestWhenFull(t *testing.T) {
	events := make(chan inspectionEvent, 2)
	deliverInspectionEvent(events, inspectionEvent{opID: 1})
	deliverInspectionEvent(events, inspectionEvent{opID: 2})
	done := make(chan struct{})
	go func() {
		deliverInspectionEvent(events, inspectionEvent{opID: 3})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("event delivery blocked on a full channel")
	}
	if e := <-events; e.opID != 2 {
		t.Fatalf("oldest queued event=%+v, want operation 2", e)
	}
	if e := <-events; e.opID != 3 {
		t.Fatalf("newest event=%+v, want operation 3", e)
	}
}

func TestStandardInspectionReportsUnconfirmedDisconnect(t *testing.T) {
	f := &standardFake{noServices: true, closeErr: errors.New("test: disconnect not confirmed")}
	if _, err := inspectStandard(context.Background(), f, nil); !errors.Is(err, f.closeErr) {
		t.Fatalf("got %v, want cleanup failure", err)
	}
}

func TestStandardInspectionCleansUpAfterCanceledOrFailedOpen(t *testing.T) {
	for _, openErr := range []error{nil, ErrGATTTarget} {
		ctx, cancel := context.WithCancel(context.Background())
		f := &standardFake{cancel: cancel, openErr: openErr}
		_, err := inspectStandard(ctx, f, nil)
		if !errors.Is(err, context.Canceled) || !slices.Equal(f.calls, []uint16{1, 3}) {
			t.Fatalf("calls=%x err=%v", f.calls, err)
		}
	}
}

type wppFake struct {
	standardFake
	mask      withingsServiceMask
	length    int
	wppErr    error
	cancelWPP context.CancelFunc
	pairs     [][2]string
}

func (f *wppFake) services(ctx context.Context) (bool, bool, withingsServiceMask, error) {
	info, battery, _, err := f.standardFake.services(ctx)
	return info, battery, f.mask, err
}

func (f *wppFake) discoverWPP(_ context.Context, service, characteristic string) (int, error) {
	f.pairs = append(f.pairs, [2]string{service, characteristic})
	f.calls = append(f.calls, 4)
	if f.cancelWPP != nil {
		f.cancelWPP()
	}
	return f.length, f.wppErr
}

func TestVerboseWPPDiscoveryReportsOnlyObservedCharacteristicAndLocalLimit(t *testing.T) {
	const writeLength = "CoreBluetooth maximum write length (with response): "
	for _, tc := range []struct {
		name, profile, outcome, limit string
		length                        int
		discoveryErr                  error
		verbose, cancelWPP            bool
	}{
		{"present", "WBS08", "present", "185 bytes", 185, nil, true, false},
		{"present WSM02", "WSM02", "present", "185 bytes", 185, nil, true, false},
		{"shared layout", "shared WBS12/WSM02", "present", "185 bytes", 185, nil, true, false},
		{"no limit", "WBS13", "present", "unavailable", 0, nil, true, false},
		{"invalid limit", "WBS13", "present", "unavailable", 513, nil, true, false},
		{"absent", "WBS13", "not exposed", "", 185, errGATTAbsent, true, false},
		{"denied", "WBS08", "denied", "", 185, ErrGATTDenied, true, false},
		{"canceled", "WBS13", "canceled", "", 185, nil, true, true},
		{"quiet", "WBS13", "", "", 185, nil, false, false},
		{"other profile", "WBS06", "", "", 185, nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := &wppFake{length: tc.length, wppErr: tc.discoveryErr}
			if tc.cancelWPP {
				f.cancelWPP = cancel
			}
			var pair [2]string
			for _, profile := range withingsInspectionProfiles {
				if profile.Profile == tc.profile {
					pair = [2]string{profile.Service, profile.Characteristic}
					f.mask = knownWithingsMask(profile.Service)
				}
			}
			if f.mask == 0 {
				t.Fatalf("missing registry profile %s", tc.profile)
			}
			var progress GATTProgress
			var events []string
			if tc.verbose {
				progress = func(item GATTItem, outcome GATTOutcome) {
					line := fmt.Sprintf("%s: %s", item, outcome)
					if strings.HasPrefix(line, "WPP characteristic") || strings.HasPrefix(line, writeLength) {
						events = append(events, line)
					}
				}
			}
			r, err := inspectStandard(ctx, f, progress)
			if !errors.Is(err, ctx.Err()) || r.Firmware != "1.2" || r.Battery == nil {
				t.Fatalf("standard report=%+v err=%v", r, err)
			}
			wantCalls := []uint16{1, 2, 0x180a, 0x2a24, 0x2a26, 0x2a27, 0x2a28, 0x180f, 0x2a19}
			var wantEvents []string
			var wantPairs [][2]string
			if tc.outcome != "" {
				prefix := "WPP characteristic (" + tc.profile + " profile): "
				wantEvents = append(wantEvents, prefix+"starting", prefix+tc.outcome)
				wantCalls = append(wantCalls, 4)
				wantPairs = append(wantPairs, pair)
			}
			if tc.limit != "" {
				wantEvents = append(wantEvents, writeLength+tc.limit)
			}
			if !slices.Equal(events, wantEvents) || !slices.Equal(f.calls, append(wantCalls, 3)) || !slices.Equal(f.pairs, wantPairs) {
				t.Fatalf("events=%v want=%v calls=%x pairs=%v", events, wantEvents, f.calls, f.pairs)
			}
		})
	}
}

func TestStandardInspectionReportsOnlyOutcomesAndKeepsReadOrder(t *testing.T) {
	type event struct {
		item    GATTItem
		outcome GATTOutcome
	}
	for _, tc := range []struct {
		readErr    error
		noServices bool
		want       []event
	}{
		{nil, false, []event{{GATTModel, GATTCollected}, {GATTHardware, GATTNotExposed}, {GATTSoftware, GATTInvalid}, {GATTBattery, GATTCollected}}},
		{ErrGATTDenied, false, []event{{GATTModel, GATTDenied}}},
		{context.DeadlineExceeded, false, []event{{GATTModel, GATTTimeout}}},
		{nil, true, []event{{GATTDeviceInformation, GATTNotExposed}, {GATTBatteryService, GATTNotExposed}, {GATTModel, GATTNotExposed}, {GATTBattery, GATTNotExposed}}},
	} {
		f := &standardFake{readErr: tc.readErr, noServices: tc.noServices}
		quiet := &standardFake{readErr: tc.readErr, noServices: tc.noServices}
		var events []event
		_, err := inspectStandard(context.Background(), f, func(i GATTItem, o GATTOutcome) { events = append(events, event{i, o}) })
		_, quietErr := inspectStandard(context.Background(), quiet, nil)
		if !errors.Is(err, quietErr) || !slices.Equal(f.calls, quiet.calls) {
			t.Fatalf("verbose changed inspection: calls %x vs %x, errors %v vs %v", f.calls, quiet.calls, err, quietErr)
		}
		want := append(tc.want, event{GATTConnection, GATTStarting}, event{GATTServiceDiscovery, GATTStarting}, event{GATTWithingsService, GATTPresent})
		for _, e := range want {
			if !slices.Contains(events, e) {
				t.Errorf("missing %v in %v", e, events)
			}
		}
		if len(events) < 2 || !slices.Equal(events[len(events)-2:], []event{{GATTCleanup, GATTStarting}, {GATTCleanup, GATTComplete}}) {
			t.Errorf("missing terminal cleanup in %v", events)
		}
	}
}

func TestStandardModelAllowsSleepButNotPrivateSuffixes(t *testing.T) {
	for _, name := range []string{"Sleep", "Sleep Analyzer", "WSM02"} {
		if safeModel([]byte(name)) != name || safeModel([]byte(name+" private")) != "" {
			t.Fatalf("unexpected model filtering for %q", name)
		}
	}
}
