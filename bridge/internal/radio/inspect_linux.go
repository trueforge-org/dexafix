//go:build linux && !android

package radio

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	ble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
)

const (
	GATTInspectionAvailable = true
	GATTInspectionBackend   = "Linux BlueZ"
	deviceInterface         = "org.bluez.Device1"
	gattService             = "org.bluez.GattService1"
	gattCharacteristic      = "org.bluez.GattCharacteristic1"
	uuidSuffix              = "-0000-1000-8000-00805f9b34fb"
	deviceInformationUUID   = "0000180a" + uuidSuffix
	batteryServiceUUID      = "0000180f" + uuidSuffix
	inspectLimit            = 20 * time.Second
	readLimit               = 4 * time.Second
	disconnectLimit         = 3 * time.Second
)

func gattUUID(short string) string { return "0000" + short + uuidSuffix }

// No raw writes, notifications or pairing-agent operations are part of this transport.
type inspectionBus interface {
	Objects(context.Context) (ble.Objects, error)
	connectDevice(context.Context, ble.ObjectPath) error
	disconnectDevice(context.Context, ble.ObjectPath) error
	readValue(context.Context, ble.ObjectPath) ([]byte, error)
}

func (b *bus) connectDevice(ctx context.Context, path ble.ObjectPath) error {
	return b.Call(ctx, path, deviceInterface, "Connect")
}

func (b *bus) disconnectDevice(ctx context.Context, path ble.ObjectPath) error {
	return b.Call(ctx, path, deviceInterface, "Disconnect")
}

func (b *bus) readValue(ctx context.Context, p ble.ObjectPath) ([]byte, error) {
	var value []byte
	err := b.object(p).CallWithContext(ctx, gattCharacteristic+".ReadValue", 0, map[string]dbus.Variant{}).Store(&value)
	return value, busError(err)
}

// InspectGATT reads standard metadata from the selected scan result. Only call
// it with consent for BlueZ to use normal OS access controls: it may prompt to pair.
func InspectGATT(ctx context.Context, address string, progress GATTProgress) (GATTReport, error) {
	ctx, cancel := context.WithTimeout(ctx, inspectLimit)
	defer cancel()
	b, err := systemBus(ctx)
	if err != nil {
		return GATTReport{}, inspectError(err)
	}
	defer b.Close()
	return inspectGATT(ctx, b, address, progress)
}

var bleAddress = regexp.MustCompile(`(?i)^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)

func inspectGATT(ctx context.Context, b inspectionBus, address string, progress GATTProgress) (report GATTReport, err error) {
	err = inspectDevice(ctx, b, address, progress, func(ctx context.Context, objects ble.Objects, device ble.ObjectPath) (err error) {
		report, err = readStandardFields(ctx, b, objects, device, progress)
		return err
	})
	return report, err
}

// InspectLayout lists the services and characteristics of the selected scan result. It reads no
// value. BlueZ may prompt to pair, as for InspectGATT.
func InspectLayout(ctx context.Context, address string) (LayoutReport, error) {
	ctx, cancel := context.WithTimeout(ctx, inspectLimit)
	defer cancel()
	b, err := systemBus(ctx)
	if err != nil {
		return LayoutReport{}, inspectError(err)
	}
	defer b.Close()
	return inspectLayout(ctx, b, address)
}

func inspectLayout(ctx context.Context, b inspectionBus, address string) (report LayoutReport, err error) {
	err = inspectDevice(ctx, b, address, nil, func(_ context.Context, objects ble.Objects, device ble.ObjectPath) error {
		report = layoutOf(objects, device)
		return nil
	})
	return report, err
}

// layoutOf is in the order of the paths, which BlueZ makes from the attribute handles.
func layoutOf(objects ble.Objects, device ble.ObjectPath) LayoutReport {
	var b layoutBuilder
	paths := slices.Sorted(maps.Keys(objects))
	for _, service := range paths {
		props := objects[service][gattService]
		uuid, _ := props["UUID"].(string)
		if props["Device"] != device || !strings.HasPrefix(string(service), string(device)+"/") || !b.service(uuid) {
			continue
		}
		for _, path := range paths {
			props := objects[path][gattCharacteristic]
			if props["Service"] != service || !strings.HasPrefix(string(path), string(service)+"/") {
				continue
			}
			uuid, _ := props["UUID"].(string)
			flags, _ := props["Flags"].([]string)
			b.characteristic(uuid, flags)
		}
	}
	return b.done()
}

// inspectDevice connects to the device unless it is connected already, calls read once its services
// are known, and ends only a connection of its own.
func inspectDevice(ctx context.Context, b inspectionBus, address string, progress GATTProgress,
	read func(context.Context, ble.Objects, ble.ObjectPath) error) (err error) {
	ctx, cancel := context.WithTimeout(ctx, inspectLimit)
	defer cancel()
	if !bleAddress.MatchString(address) {
		return ErrGATTTarget
	}
	objects, err := b.Objects(ctx)
	if err != nil {
		return inspectError(err)
	}
	var device ble.ObjectPath
	var connected bool
	for path, ifaces := range objects {
		props := ifaces[deviceInterface]
		found, _ := props["Address"].(string)
		if !strings.EqualFold(found, address) {
			continue
		}
		state, ok := props["Connected"].(bool)
		if !ok || device != "" {
			return ErrGATTTarget
		}
		device, connected = path, state
	}
	if device == "" {
		return ErrGATTTarget
	}
	if connected {
		progress.emit(GATTConnection, GATTReused)
		defer progress.emit(GATTCleanup, GATTLeftConnected)
	} else {
		progress.emit(GATTConnection, GATTStarting)
		// Ownership requires a successful Connect from a disconnected snapshot.
		// InProgress/AlreadyConnected or an uncertain result do not grant ownership.
		if err = b.connectDevice(ctx, device); err != nil {
			err = inspectError(err)
			progress.emit(GATTConnection, progressOutcome(err))
			return err
		}
		defer func() {
			cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), disconnectLimit)
			defer stop()
			progress.emit(GATTCleanup, GATTStarting)
			disconnectErr := b.disconnectDevice(cleanup, device)
			progress.emit(GATTCleanup, progressOutcome(disconnectErr))
			if err == nil && disconnectErr != nil {
				err = errors.New("Bluetooth disconnect failed")
			}
		}()
		progress.emit(GATTConnection, GATTComplete)
	}
	progress.emit(GATTServiceDiscovery, GATTStarting)
	objects, err = resolvedObjects(ctx, b, device, address)
	if err != nil {
		progress.emit(GATTServiceDiscovery, progressOutcome(err))
		return err
	}
	return read(ctx, objects, device)
}

func resolvedObjects(ctx context.Context, b inspectionBus, device ble.ObjectPath, address string) (ble.Objects, error) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		objects, err := b.Objects(ctx)
		if err != nil {
			return nil, inspectError(err)
		}
		props := objects[device][deviceInterface]
		found, _ := props["Address"].(string)
		connected, _ := props["Connected"].(bool)
		if !connected || !strings.EqualFold(found, address) {
			return nil, ErrGATTTarget
		}
		if resolved, _ := props["ServicesResolved"].(bool); resolved {
			return objects, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func readStandardFields(ctx context.Context, b inspectionBus, objects ble.Objects, device ble.ObjectPath, progress GATTProgress) (GATTReport, error) {
	var report GATTReport
	services := map[ble.ObjectPath]string{}
	var withings withingsServiceMask
	for path, ifaces := range objects {
		props := ifaces[gattService]
		if props["Device"] != device || !strings.HasPrefix(string(path), string(device)+"/") {
			continue
		}
		uuid, _ := props["UUID"].(string)
		uuid = strings.ToLower(uuid)
		switch uuid {
		case deviceInformationUUID:
			report.DeviceInformation = true
			services[path] = deviceInformationUUID
		case batteryServiceUUID:
			report.BatteryService = true
			services[path] = batteryServiceUUID
		default:
			if progress != nil {
				withings |= knownWithingsMask(uuid)
			}
		}
	}
	progress.services(report, withings)
	// Fixed UUID pairs and read order; no project- or firmware-specific commands.
	for _, field := range []struct {
		service, uuid string
		item          GATTItem
	}{
		{deviceInformationUUID, gattUUID("2a24"), GATTModel},
		{deviceInformationUUID, gattUUID("2a26"), GATTFirmware},
		{deviceInformationUUID, gattUUID("2a27"), GATTHardware},
		{deviceInformationUUID, gattUUID("2a28"), GATTSoftware},
		{batteryServiceUUID, gattUUID("2a19"), GATTBattery},
	} {
		path := findReadable(objects, services, field.service, field.uuid)
		if path == "" {
			progress.emit(field.item, GATTNotExposed)
			continue
		}
		if err := ctx.Err(); err != nil {
			return report, err
		}
		readCtx, cancel := context.WithTimeout(ctx, readLimit)
		progress.emit(field.item, GATTStarting)
		value, err := b.readValue(readCtx, path)
		if err == nil {
			err = readCtx.Err()
		}
		cancel()
		if errorName(err) == "org.bluez.Error.NotSupported" {
			progress.emit(field.item, GATTNotExposed)
			continue
		}
		if err != nil {
			err = inspectError(err)
			progress.emit(field.item, progressOutcome(err))
			return report, err
		}
		progress.emit(field.item, report.collect(field.item, value))
	}
	return report, ctx.Err()
}

func findReadable(objects ble.Objects, services map[ble.ObjectPath]string, serviceUUID, uuid string) ble.ObjectPath {
	var found ble.ObjectPath
	for path, ifaces := range objects {
		props := ifaces[gattCharacteristic]
		service, _ := props["Service"].(ble.ObjectPath)
		charUUID, _ := props["UUID"].(string)
		flags, _ := props["Flags"].([]string)
		if services[service] != serviceUUID || !strings.HasPrefix(string(path), string(service)+"/") || !strings.EqualFold(charUUID, uuid) || !slices.Contains(flags, "read") {
			continue
		}
		if found != "" {
			return ""
		} // ambiguous instances: don't guess
		found = path
	}
	return found
}

func errorName(err error) string {
	var named *ble.BusError
	if errors.As(err, &named) {
		return named.Name
	}
	return ""
}

func inspectError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	}
	switch errorName(err) {
	case "org.freedesktop.DBus.Error.AccessDenied", "org.freedesktop.DBus.Error.AuthFailed",
		"org.bluez.Error.NotAuthorized", "org.bluez.Error.NotPermitted", "org.bluez.Error.Rejected",
		"org.bluez.Error.AuthenticationCanceled", "org.bluez.Error.AuthenticationFailed", "org.bluez.Error.AuthenticationRejected", "org.bluez.Error.AuthenticationTimeout":
		return ErrGATTDenied
	default:
		return errors.New("BlueZ inspection failed")
	}
}

// InspectSleep reads only the known Sleep metadata on the selected peripheral.
func InspectSleep(ctx context.Context, address string, full bool) (SleepReport, error) {
	b, err := systemBus(ctx)
	if err != nil {
		return SleepReport{}, inspectError(err)
	}
	defer b.Close()
	return inspectBlueZSleep(ctx, b, address, full)
}

func inspectBlueZSleep(ctx context.Context, b inspectionBus, address string, full bool) (report SleepReport, err error) {
	err = inspectDevice(ctx, b, address, nil, func(ctx context.Context, objects ble.Objects, device ble.ObjectPath) error {
		layout := layoutOf(objects, device)
		services := map[ble.ObjectPath]string{}
		for path, ifaces := range objects {
			props := ifaces[gattService]
			if props["Device"] == device && strings.HasPrefix(string(path), string(device)+"/") {
				uuid, _ := props["UUID"].(string)
				services[path] = strings.ToLower(uuid)
			}
		}
		var readErr error
		report, readErr = inspectSleep(ctx, layout, func(ctx context.Context, svc, uuid string) (sleepSample, error) {
			path := findReadable(objects, services, svc, uuid)
			if path == "" {
				return sleepSample{}, ErrGATTTarget
			}
			value, err := b.readValue(ctx, path)
			if err != nil {
				return sleepSample{}, inspectError(err)
			}
			return sleepSample{length: len(value), value: slices.Clone(value)}, nil
		}, full)
		return readErr
	})
	return report, err
}
