package bridgeble

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func fast() *Timings {
	return &Timings{Connect: 100 * time.Millisecond, Discover: 100 * time.Millisecond, Pair: 100 * time.Millisecond,
		Notify: 100 * time.Millisecond, Write: 100 * time.Millisecond, Disconnect: 100 * time.Millisecond,
		Short: 100 * time.Millisecond, Poll: time.Millisecond, MTUPolls: 5, Settle: time.Millisecond, ScanEvery: time.Millisecond}
}

type logged struct {
	mu    sync.Mutex
	lines []string
}

func (l *logged) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

type fakeCharacteristic struct {
	notifyErrs []error // one per call, then nil
	receive    func([]byte)
	written    [][]byte
	block      chan struct{} // non-nil: Write and Notify wait for it
}

func (f *fakeCharacteristic) Notify(_ context.Context, receive func([]byte)) error {
	if len(f.notifyErrs) > 0 {
		err := f.notifyErrs[0]
		f.notifyErrs = f.notifyErrs[1:]
		return err
	}
	f.receive = receive
	return nil
}

func (f *fakeCharacteristic) Write(data []byte) error {
	if f.block != nil {
		<-f.block
	}
	f.written = append(f.written, data)
	return nil
}

type fakePeripheral struct {
	services                      []string
	chars                         map[string]*fakeCharacteristic // by service
	mtus                          []int
	mtuErrAt                      int // the call of MTU that fails; 0: none
	calls                         int
	servicesErr, charErr, pairErr error
	disconnects                   atomic.Int32
}

func (f *fakePeripheral) Services(context.Context) ([]string, error) {
	return f.services, f.servicesErr
}

func (f *fakePeripheral) Characteristic(_ context.Context, service, _ string) (Characteristic, bool, error) {
	c, ok := f.chars[service]
	if !ok {
		return nil, false, f.charErr
	}
	return c, true, f.charErr
}

func (f *fakePeripheral) MTU(Characteristic) (int, error) {
	f.calls++
	if f.calls == f.mtuErrAt {
		return 0, errors.New("no MTU")
	}
	mtu := f.mtus[0]
	if len(f.mtus) > 1 {
		f.mtus = f.mtus[1:]
	}
	return mtu, nil
}

func (f *fakePeripheral) Pair(context.Context) error { return f.pairErr }
func (f *fakePeripheral) Disconnect() error          { f.disconnects.Add(1); return nil }

type fakeRadio struct {
	adverts    []Advertisement
	scanErr    error
	peripheral *fakePeripheral
	connectErr error
	hold       chan struct{} // non-nil: Connect waits for it
	panics     bool          // Connect panics, as a library that is handed a nil pointer
	lost       func()
}

func (f *fakeRadio) Scan(_ context.Context, found func(Advertisement)) error {
	for _, a := range f.adverts {
		found(a)
	}
	return f.scanErr
}

func (f *fakeRadio) Connect(_ context.Context, _ string, lost func()) (Peripheral, error) {
	if f.hold != nil {
		<-f.hold
	}
	if f.panics {
		var none *fakePeripheral
		_ = none.services
	}
	f.lost = lost
	return f.peripheral, f.connectErr
}

var wbs06 = scale.WPPServices()[0]

func peripheral() *fakePeripheral {
	return &fakePeripheral{
		services: []string{"0000180a-0000-1000-8000-00805f9b34fb", strings.ToUpper(wbs06.Service)},
		chars:    map[string]*fakeCharacteristic{wbs06.Service: {}},
		mtus:     []int{185},
	}
}

func central(p *fakePeripheral) (*Central, *fakeRadio) {
	radio := &fakeRadio{peripheral: p, adverts: []Advertisement{{ID: "aa", Name: "Body Smart"}}}
	c := &Central{Radio: radio, Timings: fast(), Logf: (&logged{}).logf}
	if err := c.Scan(context.Background(), func(scale.Candidate) {}); err != nil {
		panic(err)
	}
	return c, radio
}

func connect(c *Central, lost func()) (scale.Transport, error) {
	if lost == nil {
		lost = func() {}
	}
	return c.Connect(context.Background(), "aa", func([]byte) {}, lost)
}

func TestAScanReportsScalesOnlyAndForgetsTheLastScan(t *testing.T) {
	rssi := -60
	radio := &fakeRadio{adverts: []Advertisement{
		{ID: "tv", Name: "Living room"},
		{ID: "aa", Services: []string{wbs06.Service}, RSSI: &rssi},
		{ID: "aa", Name: "Body+"},
		{ID: "aa"},
	}}
	c := &Central{Radio: radio}
	var got []scale.Candidate
	if err := c.Scan(context.Background(), func(x scale.Candidate) { got = append(got, x) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Name != unnamed || got[1].Name != "Body+" || got[2].Name != "Body+" ||
		got[0].DeviceID != "aa" || got[0].ModelCandidate != "WBS06" || got[0].Presence != "seen" || *got[0].RSSI != -60 {
		t.Fatalf("candidates: %+v", got)
	}
	if _, err := c.Connect(context.Background(), "tv", nil, func() {}); err != errScanAgain {
		t.Fatalf("an unlisted device: %v", err)
	}
	radio.adverts, radio.scanErr = nil, errors.New("radio off")
	if err := c.Scan(context.Background(), nil); err == nil {
		t.Fatal("the radio's error is lost")
	}
	if _, err := c.Connect(context.Background(), "aa", nil, func() {}); err != errScanAgain {
		t.Fatalf("a device of an older scan: %v", err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Scan(ended, nil); err != nil {
		t.Fatalf("the end of the scan: %v", err)
	}
}

func TestAConnectedScaleIsWrittenToAndClosedOnce(t *testing.T) {
	p := peripheral()
	c, radio := central(p)
	var lost atomic.Int32
	link, err := connect(c, func() { lost.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	if link.MaxWrite() != 182 || link.Info() != wbs06.Info() {
		t.Fatalf("max write %d, info %+v", link.MaxWrite(), link.Info())
	}
	data := []byte{1, 2}
	if err := link.Write(context.Background(), data); err != nil {
		t.Fatal(err)
	}
	data[0] = 9
	ch := p.chars[wbs06.Service]
	if !slices.Equal(ch.written[0], []byte{1, 2}) || ch.receive == nil {
		t.Fatalf("written %v", ch.written)
	}
	radio.lost()
	for range 2 {
		if err := link.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if lost.Load() != 1 || p.disconnects.Load() != 1 {
		t.Fatalf("lost %d, disconnected %d", lost.Load(), p.disconnects.Load())
	}
}

func TestAWriteThatDoesNotReturnTimesOut(t *testing.T) {
	p := peripheral()
	block := make(chan struct{})
	defer close(block)
	p.chars[wbs06.Service].block = block
	c, _ := central(p)
	link, err := connect(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := link.Write(context.Background(), nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}

func TestAnIdentityOnlyPairIsFound(t *testing.T) {
	other := scale.WPPServices()[1]
	p := peripheral()
	p.services = []string{other.Service}
	p.chars = map[string]*fakeCharacteristic{other.Service: {}}
	c, _ := central(p)
	link, err := connect(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if link.Info() != other.Info() || !link.Info().IdentityOnly {
		t.Fatalf("info %+v", link.Info())
	}
}

func TestAScaleWithoutAKnownPairIsLogged(t *testing.T) {
	listed := "0000180a-0000-1000-8000-00805f9b34fb"
	for name, tc := range map[string]struct {
		services []string
		want     []string
	}{
		"nothing":         {nil, []string{"The scale listed no services"}},
		"another service": {[]string{listed}, []string{"The scale listed service " + listed}},
		"a known service without its characteristic": {[]string{wbs06.Service}, []string{
			"Service " + wbs06.Service + " has no characteristic " + wbs06.Characteristic,
			"The scale listed service " + wbs06.Service,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			p := peripheral()
			p.services, p.chars = tc.services, nil
			c, _ := central(p)
			log := &logged{}
			c.Logf = log.logf
			if _, err := connect(c, nil); err == nil || err.Error() != errNoWPP {
				t.Fatalf("got %v", err)
			}
			for _, want := range tc.want {
				if !slices.Contains(log.lines, want) {
					t.Fatalf("log %q lacks %q", log.lines, want)
				}
			}
		})
	}
}

type describing struct {
	*fakePeripheral
	release chan struct{} // non-nil: Describe waits for it
}

func (d describing) Describe(context.Context) []string {
	if d.release != nil {
		<-d.release
	}
	return []string{"described"}
}

type describingRadio struct {
	*fakeRadio
	p describing
}

func (r describingRadio) Connect(context.Context, string, func()) (Peripheral, error) {
	return r.p, nil
}

func TestAScaleWithoutAKnownPairIsDescribed(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	for name, tc := range map[string]struct {
		release chan struct{}
		want    string
	}{"listed": {nil, "described"}, "listing hangs": {release, "Listing the characteristics failed: context deadline exceeded"}} {
		t.Run(name, func(t *testing.T) {
			p := peripheral()
			p.chars = nil
			c, radio := central(p)
			c.Radio = describingRadio{radio, describing{p, tc.release}}
			log := &logged{}
			c.Logf = log.logf
			if _, err := connect(c, nil); err == nil || err.Error() != errNoWPP {
				t.Fatalf("got %v", err)
			}
			if !slices.Contains(log.lines, tc.want) {
				t.Fatalf("log %q lacks %q", log.lines, tc.want)
			}
		})
	}
}

func TestAnUnsupportedModelIsNamed(t *testing.T) {
	for service, want := range map[string]string{
		"00000020-5749-5448-000A-000000000000": errNoWPP, // WBS08's service is known; without its characteristic it is "no WPP pair", not named
		"00000020-5749-5448-0013-000000000000": "This is a Withings model 19, which is not supported: there is no firmware for it, so it stays with Withings",
		"00000020-5749-5448-0000-000000000000": errNoWPP,
		"00000020-5749-5448-zzzz-000000000000": errNoWPP,
		"00000020-5749-5448-000a-000000000001": errNoWPP,
		wbs06.Service:                          errNoWPP,
	} {
		p := peripheral()
		p.services, p.chars = []string{service}, nil
		c, _ := central(p)
		if _, err := connect(c, nil); err == nil || err.Error() != want {
			t.Fatalf("%s: got %v, want %s", service, err, want)
		}
	}
}

func TestConnectingFails(t *testing.T) {
	boom := errors.New("boom")
	for name, tc := range map[string]struct {
		windows bool
		change  func(*fakeRadio, *fakePeripheral)
		want    string
	}{
		"the system refuses":             {false, func(r *fakeRadio, _ *fakePeripheral) { r.connectErr = boom }, "boom"},
		"Windows says nothing useful":    {true, func(r *fakeRadio, _ *fakePeripheral) { r.connectErr = boom }, errNoAnswer.Error()},
		"no services":                    {false, func(_ *fakeRadio, p *fakePeripheral) { p.servicesErr = boom }, "boom"},
		"no characteristics":             {false, func(_ *fakeRadio, p *fakePeripheral) { p.charErr = boom }, "boom"},
		"no WPP service":                 {false, func(_ *fakeRadio, p *fakePeripheral) { p.services = nil }, errNoWPP},
		"a WPP service without its pair": {false, func(_ *fakeRadio, p *fakePeripheral) { p.chars = nil }, errNoWPP},
		"no MTU":                         {false, func(_ *fakeRadio, p *fakePeripheral) { p.mtuErrAt = 1 }, "no MTU"},
		"no MTU after a wait": {true, func(_ *fakeRadio, p *fakePeripheral) {
			p.mtus, p.mtuErrAt = []int{23}, 2
		}, "no MTU"},
		"notify refused": {false, func(_ *fakeRadio, p *fakePeripheral) {
			p.chars[wbs06.Service].notifyErrs = []error{boom}
		}, "boom"},
		"pairing refused": {true, func(_ *fakeRadio, p *fakePeripheral) {
			p.chars[wbs06.Service].notifyErrs, p.pairErr = []error{boom}, boom
		}, errWinPair.Error()},
		"notify refused after pairing": {true, func(_ *fakeRadio, p *fakePeripheral) {
			p.chars[wbs06.Service].notifyErrs = []error{boom, boom}
		}, "Could not enable notifications: boom"},
	} {
		t.Run(name, func(t *testing.T) {
			p := peripheral()
			c, radio := central(p)
			c.Windows = tc.windows
			tc.change(radio, p)
			_, err := connect(c, nil)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
			if radio.connectErr == nil && p.disconnects.Load() != 1 {
				t.Fatalf("disconnected %d times", p.disconnects.Load())
			}
		})
	}
}

func TestAPanicOfTheSystemsLibraryIsAnErrorOfThatStep(t *testing.T) {
	c, radio := central(peripheral())
	radio.panics = true
	if _, err := connect(c, nil); err == nil || !strings.Contains(err.Error(), "The Bluetooth of this computer failed: ") {
		t.Fatalf("got %v", err)
	}
	radio.panics = false
	if _, err := connect(c, nil); err != nil {
		t.Fatalf("the next try: %v", err)
	}
}

func TestALateConnectionIsUndone(t *testing.T) {
	p := peripheral()
	c, radio := central(p)
	radio.hold = make(chan struct{})
	if _, err := connect(c, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	close(radio.hold)
	for deadline := time.Now().Add(time.Second); p.disconnects.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the late link stays")
		}
	}
}

func TestWindowsWaitsForTheMTUAndPairs(t *testing.T) {
	p := peripheral()
	p.mtus = []int{23, 23, 185}
	p.chars[wbs06.Service].notifyErrs = []error{errors.New("insufficient authentication")}
	c, _ := central(p)
	c.Windows = true
	link, err := connect(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if link.MaxWrite() != 182 {
		t.Fatalf("max write %d", link.MaxWrite())
	}
}

func TestWindowsGivesUpWaitingForTheMTU(t *testing.T) {
	p := peripheral()
	p.mtus = []int{23}
	c, _ := central(p)
	c.Windows = true
	link, err := connect(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if link.MaxWrite() != 20 || p.calls != 6 {
		t.Fatalf("max write %d after %d looks", link.MaxWrite(), p.calls)
	}
}

func TestDefaultsAreUsedWithoutTimingsOrLog(t *testing.T) {
	c := &Central{}
	if c.timings() != DefaultTimings() {
		t.Fatal("timings")
	}
	c.logf("nothing")
}

func TestPauseEndsWithTheContext(t *testing.T) {
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if pause(ended, time.Hour) {
		t.Fatal("paused on")
	}
}

func TestADiagnosticScanReportsEveryDeviceAndCanConnectIt(t *testing.T) {
	c, radio := central(peripheral())
	radio.adverts = []Advertisement{{ID: "tv", Name: "Living room"}, {ID: "aa", Services: []string{wbs06.Service}}}
	c.All = true
	var got []scale.Candidate
	if err := c.Scan(context.Background(), func(x scale.Candidate) { got = append(got, x) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].NamePresent || got[1].NamePresent || !slices.Equal(got[1].AdvertisedServices, []string{wbs06.Service}) {
		t.Fatalf("%+v", got)
	}
	if _, err := c.Connect(context.Background(), "tv", func([]byte) {}, func() {}); err != nil {
		t.Fatal(err)
	}
}
