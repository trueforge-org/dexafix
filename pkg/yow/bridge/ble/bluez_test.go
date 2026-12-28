package bridgeble

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

const (
	hci     = ObjectPath("/org/bluez/hci0")
	dev     = ObjectPath("/org/bluez/hci0/dev_AA")
	svcPath = ObjectPath("/org/bluez/hci0/dev_AA/service1")
	chPath  = ObjectPath("/org/bluez/hci0/dev_AA/service1/char1")
	address = "AA:BB:CC:DD:EE:FF"
)

// fakeBus is a BlueZ in memory. fail makes the named call fail: a method, or "Objects",
// "HasMethod", "AcquireNotify", "Watch", "Export".
type fakeBus struct {
	mu       sync.Mutex
	objects  Objects
	calls    []string
	args     map[string][]any
	fail     map[string]error
	failAt   map[string]int // the call of that name that fails; 0: every one
	seen     map[string]int
	hasNot   bool
	mtu      int
	watches  map[ObjectPath]func(string, map[string]any)
	stopped  int
	closed   int
	policy   func(string, ObjectPath) error
	onObject func(n int, b *fakeBus)
}

func world() *fakeBus {
	return &fakeBus{
		mtu: 247, args: map[string][]any{}, fail: map[string]error{}, failAt: map[string]int{}, seen: map[string]int{},
		watches: map[ObjectPath]func(string, map[string]any){},
		objects: Objects{
			hci: {ifAdapter: {"Powered": true}},
			dev: {ifDevice: {"Address": address, "Adapter": hci, "Name": "Body Smart", "RSSI": int16(-50),
				"UUIDs": []string{wbs06.Service}, "Connected": false, "Paired": false, "ServicesResolved": true}},
			svcPath:                        {ifService: {"Device": dev, "UUID": strings.ToUpper(wbs06.Service)}},
			chPath:                         {ifChar: {"Service": svcPath, "UUID": wbs06.Characteristic}},
			"/org/bluez/hci0/dev_AA/other": {ifService: {"Device": dev, "UUID": "0000180a-0000-1000-8000-00805f9b34fb"}},
		},
	}
}

func (f *fakeBus) err(name string) error {
	f.seen[name]++
	if at := f.failAt[name]; at != 0 && at != f.seen[name] {
		return nil
	}
	return f.fail[name]
}

func (f *fakeBus) Objects(context.Context) (Objects, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	err := f.err("Objects")
	if f.onObject != nil {
		f.onObject(f.seen["Objects"], f)
	}
	return f.objects, err
}

func (f *fakeBus) Call(_ context.Context, path ObjectPath, iface, method string, args ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, method)
	f.args[method] = args
	err := f.err(method)
	if err == nil && (method == "Connect" || method == "ConnectDevice") {
		f.device()["Connected"] = true
	}
	return err
}

func (f *fakeBus) HasMethod(context.Context, ObjectPath, string, string) (bool, error) {
	return !f.hasNot, f.err("HasMethod")
}

func (f *fakeBus) AcquireNotify(context.Context, ObjectPath) (int, error) {
	return f.mtu, f.err("AcquireNotify")
}

func (f *fakeBus) Watch(_ context.Context, path ObjectPath, changed func(string, map[string]any)) (func(), error) {
	if err := f.err("Watch"); err != nil {
		return nil, err
	}
	f.watches[path] = changed
	return func() { f.stopped++ }, nil
}

func (f *fakeBus) ExportAgent(_ ObjectPath, policy func(string, ObjectPath) error) error {
	f.policy = policy
	return f.err("Export")
}

func (f *fakeBus) Close() error { f.closed++; return nil }

func (f *fakeBus) device() map[string]any { return f.objects[dev][ifDevice] }

// bluez returns a backend on the bus that has scanned it.
func bluez(t *testing.T, bus *fakeBus) *BlueZ {
	t.Helper()
	b := &BlueZ{Open: func(context.Context) (Bus, error) { return bus, nil }, Timings: fast(), Logf: (&logged{}).logf}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := b.Scan(ctx, func(scale.Candidate) { cancel() }); err != nil {
		t.Fatal(err)
	}
	bus.calls, bus.closed = nil, 0
	clear(bus.seen)
	return b
}

func dial(b *BlueZ, lost func()) (scale.Transport, error) {
	if lost == nil {
		lost = func() {}
	}
	return b.Connect(context.Background(), address, func([]byte) {}, lost)
}

func TestBlueZScanFiltersOnLEAndStopsDiscovery(t *testing.T) {
	bus := world()
	bus.objects["/org/bluez/hci0/dev_TV"] = map[string]map[string]any{ifDevice: {"Address": "11", "Adapter": hci, "Name": "TV", "RSSI": int16(-1)}}
	bus.objects["/org/bluez/hci0/dev_cached"] = map[string]map[string]any{ifDevice: {"Address": "22", "Adapter": hci, "Name": "Body+"}}
	bus.objects["/org/bluez/hci1/dev_other"] = map[string]map[string]any{ifDevice: {"Address": "33", "Adapter": ObjectPath("/org/bluez/hci1"), "Name": "Body+", "RSSI": int16(-1)}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bus.onObject = func(n int, f *fakeBus) {
		if n == 3 {
			f.device()["Name"] = "Body+"
		}
		if n == 5 {
			cancel()
		}
	}
	b := &BlueZ{Open: func(context.Context) (Bus, error) { return bus, nil }, Timings: fast()}
	var got []scale.Candidate
	if err := b.Scan(ctx, func(c scale.Candidate) { got = append(got, c) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].DeviceID != address || got[1].Name != "Body+" || *got[0].RSSI != -50 {
		t.Fatalf("candidates %+v", got)
	}
	filter := bus.args["SetDiscoveryFilter"][0].(map[string]Variant)
	if filter["Transport"].Value != "le" || !slices.Equal(bus.calls, []string{"SetDiscoveryFilter", "StartDiscovery", "StopDiscovery"}) || bus.closed != 1 {
		t.Fatalf("calls %v, filter %v, closed %d", bus.calls, filter, bus.closed)
	}
}

func TestBlueZScanFailures(t *testing.T) {
	boom := errors.New("boom")
	for name, change := range map[string]func(*fakeBus){
		"no objects":       func(f *fakeBus) { f.fail["Objects"] = boom },
		"no filter":        func(f *fakeBus) { f.fail["SetDiscoveryFilter"] = boom },
		"no discovery":     func(f *fakeBus) { f.fail["StartDiscovery"] = boom },
		"the daemon stops": func(f *fakeBus) { f.fail["Objects"], f.failAt["Objects"] = boom, 2 },
		"no adapter":       func(f *fakeBus) { f.objects[hci][ifAdapter]["Powered"] = false },
	} {
		t.Run(name, func(t *testing.T) {
			bus := world()
			change(bus)
			b := &BlueZ{Open: func(context.Context) (Bus, error) { return bus, nil }, Timings: fast()}
			if err := b.Scan(context.Background(), func(scale.Candidate) {}); err == nil {
				t.Fatal("no error")
			}
			if bus.closed != 1 {
				t.Fatalf("closed %d times", bus.closed)
			}
		})
	}
	b := &BlueZ{Open: func(context.Context) (Bus, error) { return nil, boom }}
	if err := b.Scan(context.Background(), nil); !errors.Is(err, boom) {
		t.Fatalf("no bus: %v", err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if err := b.Scan(ended, nil); err != nil {
		t.Fatalf("a failure after the end: %v", err)
	}
}

func TestBlueZConnectPairsForTheChosenScaleOnly(t *testing.T) {
	bus := world()
	bus.hasNotBearer()
	b := bluez(t, bus)
	var got []byte
	lost := 0
	link, err := b.Connect(context.Background(), address, func(d []byte) { got = d }, func() { lost++ })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Set", "Connect", "RegisterAgent", "Pair", "UnregisterAgent", "StartNotify"}
	if !slices.Equal(bus.calls, want) {
		t.Fatalf("calls %v", bus.calls)
	}
	if bus.args["RegisterAgent"][1] != "NoInputNoOutput" || link.MaxWrite() != 244 || link.Info() != wbs06.Info() {
		t.Fatalf("agent %v, max write %d", bus.args["RegisterAgent"], link.MaxWrite())
	}
	if bus.policy("RequestAuthorization", dev) != nil || bus.policy("RequestAuthorization", "/other") == nil {
		t.Fatal("the agent's policy")
	}
	bus.watches[chPath](ifChar, map[string]any{"Value": []byte{7}})
	bus.watches[chPath](ifChar, map[string]any{"Notifying": true})
	if !slices.Equal(got, []byte{7}) {
		t.Fatalf("received %v", got)
	}
	if err := link.Write(context.Background(), []byte{1}); err != nil {
		t.Fatal(err)
	}
	if bus.args["WriteValue"][1].(map[string]Variant)["type"].Value != "request" {
		t.Fatalf("a write without response: %v", bus.args["WriteValue"])
	}
	bus.fail["WriteValue"] = &BusError{Name: "org.freedesktop.DBus.Error.UnknownObject"}
	if err := link.Write(context.Background(), []byte{1}); err != errScaleGone {
		t.Fatalf("a write to a gone scale: %v", err)
	}
	bus.watches[dev](ifDevice, map[string]any{"Connected": true})
	bus.watches[dev](ifDevice, map[string]any{"Connected": false})
	if lost != 1 {
		t.Fatalf("lost %d", lost)
	}
	bus.calls = nil
	for range 2 {
		if err := link.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if lost != 1 || bus.stopped != 2 || bus.closed != 1 || !slices.Equal(bus.calls, []string{"StopNotify", "Disconnect"}) {
		t.Fatalf("lost %d, stopped %d, closed %d, calls %v", lost, bus.stopped, bus.closed, bus.calls)
	}
}

func TestBlueZLeavesAnExistingBondAlone(t *testing.T) {
	bus := world()
	bus.device()["Paired"], bus.device()["Connected"] = true, true
	b := bluez(t, bus)
	if _, err := dial(b, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(bus.calls, []string{"StartNotify"}) {
		t.Fatalf("calls %v", bus.calls)
	}
}

func TestBlueZForcesTheLEBearer(t *testing.T) {
	t.Run("with PreferredBearer", func(t *testing.T) {
		bus := world()
		bus.device()["PreferredBearer"] = "last-used"
		b := bluez(t, bus)
		if _, err := dial(b, nil); err != nil {
			t.Fatal(err)
		}
		if bus.calls[0] != "Set" || bus.args["Set"][2].(Variant).Value != "le" || slices.Contains(bus.calls, "RemoveDevice") {
			t.Fatalf("calls %v %v", bus.calls, bus.args["Set"])
		}
	})
	t.Run("with ConnectDevice for an unpaired discovery entry", func(t *testing.T) {
		bus := world()
		b := bluez(t, bus)
		if _, err := dial(b, nil); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(bus.calls[:2], []string{"RemoveDevice", "ConnectDevice"}) || slices.Contains(bus.calls, "Connect") {
			t.Fatalf("calls %v", bus.calls)
		}
		props := bus.args["ConnectDevice"][0].(map[string]Variant)
		if props["Address"].Value != address || props["AddressType"].Value != "public" {
			t.Fatalf("ConnectDevice %v", props)
		}
	})
	t.Run("never removes a device that got paired meanwhile", func(t *testing.T) {
		bus := world()
		b := bluez(t, bus)
		bus.onObject = func(n int, f *fakeBus) {
			if n == 2 {
				f.device()["Paired"] = true
			}
		}
		if _, err := dial(b, nil); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(bus.calls, "RemoveDevice") {
			t.Fatalf("calls %v", bus.calls)
		}
	})
}

func TestBlueZConnectFailures(t *testing.T) {
	boom := errors.New("boom")
	late := context.DeadlineExceeded
	for name, tc := range map[string]struct {
		change func(*fakeBus)
		want   string
		then   string // the last call but the clean-up
	}{
		"no objects":             {func(f *fakeBus) { f.fail["Objects"] = boom }, "boom", ""},
		"the scale is forgotten": {func(f *fakeBus) { delete(f.objects, dev) }, errScanAgain.Error(), ""},
		"no PreferredBearer":     {func(f *fakeBus) { f.device()["PreferredBearer"] = ""; f.fail["Set"] = boom }, "boom", ""},
		"no introspection":       {func(f *fakeBus) { f.fail["HasMethod"] = boom }, "boom", ""},
		"no experimental D-Bus":  {func(f *fakeBus) { f.hasNot = true }, "experimental", ""},
		"no second look":         {func(f *fakeBus) { f.fail["Objects"], f.failAt["Objects"] = boom, 2 }, "boom", ""},
		"the entry stays":        {func(f *fakeBus) { f.fail["RemoveDevice"] = boom }, "boom", ""},
		"ConnectDevice refused":  {func(f *fakeBus) { f.fail["ConnectDevice"] = boom }, "boom", ""},
		"ConnectDevice hangs":    {func(f *fakeBus) { f.fail["ConnectDevice"] = late }, "deadline", "Disconnect"},
		"Connect refused":        {func(f *fakeBus) { f.hasNotBearer(); f.fail["Connect"] = boom }, "boom", ""},
		"the link drops": {func(f *fakeBus) {
			f.hasNotBearer()
			f.fail["Connect"] = &BusError{Name: "org.bluez.Error.AlreadyConnected"}
		}, "Scale disconnected", ""},
		"no resolving":               {func(f *fakeBus) { f.hasNotBearer(); f.device()["ServicesResolved"] = false }, "deadline", ""},
		"objects fail while waiting": {func(f *fakeBus) { f.hasNotBearer(); f.fail["Objects"], f.failAt["Objects"] = boom, 3 }, "boom", ""},
		"no WPP":                     {func(f *fakeBus) { f.hasNotBearer(); delete(f.objects, chPath) }, "Classic pairing", ""},
		"no pairing look":            {func(f *fakeBus) { f.hasNotBearer(); f.fail["Objects"], f.failAt["Objects"] = boom, 4 }, "boom", ""},
		"gone before pairing": {func(f *fakeBus) {
			f.hasNotBearer()
			f.onObject = func(n int, f *fakeBus) {
				if n == 4 {
					delete(f.objects, dev)
				}
			}
		}, "before pairing", ""},
		"no agent":        {func(f *fakeBus) { f.hasNotBearer(); f.fail["Export"] = boom }, "boom", ""},
		"no registration": {func(f *fakeBus) { f.hasNotBearer(); f.fail["RegisterAgent"] = boom }, "boom", ""},
		"pairing refused": {func(f *fakeBus) {
			f.hasNotBearer()
			f.fail["Pair"] = &BusError{"org.bluez.Error.AuthenticationFailed", ""}
		}, "AuthenticationFailed", ""},
		"pairing hangs":    {func(f *fakeBus) { f.hasNotBearer(); f.fail["Pair"] = late }, "deadline", "CancelPairing"},
		"no MTU":           {func(f *fakeBus) { f.hasNotBearer(); f.fail["AcquireNotify"] = boom }, "boom", ""},
		"a wrong MTU":      {func(f *fakeBus) { f.hasNotBearer(); f.mtu = 5000 }, "invalid ATT MTU", ""},
		"no watch":         {func(f *fakeBus) { f.hasNotBearer(); f.fail["Watch"] = boom }, "boom", ""},
		"no second watch":  {func(f *fakeBus) { f.hasNotBearer(); f.fail["Watch"], f.failAt["Watch"] = boom, 2 }, "boom", ""},
		"no notifications": {func(f *fakeBus) { f.hasNotBearer(); f.fail["StartNotify"] = boom }, "Could not enable notifications: boom", ""},
	} {
		t.Run(name, func(t *testing.T) {
			bus := world()
			b := bluez(t, bus)
			tc.change(bus)
			_, err := dial(b, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
			if bus.closed != 1 {
				t.Fatalf("bus closed %d times", bus.closed)
			}
			if tc.then != "" && !slices.Contains(bus.calls, tc.then) {
				t.Fatalf("no %s in %v", tc.then, bus.calls)
			}
		})
	}
}

func TestBlueZLogsTheServicesOfAScaleWithoutAKnownPair(t *testing.T) {
	bus := world()
	b := bluez(t, bus)
	log := &logged{}
	b.Logf = log.logf
	bus.hasNotBearer()
	delete(bus.objects, chPath)
	listed := serviceUUIDs(bus.objects, dev)
	if _, err := dial(b, nil); err == nil || !strings.HasPrefix(err.Error(), errNoWPP) {
		t.Fatalf("got %v", err)
	}
	if len(listed) == 0 {
		t.Fatal("the world has no service")
	}
	for _, uuid := range listed {
		if !slices.Contains(log.lines, "The scale listed service "+uuid) {
			t.Fatalf("log %q lacks %s", log.lines, uuid)
		}
	}
}

// hasNotBearer makes prepare leave the device alone, so that Connect is used.
func (f *fakeBus) hasNotBearer() { f.device()["PreferredBearer"] = "le" }

func TestBlueZAlreadyPairedByAnotherIsFine(t *testing.T) {
	bus := world()
	b := bluez(t, bus)
	bus.fail["Pair"] = &BusError{Name: "org.bluez.Error.AlreadyExists"}
	bus.hasNotBearer()
	if _, err := dial(b, nil); err != nil {
		t.Fatal(err)
	}
}

// A transient device may be gone by the time of the clean-up: the first error stays.
func TestBlueZAFailingCleanUpIsLoggedAndTheFirstErrorKept(t *testing.T) {
	bus := world()
	b := bluez(t, bus)
	log := &logged{}
	b.Logf = log.logf
	bus.hasNotBearer()
	bus.fail["StartNotify"], bus.fail["Disconnect"] = errors.New("boom"), errors.New("gone")
	if _, err := dial(b, nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %v", err)
	}
	if !slices.ContainsFunc(log.lines, func(l string) bool { return strings.HasPrefix(l, "BLE clean-up") }) {
		t.Fatalf("log %v", log.lines)
	}
}

func TestBlueZRefusesUnknownDevicesAndNoBus(t *testing.T) {
	b := bluez(t, world())
	if _, err := b.Connect(context.Background(), "nope", nil, func() {}); err != errScanAgain {
		t.Fatalf("got %v", err)
	}
	b.Open = func(context.Context) (Bus, error) { return nil, errors.New("no bus") }
	if _, err := dial(b, nil); err == nil || !strings.Contains(err.Error(), "no bus") {
		t.Fatalf("got %v", err)
	}
	if (&BlueZ{}).timings() != DefaultTimings() {
		t.Fatal("timings")
	}
	(&BlueZ{}).logf("nothing")
}

func TestPairingPolicy(t *testing.T) {
	policy := PairingPolicy(dev)
	for method, want := range map[string]string{
		"Release": "", "Cancel": "", "RequestAuthorization": "", "AuthorizeService": "",
		"RequestConfirmation": "confirm a passkey", "RequestPinCode": "settings first", "RequestPasskey": "settings first",
	} {
		err := policy(method, dev)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v", method, err)
		}
		if want == "" && method[0] != 'R' {
			continue
		}
		if method != "Release" {
			if err := policy(method, "/other"); busErrorName(err) != "org.bluez.Error.Rejected" {
				t.Errorf("%s for another device: %v", method, err)
			}
		}
	}
	if busErrorName(errors.New("x")) != "" || (&BusError{Name: "n"}).Error() != "n" || (&BusError{"n", "m"}).Error() != "m" {
		t.Error("bus errors")
	}
}

func TestADiagnosticBlueZScanReportsEveryDeviceItHears(t *testing.T) {
	bus := world()
	bus.objects["/org/bluez/hci0/dev_TV"] = map[string]map[string]any{ifDevice: {"Address": "11", "Adapter": hci, "Name": "TV", "RSSI": int16(-1), "UUIDs": []string{"180a"}}}
	bus.objects["/org/bluez/hci0/dev_cached"] = map[string]map[string]any{ifDevice: {"Address": "22", "Adapter": hci, "Name": "gone"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bus.onObject = func(n int, _ *fakeBus) {
		if n == 3 {
			cancel()
		}
	}
	b := &BlueZ{All: true, Open: func(context.Context) (Bus, error) { return bus, nil }, Timings: fast()}
	got := map[string]scale.Candidate{}
	if err := b.Scan(ctx, func(c scale.Candidate) { got[c.DeviceID] = c }); err != nil {
		t.Fatal(err)
	}
	if tv := got["11"]; len(got) != 2 || !tv.NamePresent || !slices.Equal(tv.AdvertisedServices, []string{"180a"}) {
		t.Fatalf("%+v", got)
	}
}
