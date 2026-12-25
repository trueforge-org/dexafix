//go:build linux && !android

package radio

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

const (
	hciPath  = dbus.ObjectPath("/org/bluez/hci0")
	devPath  = dbus.ObjectPath("/org/bluez/hci0/dev_AA")
	svcPath  = dbus.ObjectPath("/org/bluez/hci0/dev_AA/service1")
	charPath = dbus.ObjectPath("/org/bluez/hci0/dev_AA/service1/char1")
)

// privateBus starts a bus of its own and returns its address.
func privateBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command(daemon, "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(line)
}

// fakeBlueZ is org.bluez with one scale.
type fakeBlueZ struct {
	t    *testing.T
	conn *dbus.Conn

	mu      sync.Mutex
	calls   []string
	agent   dbus.ObjectPath
	written []byte
	refusal *dbus.Error // what the agent said about another device
}

func (f *fakeBlueZ) call(name string) *dbus.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	return nil
}

func (f *fakeBlueZ) GetManagedObjects() (map[dbus.ObjectPath]map[string]map[string]dbus.Variant, *dbus.Error) {
	v := dbus.MakeVariant
	pair := scale.WPPServices()[0]
	return map[dbus.ObjectPath]map[string]map[string]dbus.Variant{
		hciPath: {"org.bluez.Adapter1": {"Powered": v(true)}},
		devPath: {"org.bluez.Device1": {"Address": v("AA:BB"), "Adapter": v(hciPath), "Name": v("Body Smart"), "RSSI": v(int16(-40)),
			"UUIDs": v([]string{pair.Service}), "Connected": v(true), "Paired": v(false), "ServicesResolved": v(true), "PreferredBearer": v("last-used")}},
		svcPath:  {"org.bluez.GattService1": {"Device": v(devPath), "UUID": v(pair.Service)}},
		charPath: {"org.bluez.GattCharacteristic1": {"Service": v(svcPath), "UUID": v(pair.Characteristic)}},
	}, nil
}

func start(t *testing.T, address string) *fakeBlueZ {
	t.Helper()
	conn, err := dbus.Connect(address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	f := &fakeBlueZ{t: t, conn: conn}
	export := func(table map[string]any, path dbus.ObjectPath, iface string) {
		if err := conn.ExportMethodTable(table, path, iface); err != nil {
			t.Fatal(err)
		}
	}
	export(map[string]any{"GetManagedObjects": f.GetManagedObjects}, "/", "org.freedesktop.DBus.ObjectManager")
	plain := func(name string) func() *dbus.Error { return func() *dbus.Error { return f.call(name) } }
	export(map[string]any{
		"SetDiscoveryFilter": func(filter map[string]dbus.Variant) *dbus.Error {
			return f.call("filter " + filter["Transport"].Value().(string))
		},
		"StartDiscovery": plain("StartDiscovery"),
		"StopDiscovery":  plain("StopDiscovery"),
	}, hciPath, "org.bluez.Adapter1")
	export(map[string]any{"Introspect": func() (string, *dbus.Error) {
		return `<node><interface name="org.bluez.Adapter1"><method name="ConnectDevice"/></interface></node>`, nil
	}}, hciPath, "org.freedesktop.DBus.Introspectable")
	export(map[string]any{
		"RegisterAgent": func(path dbus.ObjectPath, capability string) *dbus.Error {
			f.mu.Lock()
			f.agent = path
			f.mu.Unlock()
			return f.call("RegisterAgent " + capability)
		},
		"UnregisterAgent": func(dbus.ObjectPath) *dbus.Error { return f.call("UnregisterAgent") },
	}, "/org/bluez", "org.bluez.AgentManager1")
	export(map[string]any{"Set": func(iface, name string, value dbus.Variant) *dbus.Error {
		return f.call("Set " + name + " " + value.Value().(string))
	}}, devPath, "org.freedesktop.DBus.Properties")
	export(map[string]any{
		"Connect":    plain("Connect"),
		"Disconnect": plain("Disconnect"),
		// Pair asks the caller's agent, as BlueZ does.
		"Pair": func(sender dbus.Sender) *dbus.Error {
			f.mu.Lock()
			agent := f.agent
			f.mu.Unlock()
			object := f.conn.Object(string(sender), agent)
			if err := object.Call("org.bluez.Agent1.RequestAuthorization", 0, devPath).Err; err != nil {
				return dbus.MakeFailedError(err)
			}
			for _, method := range []string{"RequestPinCode", "RequestPasskey"} {
				if err := object.Call("org.bluez.Agent1."+method, 0, devPath).Err; err == nil {
					return dbus.MakeFailedError(errors.New(method + " was accepted"))
				}
			}
			var refused dbus.Error
			err := object.Call("org.bluez.Agent1.AuthorizeService", 0, dbus.ObjectPath("/other"), "x").Err
			if !errors.As(err, &refused) {
				return dbus.MakeFailedError(errors.New("another device was authorised"))
			}
			_ = object.Call("org.bluez.Agent1.RequestConfirmation", 0, devPath, uint32(1))
			_ = object.Call("org.bluez.Agent1.Cancel", 0)
			_ = object.Call("org.bluez.Agent1.Release", 0)
			f.mu.Lock()
			f.refusal = &refused
			f.mu.Unlock()
			return f.call("Pair")
		},
	}, devPath, "org.bluez.Device1")
	export(map[string]any{
		"AcquireNotify": func(map[string]dbus.Variant) (dbus.UnixFD, uint16, *dbus.Error) {
			var fds [2]int
			if err := syscall.Pipe(fds[:]); err != nil {
				return 0, 0, dbus.MakeFailedError(err)
			}
			t.Cleanup(func() { _ = syscall.Close(fds[0]); _ = syscall.Close(fds[1]) })
			return dbus.UnixFD(fds[0]), 185, f.call("AcquireNotify")
		},
		"StartNotify": plain("StartNotify"),
		"StopNotify":  plain("StopNotify"),
		"WriteValue": func(data []byte, options map[string]dbus.Variant) *dbus.Error {
			f.mu.Lock()
			f.written = data
			f.mu.Unlock()
			return f.call("WriteValue " + options["type"].Value().(string))
		},
	}, charPath, "org.bluez.GattCharacteristic1")
	if reply, err := conn.RequestName("org.bluez", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatal(reply, err)
	}
	return f
}

func (f *fakeBlueZ) changed(path dbus.ObjectPath, iface, name string, value any) {
	err := f.conn.Emit(path, "org.freedesktop.DBus.Properties.PropertiesChanged", iface,
		map[string]dbus.Variant{name: dbus.MakeVariant(value)}, []string{})
	if err != nil {
		f.t.Fatal(err)
	}
}

func TestBlueZOverARealBus(t *testing.T) {
	address := privateBus(t)
	fake := start(t, address)
	connect := func(ctx context.Context) (bridgeble.Bus, error) {
		return openBus(ctx, func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.Connect(address, opts...) })
	}
	backend := &bridgeble.BlueZ{Open: connect}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	scanning, stop := context.WithCancel(ctx)
	var found []scale.Candidate
	if err := backend.Scan(scanning, func(c scale.Candidate) { found = append(found, c); stop() }); err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].DeviceID != "AA:BB" || *found[0].RSSI != -40 {
		t.Fatalf("found %+v", found)
	}
	received, lost := make(chan byte, 100), make(chan struct{}, 2)
	link, err := backend.Connect(ctx, "AA:BB", func(d []byte) { received <- d[0] }, func() { lost <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	if link.MaxWrite() != 182 {
		t.Fatalf("max write %d", link.MaxWrite())
	}
	// Notifications keep their order.
	for i := range byte(50) {
		fake.changed(charPath, "org.bluez.GattCharacteristic1", "Value", []byte{i})
	}
	for i := range byte(50) {
		select {
		case got := <-received:
			if got != i {
				t.Fatalf("notification %d came as number %d", got, i)
			}
		case <-ctx.Done():
			t.Fatal("no notification")
		}
	}
	if err := link.Write(ctx, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	fake.changed(devPath, "org.bluez.Device1", "Connected", false)
	select {
	case <-lost:
	case <-ctx.Done():
		t.Fatal("the lost link was not seen")
	}
	if err := link.Close(); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	want := []string{"filter le", "StartDiscovery", "StopDiscovery", "Set PreferredBearer le", "RegisterAgent NoInputNoOutput",
		"Pair", "UnregisterAgent", "AcquireNotify", "StartNotify", "WriteValue request", "StopNotify", "Disconnect"}
	if !slices.Equal(fake.calls, want) || !slices.Equal(fake.written, []byte{1, 2, 3}) {
		t.Fatalf("calls %v, written %v", fake.calls, fake.written)
	}
	if fake.refusal.Name != "org.bluez.Error.Rejected" {
		t.Fatalf("refusal %v", fake.refusal)
	}
}

func TestOnlyTheOwnerOfBlueZIsBelieved(t *testing.T) {
	address := privateBus(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// BlueZ is not there yet.
	b, err := openBus(ctx, func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.Connect(address, opts...) })
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	got := make(chan string, 100)
	stop, err := b.Watch(ctx, bridgeble.ObjectPath(devPath), func(iface string, _ map[string]any) { got <- iface })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	peer := func() *dbus.Conn {
		conn, err := dbus.Connect(address)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	// send addresses the signal to us, which no match rule holds back.
	send := func(from *dbus.Conn, path dbus.ObjectPath, iface, member string, body ...any) {
		message := &dbus.Message{Type: dbus.TypeSignal, Body: body, Headers: map[dbus.HeaderField]dbus.Variant{
			dbus.FieldPath: dbus.MakeVariant(path), dbus.FieldInterface: dbus.MakeVariant(iface),
			dbus.FieldMember: dbus.MakeVariant(member), dbus.FieldDestination: dbus.MakeVariant(b.conn.Names()[0]),
			dbus.FieldSignature: dbus.MakeVariant(dbus.SignatureOf(body...)),
		}}
		if call := from.Send(message, nil); call != nil && call.Err != nil {
			t.Fatal(call.Err)
		}
		// A round trip: the daemon has the signal.
		if err := from.BusObject().Call("org.freedesktop.DBus.Peer.Ping", 0).Err; err != nil {
			t.Fatal(err)
		}
	}
	changed := func(from *dbus.Conn, what string) {
		send(from, devPath, properties, "PropertiesChanged", what, map[string]dbus.Variant{}, []string{})
	}
	own := func(conn *dbus.Conn) {
		if reply, err := conn.RequestName(bluez, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatal(reply, err)
		}
	}
	next := func(want string) {
		t.Helper()
		select {
		case iface := <-got:
			if iface != want {
				t.Fatalf("got %q, want %q", iface, want)
			}
		case <-ctx.Done():
			t.Fatalf("never got %q", want)
		}
	}
	first, second, other := peer(), peer(), peer()
	changed(other, "nobody owns it")
	own(first)
	changed(other, "a stranger")
	// Nobody but the daemon says who the owner is.
	send(other, "/org/freedesktop/DBus", daemon, "NameOwnerChanged", bluez, first.Names()[0], other.Names()[0])
	changed(other, "a stranger who says it is the owner")
	changed(first, "first")
	next("first")
	if _, err := first.ReleaseName(bluez); err != nil {
		t.Fatal(err)
	}
	own(second)
	changed(first, "the old owner")
	changed(second, "second")
	next("second")

	// The owner that is there when the bus is opened.
	later, err := openBus(ctx, func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.Connect(address, opts...) })
	if err != nil {
		t.Fatal(err)
	}
	defer later.Close()
	if later.ownerName() != second.Names()[0] {
		t.Fatalf("owner %q", later.ownerName())
	}
}

func TestOnlyBlueZMayCallThePairingAgent(t *testing.T) {
	address := privateBus(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	peer := func() *dbus.Conn {
		conn, err := dbus.Connect(address)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	owner, stranger := peer(), peer()
	if reply, err := owner.RequestName(bluez, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatal(reply, err)
	}
	b, err := openBus(ctx, func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.Connect(address, opts...) })
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var asked atomic.Int32
	if err := b.ExportAgent("/agent", func(string, bridgeble.ObjectPath) error { asked.Add(1); return nil }); err != nil {
		t.Fatal(err)
	}
	device := dbus.ObjectPath(devPath)
	calls := map[string][]any{
		"Release": nil, "Cancel": nil, "RequestAuthorization": {device}, "AuthorizeService": {device, "x"},
		"RequestConfirmation": {device, uint32(1)}, "RequestPinCode": {device}, "RequestPasskey": {device},
	}
	for method, args := range calls {
		call := func(from *dbus.Conn) error {
			return from.Object(b.conn.Names()[0], "/agent").CallWithContext(ctx, "org.bluez.Agent1."+method, 0, args...).Err
		}
		var refused dbus.Error
		before := asked.Load()
		if err := call(stranger); !errors.As(err, &refused) || refused.Name != "org.bluez.Error.Rejected" || asked.Load() != before {
			t.Errorf("%s of a stranger: %v, policy asked %d times", method, err, asked.Load()-before)
		}
		if err := call(owner); err != nil || asked.Load() != before+1 {
			t.Errorf("%s of BlueZ: %v", method, err)
		}
	}
}

func TestTheBusReportsErrors(t *testing.T) {
	address := privateBus(t)
	start(t, address)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := openBus(ctx, func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.Connect(address, opts...) })
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var reply *bridgeble.BusError
	if err := b.Call(ctx, "/nowhere", "org.bluez.Device1", "Pair"); !errors.As(err, &reply) || reply.Name == "" {
		t.Fatalf("got %v", err)
	}
	if has, err := b.HasMethod(ctx, bridgeble.ObjectPath(hciPath), "org.bluez.Adapter1", "ConnectDevice"); err != nil || !has {
		t.Fatal(has, err)
	}
	if has, err := b.HasMethod(ctx, bridgeble.ObjectPath(hciPath), "org.bluez.Adapter1", "Nothing"); err != nil || has {
		t.Fatal(has, err)
	}
	if _, err := b.AcquireNotify(ctx, "/nowhere"); err == nil {
		t.Fatal("no error")
	}
	// A system without BlueZ.
	empty := privateBus(t)
	without, err := openBus(ctx, func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.Connect(empty, opts...) })
	if err != nil {
		t.Fatal(err)
	}
	defer without.Close()
	if _, err := without.Objects(ctx); !errors.As(err, &reply) {
		t.Fatalf("got %v", err)
	}
	if _, err := without.HasMethod(ctx, "/", "x", "y"); err == nil {
		t.Fatal("no error")
	}
	ended, end := context.WithCancel(ctx)
	end()
	if _, err := openBus(ended, func(...dbus.ConnOption) (*dbus.Conn, error) {
		time.Sleep(50 * time.Millisecond)
		return nil, os.ErrClosed
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if _, err := openBus(ctx, func(...dbus.ConnOption) (*dbus.Conn, error) { return nil, os.ErrClosed }); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("got %v", err)
	}
}

func TestClassicModelsAreRefused(t *testing.T) {
	backend := Factory(func(string, ...any) {})
	for _, model := range []string{"WBS02", "WBS03"} {
		b := backend(model)
		if err := b.Scan(context.Background(), nil); err != errClassic {
			t.Errorf("%s: %v", model, err)
		}
		if _, err := b.Connect(context.Background(), "x", nil, nil); err != errClassic {
			t.Errorf("%s: %v", model, err)
		}
	}
	if _, ok := backend("WBS06").(*bridgeble.BlueZ); !ok || !slices.Equal(Names(), []string{"BlueZ GATT"}) {
		t.Fatal("the LE backend")
	}
}
