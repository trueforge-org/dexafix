package sleep

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

const (
	testSecret   = "0123456789abcdef"
	testKey      = "0123456789abcdef0123456789ABCDEF"
	testPassword = "password123"
)

var bg = context.Background()

// probeOpts is the identity the scripted mat answers with.
type probeOpts struct {
	name, mac, secret        string
	boot, firmware, hardware uint32
}

func goodProbe() probeOpts {
	return probeOpts{name: "Sleep", mac: "aa:bb:cc:dd:ee:ff", secret: testSecret, boot: 6, firmware: 129, hardware: 0xffffff}
}

func (p probeOpts) value() []byte {
	v := []byte{0, 1, 0, 0x3f}
	text := func(s string) { v = append(append(v, byte(len(s))), s...) }
	number := func(n uint32) { v = binary.BigEndian.AppendUint32(v, n) }
	text(p.name)
	text(p.mac)
	text(p.secret)
	number(p.hardware)
	text("id")
	number(p.boot)
	number(p.firmware)
	number(0)
	return v
}

func (p probeOpts) payload() []byte { return scale.EncodeTLV(0x101, p.value()) }

func packet(command uint16, payload []byte) []byte {
	b, err := scale.Encode(command, payload)
	if err != nil {
		panic(err)
	}
	return b
}

func errorFrame(command uint16, code int32) []byte {
	v := binary.BigEndian.AppendUint16(nil, command)
	v = binary.BigEndian.AppendUint32(v, uint32(code))
	return packet(0x100, scale.EncodeTLV(0x110, v))
}

// fake is a scripted mat behind a Transport. It answers from within Write.
type fake struct {
	s        *Session
	maxWrite int
	writes   [][]byte
	logs     []string
	// answer handles a command instead of the default; returning false falls through.
	answer map[uint16]func(payload []byte) bool
	// fail is the error of the write with this number (the first is 1), if any.
	fail     map[int]error
	probe    probeOpts
	closed   bool
	closeErr error
	// image is what follows START, when the script takes an update.
	ota   bool
	taken int
	size  int
	// chunk replaces the acknowledgments of an update.
	chunk func(n int)
}

func (f *fake) MaxWrite() int       { return f.maxWrite }
func (f *fake) Info() TransportInfo { return TransportInfo{} }
func (f *fake) Close() error        { f.closed = true; return f.closeErr }
func (f *fake) push(data []byte)    { f.s.Receive(data) }
func (f *fake) reply(command uint16, payload []byte) {
	f.push(packet(command, payload))
}

func (f *fake) Write(ctx context.Context, data []byte) error {
	f.writes = append(f.writes, slices.Clone(data))
	if err := f.fail[len(f.writes)]; err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.ota {
		f.taken += len(data)
		if f.chunk != nil {
			f.chunk(f.taken)
			return nil
		}
		if f.taken >= f.size {
			f.reply(0x403, nil)
			f.s.Disconnected()
		}
		return nil
	}
	var d scale.Decoder
	frames, err := d.Feed(data)
	if err != nil {
		return err
	}
	for _, got := range frames {
		if h := f.answer[got.Command]; h != nil && h(got.Payload) {
			continue
		}
		switch got.Command {
		case 0x101:
			f.reply(0x101, f.probe.payload())
		case 0x401:
			f.ota = true
			f.reply(0x401, []byte{0, 0, 100, 32})
		default:
			f.reply(got.Command, nil)
		}
	}
	return nil
}

func quick() *Timings {
	t := DefaultTimings()
	const short = 30 * time.Millisecond
	t.Response, t.Probe, t.WifiScan, t.WifiJoin, t.OTAStart, t.OTAAck, t.OTAComplete = short, short, short, short, short, short, short
	t.OTADisconnect, t.RebootReply, t.RebootDisconnect, t.Write = short, short, short, short
	t.OTAPause, t.OTAPacket = 0, 0
	return &t
}

// newFake is a session on a scripted mat that has not been probed.
func newFake(change ...func(*fake)) *fake {
	f := &fake{maxWrite: 512, probe: goodProbe(), answer: map[uint16]func([]byte) bool{}, fail: map[int]error{}}
	f.s = New(Options{Timings: quick(), Logf: func(format string, args ...any) { f.logs = append(f.logs, fmt.Sprintf(format, args...)) }})
	f.s.Attach(f)
	for _, c := range change {
		c(f)
	}
	return f
}

// probed is newFake after a successful probe; change applies afterwards.
func probed(t *testing.T, change ...func(*fake)) *fake {
	t.Helper()
	f := newFake()
	if _, err := f.s.Probe(bg); err != nil {
		t.Fatal(err)
	}
	f.writes = nil
	for _, c := range change {
		c(f)
	}
	return f
}

func (f *fake) on(command uint16, h func(payload []byte)) {
	f.answer[command] = func(p []byte) bool { h(p); return true }
}

func (f *fake) says(command, reply uint16, payloads ...[]byte) {
	f.on(command, func([]byte) {
		for _, p := range payloads {
			f.reply(reply, p)
		}
	})
}

// operations runs everything that needs a probe.
func operations(s *Session) []error {
	_, e1 := s.Identity()
	_, e2 := s.Secret()
	_, e3 := s.ReadServer(bg)
	_, e4 := s.SetServer(bg, "a.example", "https")
	_, e5 := s.WifiScan(bg)
	_, e6 := s.SetWifi(bg, "net", testPassword)
	e7 := s.SetAccountSecret(bg, 1, testKey)
	_, e8 := s.CompleteSetup(bg)
	_, e9 := s.Reboot(bg)
	e10 := s.Disconnect(bg)
	_, e11 := s.Install(bg, []byte{1}, nil)
	_, e12 := s.Provision(bg, ProvisionRequest{}, nil)
	return []error{e1, e2, e3, e4, e5, e6, e7, e8, e9, e10, e11, e12}
}

func TestNothingIsSentBeforeASuccessfulProbeOfThisConnection(t *testing.T) {
	check := func(t *testing.T, f *fake) {
		t.Helper()
		before := len(f.writes)
		for i, err := range operations(f.s) {
			if !errors.Is(err, ErrNotProbed) {
				t.Error(i, err)
			}
		}
		if len(f.writes) != before {
			t.Error("something was sent")
		}
	}
	check(t, newFake())
	t.Run("after a new link", func(t *testing.T) {
		f := probed(t)
		f.s.Disconnected()
		f.s.Disconnected()
		check(t, f)
		f.s.Attach(f)
		check(t, f)
		if _, err := f.s.Probe(bg); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("after a failed probe", func(t *testing.T) {
		f := probed(t)
		f.says(0x101, 0x128, nil)
		if _, err := f.s.Probe(bg); !errors.Is(err, ErrLinkedToWithings) {
			t.Fatal(err)
		}
		check(t, f)
	})
}

func TestTheProbeAcceptsOnlyADecisiveSleepIdentity(t *testing.T) {
	change := func(edit func(*probeOpts)) []byte {
		p := goodProbe()
		edit(&p)
		return p.payload()
	}
	value := goodProbe().value()
	wrap := func(v []byte) []byte { return scale.EncodeTLV(0x101, v) }
	for name, c := range map[string]struct {
		payload []byte
		want    error
		message string
	}{
		"a Body Comp":         {payload: change(func(p *probeOpts) { p.name = "Body Comp" }), want: ErrNotAMat},
		"another sleeper":     {payload: change(func(p *probeOpts) { p.name = "SleepIQ" }), want: ErrNotAMat},
		"wrong bootloader":    {payload: change(func(p *probeOpts) { p.boot = 4 }), want: ErrUnsupportedFirmware, message: "bootloader 4"},
		"unknown firmware":    {payload: change(func(p *probeOpts) { p.firmware = 119 }), want: ErrUnsupportedFirmware, message: "firmware 119"},
		"bad MAC":             {payload: change(func(p *probeOpts) { p.mac = "nope" }), message: "invalid device identity"},
		"no secret":           {payload: change(func(p *probeOpts) { p.secret = "" }), message: "invalid device identity"},
		"no value":            {payload: nil, message: "Expected one WPP value"},
		"short":               {payload: wrap(value[:3]), message: "Truncated probe reply"},
		"no name":             {payload: wrap(value[:4]), message: "Truncated probe string"},
		"short name":          {payload: wrap(value[:6]), message: "Truncated probe string"},
		"no mac":              {payload: wrap(value[:10]), message: "Truncated probe string"},
		"no secret field":     {payload: wrap(value[:28]), message: "Truncated probe string"},
		"no hardware":         {payload: wrap(value[:45]), message: "Truncated probe number"},
		"no identifier":       {payload: wrap(value[:49]), message: "Truncated probe string"},
		"no bootloader":       {payload: wrap(value[:52]), message: "Truncated probe number"},
		"no firmware":         {payload: wrap(value[:56]), message: "Truncated probe number"},
		"no rescue":           {payload: wrap(value[:60]), message: "Truncated probe number"},
		"trailing":            {payload: wrap(append(slices.Clone(value), 0)), message: "trailing"},
		"not text":            {payload: wrap([]byte{0, 0, 0, 0, 1, 0xff}), message: "UTF-8"},
		"broken TLV after it": {payload: append(goodProbe().payload(), 0), message: "Truncated WPP TLV"},
		"empty factory state": {payload: append(goodProbe().payload(), scale.EncodeTLV(0x12c, nil)...), message: "factory state"},
		"long factory state":  {payload: append(goodProbe().payload(), scale.EncodeTLV(0x12c, make([]byte, 5))...), message: "factory state"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake()
			f.says(0x101, 0x101, c.payload)
			_, err := f.s.Probe(bg)
			if err == nil || c.want != nil && !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.message) {
				t.Fatal(err)
			}
			if c.want == nil && !IsProtocol(err) {
				t.Error("not a protocol error", err)
			}
			if strings.Contains(err.Error(), testSecret) || len(f.writes) != 1 {
				t.Error(err, len(f.writes))
			}
			if _, err := f.s.Identity(); !errors.Is(err, ErrNotProbed) {
				t.Error(err)
			}
		})
	}
}

func TestTheIdentityHoldsNoSecretWhichIsAskedForByItself(t *testing.T) {
	f := newFake()
	f.s.now = func() time.Time { return time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC) }
	id, err := f.s.Probe(bg)
	if err != nil || id.ObservedAt != "2026-12-29T10:00:00+00:00" || id.FactoryState != nil {
		t.Fatal(id, err)
	}
	if strings.Contains(fmt.Sprintf("%+v %v", id, f.logs), testSecret) {
		t.Error("the secret is in the identity or the log")
	}
	if secret, err := f.s.Secret(); err != nil || secret != testSecret {
		t.Fatal(secret, err)
	}
	if got, err := f.s.Identity(); err != nil || got != id {
		t.Fatal(got, err)
	}
	if got := timestamp(time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)); got != "2026-01-02T03:04:05.123456+00:00" {
		t.Error(got)
	}
}

func TestAProbeFailsCleanly(t *testing.T) {
	t.Run("silence", func(t *testing.T) {
		f := newFake()
		f.says(0x101, 0x101)
		if _, err := f.s.Probe(bg); !errors.Is(err, context.DeadlineExceeded) || !IsTimeout(err) || err.Error() == "" {
			t.Fatal(err)
		}
	})
	t.Run("caller cancels", func(t *testing.T) {
		f := newFake()
		ctx, cancel := context.WithCancel(bg)
		f.on(0x101, func([]byte) { cancel() })
		if _, err := f.s.Probe(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
	t.Run("write fails", func(t *testing.T) {
		boom := errors.New("boom")
		f := newFake(func(f *fake) { f.fail[1] = boom })
		if _, err := f.s.Probe(bg); !errors.Is(err, boom) {
			t.Fatal(err)
		}
	})
	t.Run("MTU exchange fails", func(t *testing.T) {
		f := newFake()
		f.on(0x155, func([]byte) { f.push(errorFrame(0x155, -3)) })
		if _, err := f.s.Probe(bg); err == nil || !strings.Contains(err.Error(), "-3") {
			t.Fatal(err)
		}
	})
	t.Run("no link", func(t *testing.T) {
		s := New(Options{})
		if _, err := s.Probe(bg); !errors.Is(err, ErrDisconnected) {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if s.now == nil || s.targetID() == 0 || s.timings != DefaultTimings() {
			t.Error("defaults")
		}
		s.logf("nothing")
	})
	t.Run("no write size", func(t *testing.T) {
		f := newFake(func(f *fake) { f.maxWrite = 0 })
		if _, err := f.s.Probe(bg); !IsProtocol(err) {
			t.Fatal(err)
		}
	})
	t.Run("close", func(t *testing.T) {
		f := newFake()
		if err := f.s.Close(); err != nil || !f.closed {
			t.Fatal(err)
		}
	})
}

func TestRepliesAreMatchedByCommandAndStaleOnesDropped(t *testing.T) {
	f := probed(t)
	// Arrived before the request: dropped, as is a broken frame.
	f.reply(0x113, nil)
	f.push([]byte{9, 9, 9, 9, 9})
	f.on(0x113, func([]byte) {
		f.reply(0x999, nil)
		f.push(errorFrame(0x170, -1))
		f.reply(0x113, nil)
	})
	if done, err := f.s.CompleteSetup(bg); err != nil || !done.Acknowledged {
		t.Fatal(done, err)
	}
	for name, frame := range map[string][]byte{
		"its own error":      errorFrame(0x113, -1),
		"an error of no one": errorFrame(0, -1),
		"short error":        packet(0x100, scale.EncodeTLV(0x110, []byte{1})),
		"empty error":        packet(0x100, nil),
		"bad header":         {9, 9, 9, 9, 9},
	} {
		f.on(0x113, func([]byte) { f.push(frame) })
		if _, err := f.s.CompleteSetup(bg); !IsProtocol(err) {
			t.Error(name, err)
		}
	}
	t.Run("a mat that never stops talking", func(t *testing.T) {
		f.on(0x113, func([]byte) {
			for range maxInbox + 5 {
				f.reply(0x999, nil)
			}
		})
		f.s.timings.Response = time.Nanosecond
		if _, err := f.s.CompleteSetup(bg); !IsTimeout(err) {
			t.Fatal(err)
		}
		if len(f.s.inbox) > maxInbox {
			t.Error(len(f.s.inbox))
		}
	})
	t.Run("the loss of the link is never dropped", func(t *testing.T) {
		for range maxInbox + 5 {
			f.reply(0x999, nil)
		}
		f.s.Disconnected()
		if last := f.s.inbox[len(f.s.inbox)-1]; last.err != ErrDisconnected {
			t.Fatal(last)
		}
	})
}

func TestAServerHostIsCheckedBeforeItIsSent(t *testing.T) {
	for in, want := range map[string]string{
		"A.Example.ORG": "a.example.org", "a.example:443": "a.example:443", "192.0.2.1:65535": "192.0.2.1:65535",
	} {
		if got, err := normalizeServerHost(in); err != nil || got != want {
			t.Error(in, got, err)
		}
	}
	f := probed(t)
	for _, bad := range []string{"", "https://a.example", "a.example:", "a.example:0", "a.example:65536", "a.example:080",
		"a.example:x", "a:1:2", "scalews.withings.net", "999.1.1.1", "bé.example", strings.Repeat("a", 45) + ":8443"} {
		_, err := f.s.SetServer(bg, bad, "https")
		var e *Error
		if !errors.As(err, &e) || e.Kind != ValueError {
			t.Error(bad, err)
		}
	}
	if _, err := f.s.SetServer(bg, "a.example", "ftp"); err == nil || len(f.writes) != 0 {
		t.Fatal(err, len(f.writes))
	}
}

// owner answers the owner command with what script returns for the operation.
func (f *fake) owner(script func(op []byte) []byte) {
	f.on(0x170, func(p []byte) {
		f.reply(0x170, scale.EncodeTLV(0x170, script(p[4:])))
	})
}

// stored is a mat that accepts every write and reads back host.
func stored(host string, mode byte) func([]byte) []byte {
	return func(op []byte) []byte {
		if op[1] != 5 {
			return []byte{1, op[1], 0, mode, 0}
		}
		chunk := host[op[2]:min(int(op[2])+6, len(host))]
		return append([]byte{1, 5, 0, mode, byte(len(host))}, chunk...)
	}
}

func TestTheOwnerTargetRepliesAreCheckedAndStaleOnesSkipped(t *testing.T) {
	t.Run("a late reply to the operation before", func(t *testing.T) {
		f := probed(t)
		script := stored("a.example", 1)
		f.on(0x170, func(p []byte) {
			f.reply(0x999, nil)
			f.reply(0x170, scale.EncodeTLV(0x170, []byte{1, 9, 0, 0, 0}))
			f.reply(0x170, scale.EncodeTLV(0x170, script(p[4:])))
		})
		if got, err := f.s.SetServer(bg, "a.example", "https"); err != nil || got.Host != "a.example" {
			t.Fatal(got, err)
		}
	})
	for name, c := range map[string]struct {
		script func(op []byte) []byte
		want   string
	}{
		"write rejected":  {func(op []byte) []byte { return []byte{1, op[1], 1, 1, 0} }, "rejected"},
		"other host":      {stored("b.example", 1), "does not match"},
		"other transport": {stored("a.example", 0), "rejected"},
		"nothing stored": {func(op []byte) []byte {
			if op[1] == 5 {
				return []byte{1, 5, 2, 0, 0}
			}
			return []byte{1, op[1], 0, 1, 0}
		}, "does not match"},
		"short reply": {func([]byte) []byte { return []byte{1} }, "Invalid owner target response"},
		"read back broken": {func(op []byte) []byte {
			if op[1] == 5 {
				return []byte{1, 5}
			}
			return []byte{1, op[1], 0, 1, 0}
		}, "chunk"},
	} {
		t.Run(name, func(t *testing.T) {
			f := probed(t)
			f.owner(c.script)
			if _, err := f.s.SetServer(bg, "a.example", "https"); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatal(err)
			}
		})
	}
	reads := map[string][][]byte{
		"bad status":     {{1, 5, 1, 0, 3, 'a'}},
		"bad mode":       {{1, 5, 0, 2, 3, 'a'}},
		"no length":      {{1, 5, 0, 0, 0, 'a'}},
		"too long":       {{1, 5, 0, 0, 49, 'a'}},
		"empty chunk":    {{1, 5, 0, 0, 3}},
		"big chunk":      {{1, 5, 0, 0, 30, 1, 2, 3, 4, 5, 6, 7}},
		"changes":        {{1, 5, 0, 0, 30, 'a'}, {1, 5, 0, 1, 30, 'a'}},
		"overflow":       {{1, 5, 0, 0, 2, 'a', 'b', 'c'}},
		"not ascii":      {{1, 5, 0, 0, 1, 0xff}},
		"unset part way": {{1, 5, 0, 0, 9, 'a'}, {1, 5, 2, 0, 0}},
	}
	for name, replies := range reads {
		t.Run(name, func(t *testing.T) {
			f := probed(t)
			f.owner(func([]byte) []byte {
				r := replies[0]
				if len(replies) > 1 {
					replies = replies[1:]
				}
				return r
			})
			if _, err := f.s.ReadServer(bg); !IsProtocol(err) {
				t.Fatal(err)
			}
		})
	}
	t.Run("no value", func(t *testing.T) {
		f := probed(t)
		f.says(0x170, 0x170, nil)
		if _, err := f.s.ReadServer(bg); !IsProtocol(err) {
			t.Fatal(err)
		}
	})
}

// entry is one network of a scan reply.
func entry(ssid string, rssi int8, flags uint16) []byte {
	v := append([]byte{byte(len(ssid))}, ssid...)
	v = append(v, byte(rssi), byte(flags>>8), byte(flags))
	return scale.EncodeTLV(0x103, v)
}

func TestAWifiScanKeepsTheStrongestOfEachNameAndNoPassword(t *testing.T) {
	f := probed(t)
	f.says(0x104, 0x104, scale.EncodeTLV(0x104, []byte("\x03Old\x0bpassword123")))
	f.on(0x102, func([]byte) {
		f.reply(0x999, nil)
		f.push(errorFrame(0x170, -1))
		f.reply(0x102, entry("b", -60, 8))
		f.reply(0x102, entry("b", -40, 12))
		f.reply(0x102, entry("b", -70, 8))
		f.reply(0x102, entry("", -10, 8))
		f.reply(0x102, entry("a", -40, 0))
		f.reply(0x102, append(entry("c", -90, 1), scale.EncodeTLV(0x100, nil)...))
	})
	scan, err := f.s.WifiScan(bg)
	if err != nil || scan.CurrentSSID != "Old" {
		t.Fatal(scan, err)
	}
	var got []string
	for _, n := range scan.Networks {
		got = append(got, fmt.Sprintf("%s %d %s %v", n.SSID, n.RSSI, n.Security, n.RequiresPassword))
	}
	want := []string{"a -40 Open false", "b -40 WPA/WPA2 true", "c -90 Open false"}
	if !slices.Equal(got, want) || strings.Contains(fmt.Sprintf("%+v", scan), testPassword) {
		t.Fatal(got)
	}
	for flags, label := range map[uint16]string{0x10: "WPA2-Enterprise", 8: "WPA2", 4: "WPA", 2: "WEP", 0x100: "Secured (0x100)"} {
		if got, password := decodeWifiSecurity(flags); got != label || !password {
			t.Error(flags, got, password)
		}
	}
}

func TestAWifiScanThatGoesWrong(t *testing.T) {
	for name, payload := range map[string][]byte{
		"broken TLV":  {0},
		"short entry": scale.EncodeTLV(0x103, []byte{1}),
		"short name":  scale.EncodeTLV(0x103, []byte{9, 'a', 0, 0}),
		"not text":    scale.EncodeTLV(0x103, []byte{1, 0xff, 0, 0, 0}),
	} {
		f := probed(t)
		f.says(0x102, 0x102, payload)
		if _, err := f.s.WifiScan(bg); !IsProtocol(err) {
			t.Error(name, err)
		}
	}
	t.Run("error frame", func(t *testing.T) {
		f := probed(t)
		f.on(0x102, func([]byte) { f.push(errorFrame(0x102, -1)) })
		if _, err := f.s.WifiScan(bg); !IsProtocol(err) {
			t.Fatal(err)
		}
	})
	t.Run("silence", func(t *testing.T) {
		f := probed(t)
		f.says(0x102, 0x102)
		if _, err := f.s.WifiScan(bg); !errors.Is(err, ErrTimeout) {
			t.Fatal(err)
		}
	})
	t.Run("no end marker", func(t *testing.T) {
		f := probed(t)
		f.says(0x102, 0x102, entry("a", -40, 8))
		if scan, err := f.s.WifiScan(bg); err != nil || len(scan.Networks) != 1 {
			t.Fatal(scan, err)
		}
	})
	t.Run("too many names", func(t *testing.T) {
		f := probed(t)
		f.on(0x102, func([]byte) {
			for i := range maxNetworks + 10 {
				f.reply(0x102, entry(fmt.Sprint(i), -40, 8))
			}
			f.reply(0x102, nil)
		})
		if scan, err := f.s.WifiScan(bg); err != nil || len(scan.Networks) != maxNetworks {
			t.Fatal(len(scan.Networks), err)
		}
	})
	t.Run("broken saved name", func(t *testing.T) {
		for _, saved := range [][]byte{{9, 'a'}, {1, 0xff}, {}} {
			f := probed(t)
			f.says(0x104, 0x104, scale.EncodeTLV(0x104, saved))
			f.says(0x102, 0x102, nil)
			if scan, err := f.s.WifiScan(bg); err != nil || scan.CurrentSSID != "" {
				t.Fatal(scan, err)
			}
		}
	})
	t.Run("write fails", func(t *testing.T) {
		f := probed(t)
		f.fail[2] = errors.New("boom")
		if _, err := f.s.WifiScan(bg); err == nil {
			t.Fatal("no error")
		}
	})
}

// status is a 0x0106 value with an address.
func status(wifi, dhcp, dns, probe, association byte, stamp uint32) []byte {
	v := []byte{wifi, dhcp, dns, 4, 192, 0, 2, 1, probe, association}
	return scale.EncodeTLV(0x106, binary.BigEndian.AppendUint32(v, stamp))
}

func TestEveryFieldOfTheJoinStatusBecomesADistinctError(t *testing.T) {
	noIP := scale.EncodeTLV(0x106, []byte{0, 0, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff})
	for name, c := range map[string]struct {
		payload []byte
		want    error
	}{
		"key":              {status(2, 1, 255, 255, 255, 0xffffffff), ErrWifiBadKey},
		"network":          {status(3, 1, 255, 255, 255, 0xffffffff), ErrWifiNetworkNotFound},
		"refused":          {status(4, 1, 255, 255, 255, 0xffffffff), ErrWifiJoinFailed},
		"association":      {status(5, 1, 255, 255, 255, 0xffffffff), ErrWifiJoinFailed},
		"handshake":        {status(6, 1, 255, 255, 255, 0xffffffff), ErrWifiJoinFailed},
		"other":            {status(1, 1, 255, 255, 255, 0xffffffff), ErrWifiJoinFailed},
		"no address":       {status(0, 1, 255, 255, 255, 0xffffffff), ErrWifiNoAddress},
		"lookup":           {status(0, 0, 1, 255, 255, 0xffffffff), ErrWifiServerLookup},
		"probe":            {status(0, 0, 0, 1, 255, 0xffffffff), ErrWifiServerUnreachable},
		"probe refused":    {status(0, 0, 0, 2, 255, 0xffffffff), ErrWifiServerUnreachable},
		"no test address":  {noIP, ErrWifiServerUnreachable},
		"save unverified":  {status(0, 0, 0, 0, 3, 0xffffffff), ErrWifiSaveNotVerified},
		"not associated":   {status(0, 0, 0, 0, 1, 0xffffffff), ErrWifiAssociationFailed},
		"never associated": {status(0, 0, 0, 0, 255, 0xffffffff), ErrWifiAssociationFailed},
	} {
		t.Run(name, func(t *testing.T) {
			f := probed(t)
			f.says(0x103, 0x103, c.payload)
			join, err := f.s.SetWifi(bg, "net", testPassword)
			if !errors.Is(err, c.want) || join.Saved || join.SSID != "net" || join.ObservedAt == "" {
				t.Fatal(join, err)
			}
			for _, other := range []error{ErrWifiBadKey, ErrWifiNetworkNotFound, ErrWifiJoinFailed, ErrWifiNoAddress, ErrWifiServerLookup,
				ErrWifiFactoryLookup, ErrWifiServerUnreachable, ErrWifiSaveNotVerified, ErrWifiAssociationFailed} {
				if other != c.want && errors.Is(err, other) {
					t.Error("also", other)
				}
			}
			if strings.Contains(fmt.Sprint(err, join, f.logs), testPassword) {
				t.Error("the password was said")
			}
		})
	}
	t.Run("saved, with fields", func(t *testing.T) {
		f := probed(t)
		f.says(0x103, 0x103, append(status(0, 0, 0, 0, 0, 0x80000001), scale.EncodeTLV(0x10a, []byte{0})...))
		join, err := f.s.SetWifi(bg, "net", testPassword)
		if err != nil || !join.Saved || join.TargetIP != "192.0.2.1" || join.BSSID != "" || *join.TrialStamp != 0x80000001 || join.Stamp != 0x80000001 {
			t.Fatal(join, err)
		}
	})
}

func TestAJoinThatGivesNoStatus(t *testing.T) {
	for name, payload := range map[string][]byte{
		"no value":  nil,
		"short":     scale.EncodeTLV(0x106, []byte{0, 0}),
		"odd size":  scale.EncodeTLV(0x106, []byte{0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0}),
		"truncated": scale.EncodeTLV(0x106, []byte{0, 0, 0, 4, 0, 0, 0, 0, 0, 0}),
	} {
		f := probed(t)
		f.says(0x103, 0x103, payload)
		if _, err := f.s.SetWifi(bg, "net", testPassword); !IsProtocol(err) {
			t.Error(name, err)
		}
	}
	for _, bad := range [][2]string{{"", ""}, {strings.Repeat("a", 33), ""}, {"\xff", ""}, {"a", "\xff"}, {"a", strings.Repeat("p", 65)}} {
		f := probed(t)
		if _, err := f.s.SetWifi(bg, bad[0], bad[1]); err == nil || len(f.writes) != 0 {
			t.Error(bad, err)
		}
	}
}

// leaky is what a transport might say: the frame it was writing, password and all.
type leaky struct{ timeout bool }

func (l leaky) Error() string { return "write of " + testPassword + " " + testKey + " failed" }
func (l leaky) Timeout() bool { return l.timeout }

func TestNoPasswordOrKeyReachesAnErrorOrTheLog(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want error
	}{
		"plain":     {err: leaky{}},
		"timeout":   {err: leaky{timeout: true}, want: ErrTimeout},
		"cancelled": {err: fmt.Errorf("%w: %w", leaky{}, context.Canceled), want: context.Canceled},
		"wrapped":   {err: fmt.Errorf("%w: %w", leaky{}, ErrDisconnected), want: ErrDisconnected},
	} {
		t.Run(name, func(t *testing.T) {
			f := probed(t)
			f.fail[1], f.fail[2] = c.err, c.err
			_, e1 := f.s.SetWifi(bg, "net", testPassword)
			e2 := f.s.SetAccountSecret(bg, 1, testKey)
			for _, err := range []error{e1, e2} {
				said := fmt.Sprint(err, f.logs)
				if err == nil || strings.Contains(said, testPassword) || strings.Contains(said, testKey) || c.want != nil && !errors.Is(err, c.want) {
					t.Error(err)
				}
			}
		})
	}
}

func TestTheAccountSecretIsCheckedAndEncoded(t *testing.T) {
	f := probed(t)
	for _, bad := range []struct {
		id  uint32
		key string
	}{{0, testKey}, {1, "short"}, {1, strings.Repeat("é", 16)}} {
		if err := f.s.SetAccountSecret(bg, bad.id, bad.key); err == nil || strings.Contains(err.Error(), bad.key) {
			t.Error(err)
		}
		if _, err := f.s.Provision(bg, ProvisionRequest{UserID: bad.id, AccountSecret: bad.key}, nil); err == nil {
			t.Error("no error")
		}
	}
	if len(f.writes) != 0 {
		t.Fatal("something was sent")
	}
	if err := f.s.SetAccountSecret(bg, 7, testKey); err != nil {
		t.Fatal(err)
	}
	want := packet(0x134, append(scale.EncodeTLV(0x135, append([]byte{0, 0, 0, 7, 32}, testKey...)), scale.EncodeTLV(0x136, append([]byte{32}, testKey...))...))
	if len(f.writes) != 1 || !slices.Equal(f.writes[0], want) {
		t.Fatalf("%x", f.writes)
	}
}

// good scripts a mat that provisions.
func good() func(*fake) {
	return func(f *fake) {
		f.owner(stored("a.example", 1))
		f.says(0x103, 0x103, status(0, 0, 0, 0, 0, 0xffffffff))
		f.on(0x151, func([]byte) { f.s.Disconnected() })
	}
}

func TestProvisionStopsAtTheStepThatFails(t *testing.T) {
	request := ProvisionRequest{ServerHost: "a.example", ServerTransport: "https", SSID: "net", Password: testPassword, UserID: 1, AccountSecret: testKey}
	for command, step := range map[uint16]string{0x170: StepServer, 0x103: StepWifi, 0x134: StepAccountSecret, 0x113: StepCompleteSetup, 0x151: StepReboot} {
		t.Run(step, func(t *testing.T) {
			f := probed(t, good(), func(f *fake) { f.on(command, func([]byte) { f.push(errorFrame(command, -1)) }) })
			var failed []string
			_, err := f.s.Provision(bg, request, func(step string, err error) {
				if err != nil {
					failed = append(failed, step)
				}
			})
			if err == nil || !slices.Equal(failed, []string{step}) || strings.Contains(fmt.Sprint(err, f.logs), testPassword) {
				t.Fatal(failed, err)
			}
		})
	}
	f := probed(t, good())
	if result, err := f.s.Provision(bg, request, nil); err != nil || !result.Reboot.Disconnected {
		t.Fatal(result, err)
	}
}

func TestTheDefaultRebootWaitLetsTheMatDropNaturally(t *testing.T) {
	if got := DefaultTimings().RebootDisconnect; got != 6*time.Second {
		t.Fatalf("RebootDisconnect %s, want 6s", got)
	}
}

func TestRebootWaitsForTheMatToDisconnect(t *testing.T) {
	later := func(f *fake) func([]byte) {
		return func([]byte) {
			f.reply(0x151, nil)
			time.AfterFunc(5*time.Millisecond, f.s.Disconnected)
		}
	}
	for name, c := range map[string]struct {
		script       func(f *fake) func([]byte)
		ack, dropped bool
		want         error
	}{
		"ack then drop":    {script: later, ack: true, dropped: true},
		"drop without ack": {script: func(f *fake) func([]byte) { return func([]byte) { f.s.Disconnected() } }, dropped: true},
		"silent then drop": {script: func(f *fake) func([]byte) {
			return func([]byte) { time.AfterFunc(40*time.Millisecond, f.s.Disconnected) }
		}, dropped: true},
		"never drops": {script: func(f *fake) func([]byte) { return func([]byte) { f.reply(0x151, nil) } }, ack: true},
		"refused":     {script: func(f *fake) func([]byte) { return func([]byte) { f.push(errorFrame(0x151, -1)) } }, want: &Error{Kind: ProtocolError}},
	} {
		t.Run(name, func(t *testing.T) {
			f := probed(t)
			f.on(0x151, c.script(f))
			result, err := f.s.Reboot(bg)
			if !errors.Is(err, c.want) || !result.RequestSent || result.Acknowledged != c.ack || result.Disconnected != c.dropped {
				t.Fatal(result, err)
			}
		})
	}
	t.Run("cancelled before the ack", func(t *testing.T) {
		f := probed(t)
		ctx, cancel := context.WithCancel(bg)
		f.on(0x151, func([]byte) { cancel() })
		if _, err := f.s.Reboot(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
	t.Run("cancelled after the ack", func(t *testing.T) {
		f := probed(t)
		ctx, cancel := context.WithCancel(bg)
		f.on(0x151, func([]byte) {
			f.reply(0x151, nil)
			time.AfterFunc(5*time.Millisecond, cancel)
		})
		f.s.timings.RebootDisconnect = time.Minute
		if _, err := f.s.Reboot(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
	t.Run("write fails", func(t *testing.T) {
		f := probed(t)
		f.fail[1] = errors.New("boom")
		if result, err := f.s.Reboot(bg); err != nil || result != (RebootResult{}) {
			t.Fatal(result, err)
		}
	})
	t.Run("write cancelled", func(t *testing.T) {
		f := probed(t)
		f.fail[1] = context.Canceled
		if result, err := f.s.Reboot(bg); !errors.Is(err, context.Canceled) || result.RequestSent {
			t.Fatal(result, err)
		}
	})
}

func TestSetupFinishesWhenTheLinkCloses(t *testing.T) {
	t.Run("lost just after the setup ack", func(t *testing.T) {
		f := probed(t)
		f.on(0x113, func([]byte) {
			f.reply(0x113, nil)
			f.s.Disconnected()
		})
		f.closeErr = errors.New("link already gone")
		result, err := f.s.FinishSetup(bg, nil)
		if err != nil || result != (RebootResult{Disconnected: true}) || !f.closed || len(f.writes) != 1 {
			t.Fatal(result, err, f.closed, len(f.writes))
		}
	})
	t.Run("cancelled after the setup ack", func(t *testing.T) {
		f := probed(t)
		ctx, cancel := context.WithCancel(bg)
		defer cancel()
		if result, err := f.s.FinishSetup(ctx, cancel); !errors.Is(err, context.Canceled) || result.RequestSent || len(f.writes) != 1 {
			t.Fatal(result, err, len(f.writes))
		}
	})
	t.Run("mat drops after the restart request", func(t *testing.T) {
		f := probed(t)
		f.s.timings.RebootDisconnect = time.Second
		var goodbye bool
		f.on(0x110, func([]byte) { goodbye = true })
		f.on(0x151, func([]byte) {
			f.reply(0x151, nil)
			time.AfterFunc(10*time.Millisecond, f.s.Disconnected)
		})
		result, err := f.s.FinishSetup(bg, nil)
		if err != nil || !result.Disconnected || goodbye || !f.closed {
			t.Fatal(result, err, goodbye, f.closed)
		}
	})
	t.Run("mat stays connected and gets a goodbye", func(t *testing.T) {
		f := probed(t)
		f.on(0x151, func([]byte) { f.reply(0x151, nil) })
		var goodbye bool
		f.on(0x110, func([]byte) { goodbye = true })
		result, err := f.s.FinishSetup(bg, nil)
		if err != nil || !result.Disconnected || !goodbye || !f.closed {
			t.Fatal(result, err, goodbye, f.closed)
		}
	})
	t.Run("failed restart write and no goodbye ack", func(t *testing.T) {
		f := probed(t)
		f.fail[2] = errors.New("restart write failed")
		var goodbye bool
		f.on(0x110, func([]byte) { goodbye = true })
		result, err := f.s.FinishSetup(bg, nil)
		if err != nil || result != (RebootResult{Disconnected: true}) || !goodbye || !f.closed {
			t.Fatal(result, err, goodbye, f.closed)
		}
	})
	t.Run("goodbye refused", func(t *testing.T) {
		f := probed(t)
		f.on(0x110, func([]byte) { f.push(errorFrame(0x110, -1)) })
		result, err := f.s.FinishSetup(bg, nil)
		if !IsProtocol(err) || !result.Disconnected || !f.closed {
			t.Fatal(result, err, f.closed)
		}
	})
	t.Run("transport fails to close", func(t *testing.T) {
		f := probed(t)
		f.closeErr = errors.New("transport failed to close")
		result, err := f.s.FinishSetup(bg, nil)
		if !errors.Is(err, f.closeErr) || result.Disconnected || !f.closed {
			t.Fatal(result, err, f.closed)
		}
	})
}

func TestDisconnectToleratesALinkThatDropsFirst(t *testing.T) {
	f := probed(t)
	f.on(0x110, func([]byte) { f.s.Disconnected() })
	if err := f.s.Disconnect(bg); err != nil {
		t.Fatal(err)
	}
	f = probed(t)
	f.says(0x110, 0x110)
	if err := f.s.Disconnect(bg); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
}

func TestAnImageThatCannotBeSentIsRefusedBeforeStart(t *testing.T) {
	f := probed(t)
	cancelled, cancel := context.WithCancel(bg)
	cancel()
	for _, size := range []int{0, MaxImageBytes + 1} {
		if _, err := f.s.Install(bg, make([]byte, size), nil); err == nil {
			t.Error(size)
		}
	}
	if _, err := f.s.Install(cancelled, []byte{1}, nil); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	f.maxWrite = 19
	if _, err := f.s.Install(bg, []byte{1}, nil); !IsProtocol(err) {
		t.Error(err)
	}
	f.s.transport = nil
	if _, err := f.s.Install(bg, []byte{1}, nil); !errors.Is(err, ErrDisconnected) {
		t.Error(err)
	}
	if len(f.writes) != 0 || f.s.OTAStarted() {
		t.Fatal("START was sent")
	}
}

func TestStartIsNeverSentTwiceOnALink(t *testing.T) {
	f := probed(t)
	f.on(0x401, func([]byte) { f.reply(0x401, []byte{1, 0, 100, 8}) })
	if _, err := f.s.Install(bg, []byte{1}, nil); !errors.Is(err, ErrOutcomeUnknown) || !IsProtocol(err) || !f.s.OTAStarted() {
		t.Fatal(err)
	}
	if _, err := f.s.Probe(bg); err != nil {
		t.Fatal(err)
	}
	sent := len(f.writes)
	if _, err := f.s.Install(bg, []byte{1}, nil); !errors.Is(err, ErrAlreadyStarted) || len(f.writes) != sent {
		t.Fatal(err)
	}
}

func TestEveryFailureAfterStartIsOfUnknownOutcome(t *testing.T) {
	// window makes the mat ask for one acknowledgment per chunk of 100 bytes.
	window := func(f *fake, after func(taken int)) {
		f.on(0x401, func([]byte) {
			f.ota = true
			f.reply(0x401, []byte{0, 0, 100, 1})
		})
		f.chunk = after
	}
	start := func(payload []byte) func(*fake) {
		return func(f *fake) { f.says(0x401, 0x401, payload) }
	}
	for name, c := range map[string]struct {
		script func(*fake)
		want   error
	}{
		"no reply to START":  {func(f *fake) { f.says(0x401, 0x401) }, ErrTimeout},
		"START write fails":  {func(f *fake) { f.fail[1] = ErrDisconnected }, ErrDisconnected},
		"short START reply":  {start([]byte{0}), nil},
		"tiny packets":       {start([]byte{0, 0, 19, 8}), nil},
		"huge packets":       {start([]byte{0, 2, 1, 8}), nil},
		"no window":          {start([]byte{0, 0, 100, 0}), nil},
		"huge window":        {start([]byte{0, 0, 100, 33}), nil},
		"chunk write fails":  {func(f *fake) { f.fail[2] = ErrDisconnected }, ErrDisconnected},
		"no acknowledgment":  {func(f *fake) { window(f, func(int) {}) }, ErrTimeout},
		"bad acknowledgment": {func(f *fake) { window(f, func(int) { f.reply(0x402, []byte{1}) }) }, nil},
		"done too early":     {func(f *fake) { window(f, func(int) { f.reply(0x403, nil) }) }, nil},
		"bad done": {func(f *fake) {
			window(f, func(taken int) {
				f.reply(0x999, nil)
				f.reply(0x402, nil)
				if taken == 300 {
					f.reply(0x403, []byte{1})
				}
			})
		}, nil},
		"bad last ack": {func(f *fake) {
			window(f, func(taken int) {
				if taken < 300 {
					f.reply(0x402, nil)
				} else {
					f.reply(0x402, []byte{1})
				}
			})
		}, nil},
		"START again": {func(f *fake) {
			window(f, func(taken int) {
				if taken < 300 {
					f.reply(0x402, nil)
				} else {
					f.reply(0x401, nil)
				}
			})
		}, nil},
		"no done": {func(f *fake) {
			window(f, func(taken int) {
				if taken < 300 {
					f.reply(0x402, nil)
				}
			})
		}, ErrTimeout},
		"never disconnects": {func(f *fake) {
			window(f, func(taken int) {
				f.reply(0x999, nil)
				f.reply(0x402, nil)
				if taken == 300 {
					f.reply(0x403, nil)
				}
			})
		}, ErrTimeout},
	} {
		t.Run(name, func(t *testing.T) {
			f := probed(t, c.script)
			result, err := f.s.Install(bg, make([]byte, 300), nil)
			if !errors.Is(err, ErrOutcomeUnknown) || c.want != nil && !errors.Is(err, c.want) || c.want == nil && !IsProtocol(err) {
				t.Fatal(err)
			}
			if result.Transferred != (name == "never disconnects") || f.closed {
				t.Fatal(result, f.closed)
			}
		})
	}
}

func TestAnUpdateCannotBeCancelledOnceStarted(t *testing.T) {
	ctx, cancel := context.WithCancel(bg)
	f := probed(t, func(f *fake) { f.maxWrite = 64 })
	f.s.timings.OTAPacket, f.s.timings.OTAPause = time.Millisecond, time.Millisecond
	f.on(0x401, func([]byte) {
		cancel()
		f.ota, f.size = true, 300
		f.reply(0x401, []byte{0, 0, 100, 2})
	})
	f.chunk = func(taken int) {
		if taken == 128 || taken == 256 {
			f.reply(0x402, nil)
		}
		if taken == 300 {
			f.reply(0x403, nil)
			f.s.Disconnected()
		}
	}
	done, err := f.s.Install(ctx, make([]byte, 300), nil)
	if err != nil || !done.Transferred || !done.DeviceDisconnected {
		t.Fatal(done, err)
	}
	for _, chunk := range f.writes[len(f.writes)-5 : len(f.writes)-1] {
		if len(chunk) != 64 {
			t.Error("chunk size", len(chunk))
		}
	}
}

func TestPausesEndWithTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(bg)
	time.AfterFunc(time.Millisecond, cancel)
	if err := pause(ctx, time.Minute); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if err := pause(ctx, time.Minute); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if err := pause(bg, 0); err != nil {
		t.Error(err)
	}
}

func TestASlowWriteIsATimeout(t *testing.T) {
	f := probed(t)
	f.s.transport = slow{f}
	if _, err := f.s.CompleteSetup(bg); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
}

// slow is a link whose writes end only with their context.
type slow struct{ *fake }

func (slow) Write(ctx context.Context, _ []byte) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestTheTimeoutErrorIsATimeoutForEveryone(t *testing.T) {
	var timeout interface{ Timeout() bool }
	if !errors.As(ErrTimeout, &timeout) || !timeout.Timeout() || !IsTimeout(ErrTimeout) || IsProtocol(ErrTimeout) || IsTimeout(ErrNotAMat) {
		t.Error("ErrTimeout")
	}
}
