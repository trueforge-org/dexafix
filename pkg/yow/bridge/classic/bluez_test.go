package bridgeclassic

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
)

const (
	hci     = bridgeble.ObjectPath("/org/bluez/hci0")
	scaleAt = hci + "/dev_1"
	newAt   = hci + "/dev_2"
)

// fakeBus is BlueZ: a step (a method, "Objects", "Subscribe", "ExportAgent" or "ExportProfile")
// fails or does something as the test says.
type fakeBus struct {
	mu      sync.Mutex
	objects bridgeble.Objects
	fail    map[string]error
	on      map[string]func()
	calls   []string
	emit    func(Signal)
	policy  func(string, bridgeble.ObjectPath) error
	profile Profile
	done    chan struct{}
	closed  int
}

func newBus() *fakeBus {
	return &fakeBus{fail: map[string]error{}, on: map[string]func(){}, done: make(chan struct{}), objects: bridgeble.Objects{
		hci:     {ifAdapter: {"Powered": true}},
		scaleAt: {ifDevice: {"Address": "A1", "Name": "WS-30", "Paired": true, "RSSI": int16(-90)}},
		// Of another adapter, and without an address.
		"/org/bluez/hci1/dev_3": {ifDevice: {"Address": "A3"}},
		hci + "/dev_4":          {ifDevice: {"Alias": "nobody"}},
	}}
}

func (f *fakeBus) step(name string) error {
	f.mu.Lock()
	f.calls = append(f.calls, name)
	do, err := f.on[name], f.fail[name]
	f.mu.Unlock()
	if do != nil {
		do()
	}
	return err
}

func (f *fakeBus) Objects(context.Context) (bridgeble.Objects, error) {
	return f.objects, f.step("Objects")
}

func (f *fakeBus) Call(_ context.Context, _ bridgeble.ObjectPath, _, method string, _ ...any) error {
	return f.step(method)
}

func (f *fakeBus) Subscribe(_ context.Context, changed func(Signal)) error {
	f.emit = changed
	return f.step("Subscribe")
}

func (f *fakeBus) ExportAgent(_ bridgeble.ObjectPath, policy func(string, bridgeble.ObjectPath) error) error {
	f.policy = policy
	return f.step("ExportAgent")
}

func (f *fakeBus) ExportProfile(_ bridgeble.ObjectPath, p Profile) error {
	f.profile = p
	return f.step("ExportProfile")
}

func (f *fakeBus) Done() <-chan struct{} { return f.done }

func (f *fakeBus) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	return nil
}

// fakeStream is a socket: Read waits until it is closed or has something to say.
type fakeStream struct {
	in       chan []byte
	closed   chan struct{}
	once     sync.Once
	closeErr error
	wrote    []byte
	reading  chan struct{} // told when a Read waits
}

func newStream() *fakeStream {
	return &fakeStream{in: make(chan []byte, 1), closed: make(chan struct{}), reading: make(chan struct{}, 10)}
}

func (f *fakeStream) Read(p []byte) (int, error) {
	f.reading <- struct{}{}
	select {
	case b := <-f.in:
		return copy(p, b), nil
	case <-f.closed:
		return 0, errors.New("file already closed")
	}
}

func (f *fakeStream) Write(p []byte) (int, error) {
	f.wrote = append(f.wrote, p...)
	return len(p), nil
}

func (f *fakeStream) Close() error {
	f.once.Do(func() { close(f.closed) })
	return f.closeErr
}

func isClosed(f *fakeStream) bool {
	select {
	case <-f.closed:
		return true
	default:
		return false
	}
}

func radioOn(bus *fakeBus, log *logged) *BlueZ {
	return &BlueZ{
		Dial:    func(context.Context) (Bus, error) { return bus, nil },
		Timings: &BlueZTimings{Short: time.Second, Stop: time.Second, Connect: time.Second, Stream: 50 * time.Millisecond},
		Logf:    log.logf,
	}
}

func signal(member string, path bridgeble.ObjectPath, props map[string]any, gone ...string) Signal {
	return Signal{Member: member, Path: path, Interfaces: map[string]map[string]any{ifDevice: props}, Invalidated: gone}
}

func TestBlueZScansTheDevicesOfItsAdapter(t *testing.T) {
	bus, log := newBus(), &logged{}
	// Signals that come while the objects are read are replayed: they are not of an inquiry.
	bus.on["Objects"] = func() {
		bus.emit(signal(PropertiesChanged, scaleAt, map[string]any{"RSSI": int16(-80), "Connected": true}))
	}
	bus.on["StartDiscovery"] = func() {
		bus.emit(signal(InterfacesAdded, newAt, map[string]any{"Address": "A2", "Alias": "A-2"}))
		bus.emit(signal(InterfacesAdded, "/org/bluez/hci1/dev_9", map[string]any{"Address": "A9"}))
		bus.emit(signal(PropertiesChanged, hci+"/unknown", map[string]any{"RSSI": int16(-1)}))
		bus.emit(Signal{Member: PropertiesChanged, Path: newAt, Interfaces: map[string]map[string]any{"org.bluez.Battery1": {}}})
		bus.emit(signal(PropertiesChanged, newAt, map[string]any{"RSSI": int16(-40), "Name": "WS-50"}))
		bus.emit(signal(PropertiesChanged, newAt, map[string]any{}, "Name"))
		bus.emit(signal(InterfacesRemoved, newAt, nil))
		bus.emit(signal(PropertiesChanged, newAt, map[string]any{"RSSI": int16(-10)}))
		bus.emit(signal(PropertiesChanged, scaleAt, map[string]any{"Connected": false}))
	}
	bus.fail["StopDiscovery"] = errors.New("switched off")
	radio := radioOn(bus, log)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got []string
	err := radio.Scan(ctx, func(d Device) {
		strength := 0
		if d.RSSI != nil {
			strength = *d.RSSI
		}
		got = append(got, strings.TrimSpace(strings.Join([]string{d.Address, d.Name,
			map[bool]string{true: "seen"}[d.Seen], map[bool]string{true: "paired"}[d.Paired],
			map[bool]string{true: "connected"}[d.Connected], map[bool]string{true: "strong"}[strength == -40]}, " ")))
		// The last signal of the list ends the scan.
		if d.Address == "A1" && d.Seen == false && !d.Connected && len(got) > 2 {
			cancel()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range got {
		got[i] = strings.Join(strings.Fields(got[i]), " ")
	}
	want := []string{"A1 WS-30 paired connected", "A1 WS-30 paired connected", "A2 A-2 seen",
		"A2 WS-50 seen strong", "A2 A-2 seen strong", "A1 WS-30 paired"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
	if want := []string{"Subscribe", "Objects", "SetDiscoveryFilter", "StartDiscovery", "StopDiscovery"}; !slices.Equal(bus.calls, want) || bus.closed != 1 {
		t.Fatalf("calls %v, closed %d", bus.calls, bus.closed)
	}
	if !log.has("Stopping Classic discovery failed") {
		t.Error("not logged")
	}
}

func TestBlueZScanFailures(t *testing.T) {
	broken := errors.New("broken")
	for _, step := range []string{"Subscribe", "Objects", "SetDiscoveryFilter", "StartDiscovery"} {
		bus := newBus()
		bus.fail[step] = broken
		if err := radioOn(bus, &logged{}).Scan(context.Background(), func(Device) {}); !errors.Is(err, broken) || bus.closed != 1 {
			t.Errorf("%s: %v", step, err)
		}
		// What fails because the scan ended is no failure.
		bus = newBus()
		bus.fail[step] = broken
		ctx, cancel := context.WithCancel(context.Background())
		bus.on[step] = cancel
		if err := radioOn(bus, &logged{}).Scan(ctx, func(Device) {}); err != nil {
			t.Errorf("%s of an ended scan: %v", step, err)
		}
	}
	t.Run("no bus", func(t *testing.T) {
		radio := &BlueZ{Dial: func(context.Context) (Bus, error) { return nil, broken }}
		if err := radio.Scan(context.Background(), nil); !errors.Is(err, broken) {
			t.Error(err)
		}
	})
	t.Run("no adapter", func(t *testing.T) {
		bus := newBus()
		delete(bus.objects, hci)
		if err := radioOn(bus, &logged{}).Scan(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "adapter") {
			t.Error(err)
		}
	})
	t.Run("the bus ends", func(t *testing.T) {
		bus := newBus()
		bus.on["StartDiscovery"] = func() { close(bus.done) }
		err := radioOn(bus, &logged{}).Scan(context.Background(), func(Device) {})
		if err == nil || !strings.Contains(err.Error(), "system bus ended") {
			t.Error(err)
		}
	})
}

// scanned is a radio that has scanned the scale of its bus, and then talks to next.
func scanned(t *testing.T, next *fakeBus) *BlueZ {
	t.Helper()
	radio := radioOn(newBus(), &logged{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := radio.Scan(ctx, func(Device) { cancel() }); err != nil {
		t.Fatal(err)
	}
	radio.Dial = func(context.Context) (Bus, error) { return next, nil }
	return radio
}

// hands makes ConnectProfile pass the socket, as BlueZ does.
func hands(bus *fakeBus, stream *fakeStream) {
	bus.on["ConnectProfile"] = func() { _ = bus.profile.NewConnection(scaleAt, stream) }
}

func TestBlueZOpensTheSerialProfile(t *testing.T) {
	bus, stream := newBus(), newStream()
	other, second := newStream(), newStream()
	var refusals []error
	bus.on["ConnectProfile"] = func() {
		refusals = append(refusals, bus.profile.NewConnection(newAt, other),
			bus.profile.NewConnection(scaleAt, stream), bus.profile.NewConnection(scaleAt, second))
	}
	conn, err := scanned(t, bus).Open(context.Background(), "A1")
	if err != nil {
		t.Fatal(err)
	}
	if refusals[0] == nil || refusals[1] != nil || refusals[2] == nil || !isClosed(other) || !isClosed(second) || isClosed(stream) {
		t.Fatalf("refusals %v", refusals)
	}
	want := []string{"ExportProfile", "ExportAgent", "RegisterAgent", "RegisterProfile", "ConnectProfile"}
	if !slices.Equal(bus.calls, want) || conn.MaxWrite() != 516 {
		t.Fatalf("calls %v", bus.calls)
	}
	stream.in <- []byte{1, 2}
	p := make([]byte, 8)
	if n, err := conn.Read(p); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if _, err := conn.Write([]byte{3}); err != nil || !slices.Equal(stream.wrote, []byte{3}) {
		t.Fatal(err)
	}
	// Another device's disconnection is not ours.
	bus.profile.RequestDisconnection(newAt)
	if isClosed(stream) {
		t.Fatal("closed")
	}
	<-stream.reading // of the first Read
	read := make(chan error, 1)
	go func() { _, err := conn.Read(p); read <- err }()
	<-stream.reading
	bus.profile.RequestDisconnection(scaleAt)
	if err := <-read; err != io.EOF {
		t.Fatalf("read %v", err)
	}
	if _, err := conn.Read(p); err != io.EOF {
		t.Fatalf("read %v", err)
	}
	if _, err := conn.Write(p); err != errClosed {
		t.Fatalf("write %v", err)
	}
	if err := conn.Close(); err != nil || bus.closed != 1 {
		t.Fatal(err, bus.closed)
	}
}

func TestBlueZEndsTheChannel(t *testing.T) {
	for name, end := range map[string]func(*fakeBus, Conn){
		"released":      func(b *fakeBus, _ Conn) { b.profile.Release() },
		"the bus ended": func(b *fakeBus, _ Conn) { close(b.done) },
		"closed":        func(_ *fakeBus, c Conn) { _ = c.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			bus, stream := newBus(), newStream()
			stream.closeErr = errors.New("stuck")
			hands(bus, stream)
			radio := scanned(t, bus)
			log := &logged{}
			radio.Logf = log.logf
			conn, err := radio.Open(context.Background(), "A1")
			if err != nil {
				t.Fatal(err)
			}
			end(bus, conn)
			select {
			case <-stream.closed:
			case <-time.After(5 * time.Second):
				t.Fatal("the socket stays open")
			}
		})
	}
}

func TestBlueZOpenFailures(t *testing.T) {
	broken := errors.New("broken")
	open := func(t *testing.T, bus *fakeBus) error {
		t.Helper()
		_, err := scanned(t, bus).Open(context.Background(), "A1")
		if err == nil || bus.closed != 1 {
			t.Fatalf("error %v, closed %d", err, bus.closed)
		}
		return err
	}
	for _, step := range []string{"ExportProfile", "ExportAgent", "RegisterAgent", "RegisterProfile", "ConnectProfile"} {
		t.Run(step, func(t *testing.T) {
			bus := newBus()
			bus.fail[step] = broken
			if err := open(t, bus); !errors.Is(err, broken) {
				t.Error(err)
			}
		})
	}
	t.Run("a PIN is asked for", func(t *testing.T) {
		bus := newBus()
		bus.fail["ConnectProfile"] = broken
		bus.on["ConnectProfile"] = func() {
			_ = bus.policy("RequestPinCode", newAt) // another device's question is not ours to report
			_ = bus.policy("RequestPinCode", scaleAt)
		}
		if err := open(t, bus); err.Error() != "Pair in Linux Bluetooth settings first" {
			t.Error(err)
		}
	})
	t.Run("no socket", func(t *testing.T) {
		if err := open(t, newBus()); !errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
	})
	t.Run("released before the socket", func(t *testing.T) {
		bus, late := newBus(), newStream()
		bus.on["ConnectProfile"] = func() {
			bus.profile.Release()
			if bus.profile.NewConnection(scaleAt, late) == nil {
				t.Error("a socket was taken afterwards")
			}
		}
		if err := open(t, bus); !strings.Contains(err.Error(), "closed while connecting") || !isClosed(late) {
			t.Error(err)
		}
	})
	t.Run("no bus", func(t *testing.T) {
		radio := scanned(t, newBus())
		radio.Dial = func(context.Context) (Bus, error) { return nil, broken }
		if _, err := radio.Open(context.Background(), "A1"); !errors.Is(err, broken) {
			t.Error(err)
		}
	})
	t.Run("not scanned", func(t *testing.T) {
		if _, err := scanned(t, newBus()).Open(context.Background(), "A9"); err != errScanAgain {
			t.Error(err)
		}
	})
}

func TestDefaultBlueZTimings(t *testing.T) {
	if got := (&BlueZ{}).timings(); got != DefaultBlueZTimings() || got.Connect != 35*time.Second {
		t.Fatal(got)
	}
	(&BlueZ{}).logf("nobody listens")
}
