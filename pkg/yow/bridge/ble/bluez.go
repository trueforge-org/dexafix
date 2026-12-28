package bridgeble

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// The names of BlueZ on the system bus.
const (
	bluezService   = "org.bluez"
	ifDevice       = "org.bluez.Device1"
	ifAdapter      = "org.bluez.Adapter1"
	ifAgentManager = "org.bluez.AgentManager1"
	ifService      = "org.bluez.GattService1"
	ifChar         = "org.bluez.GattCharacteristic1"
	ifProperties   = "org.freedesktop.DBus.Properties"

	// AgentPath is where the pairing agent is exported.
	AgentPath = ObjectPath("/org/dexafix/bridge/agent")
	// AgentInterface is the interface of a pairing agent.
	AgentInterface = "org.bluez.Agent1"
)

// ObjectPath is a D-Bus object path, told apart from a string.
type ObjectPath string

// Variant is a D-Bus variant.
type Variant struct{ Value any }

// BusError is an error reply of D-Bus.
type BusError struct{ Name, Message string }

func (e *BusError) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Message
}

func busErrorName(err error) string {
	var e *BusError
	if errors.As(err, &e) {
		return e.Name
	}
	return ""
}

// Objects are BlueZ's managed objects: path, interface and property, with plain Go values (string,
// bool, int16, []string and ObjectPath).
type Objects map[ObjectPath]map[string]map[string]any

// Bus is what this package needs of a connection to the system bus. Every call goes to org.bluez.
type Bus interface {
	// Objects returns the managed objects of BlueZ.
	Objects(ctx context.Context) (Objects, error)
	// Call calls a method. The arguments are strings, ObjectPaths, Variants and map[string]Variant.
	Call(ctx context.Context, path ObjectPath, iface, method string, args ...any) error
	// HasMethod reports whether an object's introspection has a method.
	HasMethod(ctx context.Context, path ObjectPath, iface, method string) (bool, error)
	// AcquireNotify calls AcquireNotify on a characteristic, closes the handle it gives and returns
	// the ATT MTU.
	AcquireNotify(ctx context.Context, path ObjectPath) (mtu int, err error)
	// Watch calls changed for each PropertiesChanged of path until stop.
	Watch(ctx context.Context, path ObjectPath, changed func(iface string, props map[string]any)) (stop func(), err error)
	// ExportAgent serves an Agent1 object at path whose methods ask policy; an error of the policy
	// is the reply.
	ExportAgent(path ObjectPath, policy func(method string, device ObjectPath) error) error
	// Close ends the connection, which drops the agent, the discovery and the watches.
	Close() error
}

// PairingPolicy is what the temporary pairing agent answers: it lets the one selected scale pair
// without a question and refuses everything else.
//
// yow:mirror bridge/src/yow_bridge/transports/bluez.py#PairingAgent
func PairingPolicy(selected ObjectPath) func(method string, device ObjectPath) error {
	reject := func(message string) error { return &BusError{"org.bluez.Error.Rejected", message} }
	return func(method string, device ObjectPath) error {
		if method == "Release" || method == "Cancel" {
			return nil
		}
		if device != selected {
			return reject("Only the selected scale may pair")
		}
		switch method {
		case "RequestAuthorization", "AuthorizeService":
			return nil
		case "RequestConfirmation":
			return reject("Pair using the Linux Bluetooth settings to confirm a passkey")
		}
		return reject("Pair in Linux Bluetooth settings first")
	}
}

// BlueZ is the scale.Backend of Linux.
type BlueZ struct {
	Open    func(ctx context.Context) (Bus, error) // a new connection to the system bus
	Timings *Timings                               // nil: DefaultTimings
	Logf    func(format string, args ...any)
	// All reports every device that BlueZ hears, not only what may be a scale. For local diagnostics.
	All bool

	mu   sync.Mutex
	seen map[string]ObjectPath // by device id, of the last scan
}

var _ scale.Backend = (*BlueZ)(nil)

func (b *BlueZ) timings() Timings {
	if b.Timings != nil {
		return *b.Timings
	}
	return DefaultTimings()
}

func (b *BlueZ) logf(format string, args ...any) {
	if b.Logf != nil {
		b.Logf(format, args...)
	}
}

func text(v any) string { s, _ := v.(string); return s }
func flag(v any) bool   { x, _ := v.(bool); return x }

func pathOf(v any) ObjectPath { p, _ := v.(ObjectPath); return p }

// Adapter is the first powered adapter.
//
// yow:mirror bridge/src/yow_bridge/transports/bluez.py#BlueZ.adapter
func Adapter(objects Objects) (ObjectPath, error) {
	for _, path := range slices.Sorted(maps.Keys(objects)) {
		if flag(objects[path][ifAdapter]["Powered"]) {
			return path, nil
		}
	}
	return "", failure("Turn on a Linux Bluetooth adapter (check bluetooth.service and rfkill)")
}

// call is Call with a timeout.
//
// yow:mirror bridge/src/yow_bridge/transports/bluez.py#BlueZ.call
func (b *BlueZ) call(ctx context.Context, bus Bus, timeout time.Duration, path ObjectPath, iface, method string, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return bus.Call(ctx, path, iface, method, args...)
}

func (b *BlueZ) objects(ctx context.Context, bus Bus) (Objects, error) {
	ctx, cancel := context.WithTimeout(ctx, b.timings().Discover)
	defer cancel()
	return bus.Objects(ctx)
}

// device is the properties of a device; nil when BlueZ no longer has it.
func (b *BlueZ) device(ctx context.Context, bus Bus, path ObjectPath) (map[string]any, error) {
	objects, err := b.objects(ctx, bus)
	if err != nil {
		return nil, err
	}
	return objects[path][ifDevice], nil
}

// cleanup is a call whose failure does not matter: a transient device may be gone already.
func (b *BlueZ) cleanup(bus Bus, path ObjectPath, iface, method string, args ...any) {
	if err := b.call(context.Background(), bus, b.timings().Short, path, iface, method, args...); err != nil {
		b.logf("BLE clean-up: %s failed: %v", method, err)
	}
}

// Scan reports the scales that BlueZ discovers on LE until ctx ends. It takes what BlueZ lists with a
// signal strength, which it only has while it hears the device.
//
// yow:mirror bridge/src/yow_bridge/transports/ble.py#Backend.scan
func (b *BlueZ) Scan(ctx context.Context, found func(scale.Candidate)) error {
	b.mu.Lock()
	b.seen = map[string]ObjectPath{}
	b.mu.Unlock()
	bus, err := b.Open(ctx)
	if err != nil {
		return scanError(ctx, err)
	}
	defer bus.Close()
	objects, err := b.objects(ctx, bus)
	if err != nil {
		return scanError(ctx, err)
	}
	radio, err := Adapter(objects)
	if err != nil {
		return err
	}
	t := b.timings()
	filter := map[string]Variant{"Transport": {"le"}}
	if err := b.call(ctx, bus, t.Short, radio, ifAdapter, "SetDiscoveryFilter", filter); err != nil {
		return scanError(ctx, err)
	}
	if err := b.call(ctx, bus, t.Short, radio, ifAdapter, "StartDiscovery"); err != nil {
		return scanError(ctx, err)
	}
	// The radio is free before Scan returns.
	defer b.cleanup(bus, radio, ifAdapter, "StopDiscovery")
	reported := map[ObjectPath]string{}
	for {
		for _, path := range slices.Sorted(maps.Keys(objects)) {
			props := objects[path][ifDevice]
			strength, heard := props["RSSI"].(int16)
			address := text(props["Address"])
			uuids, _ := props["UUIDs"].([]string)
			name := text(props["Name"])
			if !heard || address == "" || pathOf(props["Adapter"]) != radio || (!b.All && !scale.ScaleCandidate(name, uuids)) {
				continue
			}
			if last, ok := reported[path]; ok && last == name {
				continue
			}
			reported[path] = name
			b.mu.Lock()
			b.seen[address] = path
			b.mu.Unlock()
			rssi := int(strength)
			found(candidate(address, name, &rssi, uuids))
		}
		if !pause(ctx, t.ScanEvery) {
			return nil
		}
		if objects, err = b.objects(ctx, bus); err != nil {
			return scanError(ctx, err)
		}
	}
}

// scanError is nil for what failed because the scan ended.
func scanError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("Bluetooth scan failed: %w", err)
}

// prepare selects LE for a dual-mode scale without losing a bond. A newer BlueZ has PreferredBearer.
// An older one prefers Classic when a dual-mode advertisement reports both bearers at once; its
// ConnectDevice can force LE, but only for a device it has not cached, so an unpaired and
// disconnected discovery entry, and only that, is removed. Both need experimental D-Bus on the BlueZ
// releases concerned, which the user configures.
//
// yow:mirror bridge/src/yow_bridge/transports/bluez.py#BlueZ.prepare_ble
func (b *BlueZ) prepare(ctx context.Context, bus Bus, path ObjectPath) error {
	t := b.timings()
	props, err := b.device(ctx, bus, path)
	if err != nil {
		return err
	}
	if props == nil {
		return errScanAgain
	}
	if _, has := props["PreferredBearer"]; has {
		return b.call(ctx, bus, t.Short, path, ifProperties, "Set", ifDevice, "PreferredBearer", Variant{"le"})
	}
	if flag(props["Paired"]) || flag(props["Connected"]) {
		return nil
	}
	radio := pathOf(props["Adapter"])
	has, err := bus.HasMethod(ctx, radio, ifAdapter, "ConnectDevice")
	if err != nil {
		return err
	}
	if !has {
		return failure("WBS06 needs explicit LE selection: enable BlueZ experimental D-Bus " +
			"(Experimental=true in /etc/bluetooth/main.conf), restart bluetooth.service and turn Bluetooth on.")
	}
	// Look again right before removing the disposable entry of the discovery cache.
	current, err := b.device(ctx, bus, path)
	if err != nil {
		return err
	}
	if flag(current["Paired"]) || flag(current["Connected"]) {
		return nil
	}
	if err := b.call(ctx, bus, t.Connect, radio, ifAdapter, "RemoveDevice", path); err != nil {
		return err
	}
	kind := text(props["AddressType"])
	if kind == "" {
		kind = "public"
	}
	err = b.call(ctx, bus, t.Connect, radio, ifAdapter, "ConnectDevice",
		map[string]Variant{"Address": {text(props["Address"])}, "AddressType": {kind}})
	if err != nil {
		// Giving up our wait does not stop BlueZ's attempt; Disconnect does.
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			b.cleanup(bus, path, ifDevice, "Disconnect")
		}
		return err
	}
	return nil
}

// pair pairs with the scale, with an agent that answers for this device only and is gone afterwards.
//
// yow:mirror bridge/src/yow_bridge/transports/bluez.py#BlueZ.pair
func (b *BlueZ) pair(ctx context.Context, bus Bus, path ObjectPath) error {
	t := b.timings()
	props, err := b.device(ctx, bus, path)
	if err != nil {
		return err
	}
	if props == nil {
		return failure("Scan again before pairing this scale")
	}
	if flag(props["Paired"]) {
		return nil
	}
	if err := b.agent(ctx, bus, path); err != nil {
		return err
	}
	defer b.cleanup(bus, "/org/bluez", ifAgentManager, "UnregisterAgent", AgentPath)
	err = b.call(ctx, bus, t.Pair, path, ifDevice, "Pair")
	switch {
	case err == nil || busErrorName(err) == "org.bluez.Error.AlreadyExists":
		return nil
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		b.cleanup(bus, path, ifDevice, "CancelPairing")
	}
	return fmt.Errorf("Pairing with the scale failed: %w", err)
}

// yow:mirror bridge/src/yow_bridge/transports/bluez.py#BlueZ.agent
func (b *BlueZ) agent(ctx context.Context, bus Bus, path ObjectPath) error {
	if err := bus.ExportAgent(AgentPath, PairingPolicy(path)); err != nil {
		return err
	}
	return b.call(ctx, bus, b.timings().Short, "/org/bluez", ifAgentManager, "RegisterAgent", AgentPath, "NoInputNoOutput")
}

// wait looks at the device until ready says so.
func (b *BlueZ) wait(ctx context.Context, bus Bus, path ObjectPath) (Objects, error) {
	t := b.timings()
	ctx, cancel := context.WithTimeout(ctx, t.Discover)
	defer cancel()
	for {
		objects, err := bus.Objects(ctx)
		if err != nil {
			return nil, err
		}
		props := objects[path][ifDevice]
		if !flag(props["Connected"]) {
			return nil, errScaleGone
		}
		if flag(props["ServicesResolved"]) {
			return objects, nil
		}
		if !pause(ctx, t.Poll) {
			return nil, ctx.Err()
		}
	}
}

var errScaleGone error = &scale.Error{Kind: scale.ConnectionError, Message: "Scale disconnected"}

// findCharacteristic returns the first known WPP pair of a device and the path of its
// characteristic.
//
// yow:mirror bridge/src/yow_bridge/transports/ble.py#find_wpp
func findCharacteristic(objects Objects, device ObjectPath) (scale.WPPService, ObjectPath, bool) {
	paths := slices.Sorted(maps.Keys(objects))
	for _, pair := range scale.WPPServices() {
		for _, service := range paths {
			props := objects[service][ifService]
			if pathOf(props["Device"]) != device || !sameUUID(text(props["UUID"]), pair.Service) {
				continue
			}
			for _, ch := range paths {
				c := objects[ch][ifChar]
				if pathOf(c["Service"]) == service && sameUUID(text(c["UUID"]), pair.Characteristic) {
					return pair, ch, true
				}
			}
		}
	}
	return scale.WPPService{}, "", false
}

// serviceUUIDs lists the GATT services BlueZ has of a device.
func serviceUUIDs(objects Objects, device ObjectPath) []string {
	var out []string
	for _, path := range slices.Sorted(maps.Keys(objects)) {
		if props := objects[path][ifService]; pathOf(props["Device"]) == device {
			out = append(out, text(props["UUID"]))
		}
	}
	return out
}

// notifyMTU asks BlueZ for the real ATT MTU, which it tells only with an acquired handle.
//
// yow:mirror bridge/src/yow_bridge/transports/bluez.py#BlueZ.notify_mtu
func (b *BlueZ) notifyMTU(ctx context.Context, bus Bus, ch ObjectPath) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, b.timings().Notify)
	defer cancel()
	mtu, err := bus.AcquireNotify(ctx, ch)
	if err != nil {
		return 0, err
	}
	if mtu < 23 || mtu > 517 {
		return 0, failure("BlueZ returned an invalid ATT MTU")
	}
	return mtu, nil
}

// Connect opens a scale of the last scan over LE, pairs it and subscribes to it.
//
// yow:mirror bridge/src/yow_bridge/transports/ble.py#Backend.connect
func (b *BlueZ) Connect(ctx context.Context, deviceID string, receive func([]byte), disconnected func()) (scale.Transport, error) {
	b.mu.Lock()
	path, known := b.seen[deviceID]
	b.mu.Unlock()
	if !known {
		return nil, errScanAgain
	}
	bus, err := b.Open(ctx)
	if err != nil {
		return nil, fmt.Errorf("Could not reach the Bluetooth service: %w", err)
	}
	started := time.Now()
	b.logf("Connecting to %s (%s)", deviceID, path)
	if err := b.prepare(ctx, bus, path); err != nil {
		b.logf("Preparing the LE link failed after %s: %v (%s)", since(started), err, busErrorName(err))
		_ = bus.Close()
		return nil, err
	}
	l, err := b.open(ctx, bus, path, receive, once(disconnected))
	if err != nil {
		b.logf("Setting up the link failed after %s: %v (%s)", since(started), err, busErrorName(err))
		// A link BlueZ made for us is not left behind, nor an attempt still under way: giving up
		// our wait does not stop it, Disconnect does.
		b.cleanup(bus, path, ifDevice, "Disconnect")
		_ = bus.Close()
		return nil, err
	}
	return l, nil
}

func (b *BlueZ) open(ctx context.Context, bus Bus, path ObjectPath, receive func([]byte), lost func()) (*link, error) {
	t := b.timings()
	props, err := b.device(ctx, bus, path)
	if err == nil && !flag(props["Connected"]) {
		err = b.call(ctx, bus, t.Connect, path, ifDevice, "Connect")
		if busErrorName(err) == "org.bluez.Error.AlreadyConnected" {
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}
	objects, err := b.wait(ctx, bus, path)
	if err != nil {
		return nil, err
	}
	b.logf("Connected; BlueZ lists services %v", serviceUUIDs(objects, path))
	pair, ch, found := findCharacteristic(objects, path)
	if !found {
		services := serviceUUIDs(objects, path)
		logServices(b.logf, services)
		return nil, noWPP(services, "; remove the scale's old Classic pairing in Linux Bluetooth settings and retry")
	}
	// Establish LE before Pair: asking an older BlueZ to pair a disconnected dual-mode device can
	// select BR/EDR, which shows the serial port service instead of GATT.
	b.logf("Using service %s, characteristic %s; pairing", pair.Service, pair.Characteristic)
	if err := b.pair(ctx, bus, path); err != nil {
		return nil, err
	}
	mtu, err := b.notifyMTU(ctx, bus, ch)
	if err != nil {
		return nil, err
	}
	b.logf("Paired; ATT MTU %d; subscribing to notifications", mtu)
	// Let BlueZ release the temporary handle before subscribing.
	pause(ctx, t.Settle)

	var watches []func()
	stopWatching := func() {
		for _, stop := range watches {
			stop()
		}
	}
	var closing sync.Once
	var closeErr error
	value := func(iface string, props map[string]any) {
		if data, ok := props["Value"].([]byte); ok && iface == ifChar {
			receive(slices.Clone(data))
		}
	}
	connection := func(iface string, props map[string]any) {
		if connected, ok := props["Connected"].(bool); ok && !connected && iface == ifDevice {
			lost()
		}
	}
	for _, watch := range []struct {
		path    ObjectPath
		changed func(string, map[string]any)
	}{{ch, value}, {path, connection}} {
		stop, err := bus.Watch(ctx, watch.path, watch.changed)
		if err != nil {
			stopWatching()
			return nil, err
		}
		watches = append(watches, stop)
	}
	if err := b.call(ctx, bus, t.Notify, ch, ifChar, "StartNotify"); err != nil {
		stopWatching()
		return nil, fmt.Errorf("Could not enable notifications: %w", err)
	}
	return &link{
		maxWrite: scale.MaxWriteForMTU(mtu),
		info:     pair.Info(),
		write: func(ctx context.Context, data []byte) error {
			// "request" is a write with response.
			err := b.call(ctx, bus, t.Write, ch, ifChar, "WriteValue", data, map[string]Variant{"type": {"request"}})
			if err != nil && strings.HasPrefix(busErrorName(err), "org.freedesktop.DBus.Error.UnknownObject") {
				return errScaleGone
			}
			return err
		},
		shut: func() error {
			closing.Do(func() {
				b.cleanup(bus, ch, ifChar, "StopNotify")
				closeErr = b.call(context.Background(), bus, t.Disconnect, path, ifDevice, "Disconnect")
				stopWatching()
				closeErr = errors.Join(closeErr, bus.Close())
				lost()
			})
			return closeErr
		},
	}, nil
}
