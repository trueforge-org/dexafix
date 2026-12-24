package scale

import (
	"context"
	"encoding/binary"
	"sync"
	"testing"
	"time"
)

// probeOpts is the identity the fake scale answers with.
type probeOpts struct {
	name, mac, secret string
	boot, firmware    uint32
	hardware          uint32
}

func probeFor(model string) probeOpts {
	p := probeOpts{name: "WS-30", mac: "02:00:00:00:00:06", secret: "0123456789abcdef", boot: 15, firmware: 101, hardware: 0xffffff}
	if model == "WBS06" {
		p.name, p.boot, p.firmware = "Body", 4, 126
	}
	return p
}

func (p probeOpts) payload() []byte {
	var v []byte
	text := func(s string) { v = append(append(v, byte(len(s))), s...) }
	number := func(n uint32) { v = binary.BigEndian.AppendUint32(v, n) }
	number(0)
	text(p.name)
	text(p.mac)
	text(p.secret)
	number(p.hardware)
	text("test")
	number(p.boot)
	number(p.firmware)
	number(0xffffff)
	return EncodeTLV(0x101, v)
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func frame(command uint16, payload []byte) []byte { return must(Encode(command, payload)) }

func u16(n int) []byte { return binary.BigEndian.AppendUint16(nil, uint16(n)) }

// fake is a scale behind a Transport. It answers from within Write, in pieces of three bytes.
type fake struct {
	t        *testing.T
	session  *Session
	classic  bool
	maxWrite int
	info     TransportInfo
	probe    probeOpts

	mu           sync.Mutex
	sent         [][]byte
	ota          bool
	total, count int
	size         int
	window       int
	packet       int
	closed       bool

	// override answers a command instead of the default; returning false falls through.
	override func(Frame) bool
	// data handles an OTA chunk instead of the default.
	data     func(n int) error
	writeErr func(packet []byte) error
}

func fast() *Timings {
	t := DefaultTimings()
	t.ClassicResetWait, t.ClassicSettle, t.OTAPause, t.OTAPauseClassic = time.Millisecond, 0, 0, 0
	return &t
}

var testTime = time.Date(2026, 12, 24, 10, 0, 0, 123456000, time.UTC)

// newFake opens a session for the candidate model on a scale that identifies as that model.
func newFake(t *testing.T, candidate string, change ...func(*fake, *Options)) *fake {
	t.Helper()
	f := &fake{t: t, maxWrite: 512, probe: probeFor(candidate), packet: 64, window: 3}
	o := Options{Timings: fast(), Now: func() time.Time { return testTime }, TargetID: func() byte { return 7 }}
	for _, c := range change {
		c(f, &o)
	}
	s, err := New(candidate, o)
	if err != nil {
		t.Fatal(err)
	}
	f.session, f.classic = s, s.kind == "classic"
	s.Attach(f)
	return f
}

func (f *fake) MaxWrite() int       { return f.maxWrite }
func (f *fake) Info() TransportInfo { return f.info }
func (f *fake) Close() error {
	f.closed = true
	f.session.Disconnected()
	return nil
}

func (f *fake) Write(_ context.Context, packet []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, append([]byte{}, packet...))
	if f.writeErr != nil {
		if err := f.writeErr(packet); err != nil {
			return err
		}
	}
	if string(packet) == "\x01\x00" {
		f.session.Receive(packet)
		return nil
	}
	data := packet
	if f.classic {
		data = packet[4:]
	}
	if f.ota {
		f.total += len(data)
		f.count++
		if f.data != nil {
			return f.data(f.count)
		}
		if f.count%f.window == 0 {
			f.reply(frame(0x402, nil))
		}
		if f.total == f.size {
			f.reply(frame(0x403, nil))
		}
		return nil
	}
	var d Decoder
	frames, err := d.Feed(data)
	if err != nil || len(frames) != 1 {
		f.t.Errorf("not one frame: %x", packet)
		return nil
	}
	got := frames[0]
	if f.override != nil && f.override(got) {
		return nil
	}
	switch got.Command {
	case 0x101:
		f.reply(frame(0x101, f.probe.payload()))
	case 0x155:
		payload := EncodeTLV(0x990, u16(182))
		if f.info.WPPProfile == "WBS13" {
			payload = append(EncodeTLV(0x990, u16(512)), EncodeTLV(0x992, u16(182))...)
		}
		f.reply(frame(0x155, payload))
	case 0x401:
		value, err := got.Value(0x401)
		if err != nil {
			f.t.Error(err)
		}
		f.size, f.ota, f.count, f.total = int(binary.BigEndian.Uint32(value[1:])), true, 0, 0
		f.reply(frame(0x401, append(append([]byte{0}, u16(f.packet)...), byte(f.window))))
	default:
		f.reply(frame(got.Command, nil))
	}
	return nil
}

func (f *fake) reply(data []byte) {
	if f.classic {
		data = must(SerialPacket(data))
	}
	for len(data) > 0 {
		n := min(3, len(data))
		f.session.Receive(data[:n])
		data = data[n:]
	}
}

// answer replies to one command with fixed payloads, one per call (the last one repeats).
func (f *fake) answer(command uint16, payloads ...[]byte) {
	f.override = func(got Frame) bool {
		if got.Command != command {
			return false
		}
		f.reply(frame(command, payloads[0]))
		if len(payloads) > 1 {
			payloads = payloads[1:]
		}
		return true
	}
}

// commands lists the commands of the control frames written.
func (f *fake) commands() []uint16 {
	var out []uint16
	for _, p := range f.sent {
		if string(p) == "\x01\x00" {
			continue
		}
		if f.classic {
			p = p[4:]
		}
		var d Decoder
		frames, err := d.Feed(p)
		if err == nil && len(frames) == 1 {
			out = append(out, frames[0].Command)
		}
	}
	return out
}

func (f *fake) mustProbe() Identity {
	f.t.Helper()
	id, err := f.session.Probe(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

type progressStep struct {
	stage       string
	done, total int
}

func (f *fake) install(image []byte) ([]progressStep, error) {
	var steps []progressStep
	_, err := f.session.Install(context.Background(), image, func(stage string, done, total int) {
		steps = append(steps, progressStep{stage, done, total})
	})
	return steps, err
}

// profile sets the service pair and marks the link identity-only, and what the scale says.
func profile(wpp, name string, boot, firmware uint32) func(*fake, *Options) {
	return func(f *fake, _ *Options) {
		f.info = TransportInfo{WPPProfile: wpp, IdentityOnly: true}
		f.probe.name, f.probe.boot, f.probe.firmware = name, boot, firmware
	}
}

func identifies(model string, firmware uint32) func(*fake, *Options) {
	return func(f *fake, _ *Options) {
		f.probe = probeFor(model)
		f.probe.firmware = firmware
	}
}
