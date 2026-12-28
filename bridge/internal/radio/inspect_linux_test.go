//go:build linux && !android

package radio

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	ble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
)

const testAddress = "12:34:56:78:9A:BC"
const testDevice ble.ObjectPath = "/org/bluez/hci0/dev_12_34_56_78_9A_BC"

type fakeGATTBus struct {
	objects      ble.Objects
	calls        []string
	values       map[ble.ObjectPath][]byte
	readErrors   map[ble.ObjectPath]error
	connectError error
	afterConnect func()
}

func (b *fakeGATTBus) Objects(ctx context.Context) (ble.Objects, error) { return b.objects, ctx.Err() }
func (b *fakeGATTBus) connectDevice(ctx context.Context, p ble.ObjectPath) error {
	return b.call(ctx, p, "Connect")
}
func (b *fakeGATTBus) disconnectDevice(ctx context.Context, p ble.ObjectPath) error {
	return b.call(ctx, p, "Disconnect")
}
func (b *fakeGATTBus) call(ctx context.Context, p ble.ObjectPath, method string) error {
	if p != testDevice || ctx.Err() != nil {
		panic("unexpected call")
	}
	if _, ok := ctx.Deadline(); !ok {
		panic("missing deadline")
	}
	b.calls = append(b.calls, method)
	switch method {
	case "Connect":
		if b.connectError != nil {
			return b.connectError
		}
		b.objects[p][deviceInterface]["Connected"] = true
		if b.afterConnect != nil {
			b.afterConnect()
		}
	case "Disconnect":
	default:
		panic("unexpected method")
	}
	return nil
}
func (b *fakeGATTBus) readValue(ctx context.Context, p ble.ObjectPath) ([]byte, error) {
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > readLimit {
		panic("missing per-read deadline")
	}
	if _, ok := b.values[p]; !ok {
		panic("read outside allowlist or wrong device")
	}
	b.calls = append(b.calls, "Read")
	return b.values[p], b.readErrors[p]
}

func fakeGATT(connected bool) *fakeGATTBus {
	return &fakeGATTBus{objects: ble.Objects{testDevice: {deviceInterface: {"Address": testAddress, "Connected": connected, "ServicesResolved": true}}}, values: map[ble.ObjectPath][]byte{}}
}
func (b *fakeGATTBus) service(path ble.ObjectPath, uuid string, target ble.ObjectPath) {
	b.objects[path] = map[string]map[string]any{gattService: {"UUID": uuid, "Device": target}}
}
func (b *fakeGATTBus) char(s ble.ObjectPath, suffix, uuid string, value []byte, flags ...string) {
	p := s + ble.ObjectPath("/"+suffix)
	b.objects[p] = map[string]map[string]any{gattCharacteristic: {"UUID": uuid, "Flags": flags, "Service": s}}
	if value != nil {
		b.values[p] = value
	}
}

func TestGATTReadsOnlyStandardFieldsOnSelectedDevice(t *testing.T) {
	b := fakeGATT(false)
	info, battery := testDevice+"/service001", testDevice+"/service002"
	b.service(info, deviceInformationUUID, testDevice)
	b.service(battery, batteryServiceUUID, testDevice)
	b.service(testDevice+"/service003", batteryServiceUUID, "/other")
	b.char(info, "model", gattUUID("2a24"), []byte("Body Scan"), "read")
	b.char(info, "firmware", gattUUID("2a26"), []byte("1.23.4"), "read")
	b.char(info, "hardware", gattUUID("2a27"), []byte("private\x1b[2J"), "read")
	b.char(info, "software", gattUUID("2a28"), []byte("123456789012"), "read")
	b.char(info, "serial", gattUUID("2a25"), nil, "read")
	b.char(info, "wrong_service", gattUUID("2a19"), nil, "read")
	b.char(battery, "battery", gattUUID("2a19"), []byte{0}, "read")
	got, err := inspectGATT(context.Background(), b, testAddress, nil)
	if err != nil || !got.DeviceInformation || !got.BatteryService || got.Model != "Body Scan" || got.Firmware != "1.23.4" || got.Hardware != "" || got.Software != "" || got.Battery == nil || *got.Battery != 0 {
		t.Fatalf("report = %+v, error = %v", got, err)
	}
	if !slices.Equal(b.calls, []string{"Connect", "Read", "Read", "Read", "Read", "Read", "Disconnect"}) {
		t.Fatalf("calls = %v", b.calls)
	}
}

func TestGATTDoesNotDisconnectConnectionsItDoesNotOwn(t *testing.T) {
	b := fakeGATT(true)
	got, err := inspectGATT(context.Background(), b, testAddress, nil)
	if err != nil || got.DeviceInformation || got.BatteryService || len(b.calls) != 0 {
		t.Fatalf("report = %+v; err = %v; calls = %v", got, err, b.calls)
	}
	b = fakeGATT(false)
	b.connectError = &ble.BusError{Name: "org.bluez.Error.InProgress"}
	if _, err = inspectGATT(context.Background(), b, testAddress, nil); err == nil || !slices.Equal(b.calls, []string{"Connect"}) {
		t.Fatalf("err = %v; calls = %v", err, b.calls)
	}
}

func TestGATTStopsOnDeniedAndCleansUpAfterCancellation(t *testing.T) {
	for _, cancelDuringConnect := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		b := fakeGATT(false)
		info := testDevice + "/service001"
		b.service(info, deviceInformationUUID, testDevice)
		b.char(info, "model", gattUUID("2a24"), []byte("Body Scan"), "read")
		b.char(info, "firmware", gattUUID("2a26"), []byte("12"), "read")
		b.char(info, "hardware", gattUUID("2a27"), []byte("12"), "read")
		b.readErrors = map[ble.ObjectPath]error{info + "/firmware": &ble.BusError{Name: "org.bluez.Error.NotAuthorized", Message: "private error"}}
		want, calls := ErrGATTDenied, []string{"Connect", "Read", "Read", "Disconnect"}
		if cancelDuringConnect {
			b.afterConnect = cancel
			want, calls = context.Canceled, []string{"Connect", "Disconnect"}
		}
		events := map[GATTItem]GATTOutcome{}
		report, err := inspectGATT(ctx, b, testAddress, func(item GATTItem, result GATTOutcome) { events[item] = result })
		cancel()
		if events[GATTCleanup] != GATTComplete || (cancelDuringConnect && events[GATTServiceDiscovery] != GATTCanceled) || (!cancelDuringConnect && events[GATTFirmware] != GATTDenied) {
			t.Fatalf("events = %v", events)
		}
		if !errors.Is(err, want) || !slices.Equal(b.calls, calls) {
			t.Fatalf("err = %v, calls = %v", err, b.calls)
		}
		if !cancelDuringConnect && (!report.DeviceInformation || report.Model != "Body Scan" || report.Firmware != "" || report.Hardware != "") {
			t.Fatalf("partial report = %+v", report)
		}
	}
}

func TestGATTContinuesAfterUnsupportedFieldAndSkipsAmbiguousOrMalformedResults(t *testing.T) {
	b := fakeGATT(true)
	info, battery := testDevice+"/service001", testDevice+"/service002"
	b.service(info, deviceInformationUUID, testDevice)
	b.service(battery, batteryServiceUUID, testDevice)
	b.char(info, "model", gattUUID("2a24"), []byte("WBS08"), "read")
	b.char(info, "firmware", gattUUID("2a26"), []byte("42"), "read")
	b.char(info, "hardware", gattUUID("2a27"), nil, "read")
	b.char(info, "duplicate", gattUUID("2a27"), nil, "read")
	b.char(info, "software", gattUUID("2a28"), []byte("v1.0"), "read")
	b.char(battery, "battery", gattUUID("2a19"), []byte{101}, "read")
	b.readErrors = map[ble.ObjectPath]error{info + "/firmware": &ble.BusError{Name: "org.bluez.Error.NotSupported"}}
	r, err := inspectGATT(context.Background(), b, testAddress, nil)
	if err != nil || r.Model != "WBS08" || r.Software != "v1.0" || r.Firmware != "" || r.Hardware != "" || r.Battery != nil || !slices.Equal(b.calls, []string{"Read", "Read", "Read", "Read"}) {
		t.Fatalf("report = %+v, error = %v, calls = %v", r, err, b.calls)
	}
}

func TestGATTReadValueUsesEmptyOptionsAndDecodesBlueZReply(t *testing.T) {
	address := privateBus(t)
	fake := start(t, address)
	if err := fake.conn.ExportMethodTable(map[string]any{
		"ReadValue": func(options map[string]dbus.Variant) ([]byte, *dbus.Error) {
			if len(options) != 0 {
				return nil, dbus.MakeFailedError(errors.New("unexpected read options"))
			}
			return []byte{63}, nil
		},
	}, charPath, gattCharacteristic); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), readLimit)
	defer cancel()
	b, err := openBus(ctx, func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.Connect(address, opts...) })
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	value, err := b.readValue(ctx, ble.ObjectPath(charPath))
	if err != nil || !slices.Equal(value, []byte{63}) {
		t.Fatalf("value = %v, error = %v", value, err)
	}
}

func TestGATTVerboseRecognizesOnlyKnownWithingsServiceOnSelectedDevice(t *testing.T) {
	for _, known := range []bool{false, true} {
		b := fakeGATT(true)
		b.service(testDevice+"/other", "00000020-5749-5448-ffff-000000000000", testDevice)
		b.service(testDevice+"/foreign", "00000020-5749-5448-000a-000000000000", "/other")
		want := GATTNotExposed
		if known {
			b.service(testDevice+"/known", "00000020-5749-5448-000A-000000000000", testDevice)
			b.char(testDevice+"/known", "private", "00000024-5749-5448-000a-000000000000", nil, "read")
			want = GATTPresent
		}
		seen := map[GATTItem]GATTOutcome{}
		var labels []string
		report, err := inspectGATT(context.Background(), b, testAddress, func(item GATTItem, result GATTOutcome) {
			seen[item] = result
			if result == GATTPresent {
				labels = append(labels, item.String())
			}
		})
		var wantLabels []string
		if known {
			wantLabels = []string{"known Withings service", "known Withings service (WBS08 profile)"}
		}
		if !slices.Equal(labels, wantLabels) {
			t.Errorf("presence labels = %q, want %q", labels, wantLabels)
		}
		if err != nil || len(b.calls) != 0 || report.DeviceInformation || report.BatteryService || seen[GATTWithingsService] != want || seen[GATTDeviceInformation] != GATTNotExposed || seen[GATTBatteryService] != GATTNotExposed || seen[GATTCleanup] != GATTLeftConnected {
			t.Fatalf("report=%+v err=%v calls=%v events=%v", report, err, b.calls, seen)
		}
	}
}

func TestLayoutListsTheSelectedDeviceWithoutReadingValues(t *testing.T) {
	b := fakeGATT(false)
	b.service(testDevice+"/service002", sleepWPP, testDevice)
	b.service(testDevice+"/service001", deviceInformationUUID, testDevice)
	b.service("/other/service001", batteryServiceUUID, "/other")
	b.char(testDevice+"/service002", "char1", "00000024-5749-5448-003f-000000000000", []byte("private"), "write", "notify")
	got, err := inspectLayout(t.Context(), b, testAddress)
	if err != nil || len(got.Services) != 2 || got.Services[0].UUID != deviceInformationUUID || got.Services[1].UUID != sleepWPP ||
		len(got.Services[1].Characteristics) != 1 || !slices.Equal(got.Services[1].Characteristics[0].Properties, []string{"write", "notify"}) {
		t.Fatalf("%+v %v", got, err)
	}
	if !slices.Equal(b.calls, []string{"Connect", "Disconnect"}) {
		t.Fatal(b.calls)
	}
	if _, err := inspectLayout(t.Context(), b, "private"); !errors.Is(err, ErrGATTTarget) {
		t.Fatal(err)
	}
}

func TestBlueZSleepInspectionUsesOnlyTheSelectedDevice(t *testing.T) {
	b := fakeGATT(false)
	svc := testDevice + "/service01"
	b.service(svc, sharedSleepService, testDevice)
	b.service("/other/service", sharedSleepService, "/other")
	b.char(svc, "wpp", "00000004"+sharedSleepService[8:], nil, "write", "notify")
	b.char(svc, "bonding", "00000006"+sharedSleepService[8:], []byte("private"), "read")
	b.char(svc, "unrelated", "00000009"+sharedSleepService[8:], nil, "read")
	report, err := inspectBlueZSleep(t.Context(), b, testAddress, false)
	if err != nil || report.Status != "available" || *report.Fields[2].Bytes != 7 || !slices.Equal(b.calls, []string{"Connect", "Read", "Disconnect"}) {
		t.Fatal(report, err, b.calls)
	}
	b.readErrors = map[ble.ObjectPath]error{svc + "/bonding": &ble.BusError{Name: "org.bluez.Error.NotAuthorized"}}
	report, err = inspectBlueZSleep(t.Context(), b, testAddress, false)
	if err != nil || report.Status != "partial" || report.Fields[2].Status != "denied" {
		t.Fatal(report, err)
	}
}
