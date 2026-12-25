package wppsim

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// wire is a connection that records what the scale sends, and fails to send on demand.
type wire struct {
	net.Conn
	in   bytes.Buffer
	out  bytes.Buffer
	fail bool
}

func (w *wire) Read(p []byte) (int, error) { return w.in.Read(p) }
func (w *wire) Write(p []byte) (int, error) {
	if w.fail {
		return 0, errors.New("gone")
	}
	return w.out.Write(p)
}

type reply struct {
	command uint16
	payload []byte
}

// bench is a scale with one link, driven frame by frame.
type bench struct {
	t      *testing.T
	s      *Scale
	w      *wire
	l      *link
	record *bytes.Buffer
}

func newBench(t *testing.T, o Options) *bench {
	t.Helper()
	record := &bytes.Buffer{}
	o.Record = record
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	w := &wire{}
	return &bench{t: t, s: s, w: w, l: &link{s: s, c: w}, record: record}
}

// replies reads and forgets the frames sent so far.
func (b *bench) replies() []reply {
	b.t.Helper()
	var stream []byte
	for b.w.out.Len() > 0 {
		kind, data, err := readMessage(&b.w.out)
		if err != nil || kind != msgNotify {
			b.t.Fatalf("%c %v", kind, err)
		}
		stream = append(stream, data...)
	}
	var out []reply
	for len(stream) > 0 {
		n := int(binary.BigEndian.Uint16(stream[3:]))
		out = append(out, reply{binary.BigEndian.Uint16(stream[1:]), stream[5 : 5+n]})
		stream = stream[5+n:]
	}
	return out
}

// ask sends one command and returns the only reply.
func (b *bench) ask(command uint16, payload []byte) reply {
	b.t.Helper()
	b.l.receive(frame(command, payload))
	got := b.replies()
	if len(got) != 1 {
		b.t.Fatalf("command %#x: %v", command, got)
	}
	return got[0]
}

// refused checks that a command is answered with an error frame.
func (b *bench) refused(command uint16, payload []byte, code int32) {
	b.t.Helper()
	r := b.ask(command, payload)
	v, ok := value(r.payload, tlvError)
	if r.command != cmdError || !ok || len(v) != 6 || binary.BigEndian.Uint16(v) != command || int32(binary.BigEndian.Uint32(v[2:])) != code {
		b.t.Fatalf("command %#x % x: %#x % x", command, payload, r.command, r.payload)
	}
}

// probed reads the identity: name, MAC, secret, hardware, identifier, bootloader, firmware, rescue.
func (b *bench) probed() (name, mac, secret string, bootloader, firmware uint32) {
	b.t.Helper()
	data, ok := value(b.ask(cmdProbe, nil).payload, tlvProbeReply)
	if !ok {
		b.t.Fatal("no probe value")
	}
	data = data[4:]
	next := func() string {
		s, rest, ok := lengthPrefixed(data)
		if !ok {
			b.t.Fatal("short probe")
		}
		data = rest
		return s
	}
	number := func() uint32 {
		v := binary.BigEndian.Uint32(data)
		data = data[4:]
		return v
	}
	name, mac, secret = next(), next(), next()
	if number() != 0xFFFFFF {
		b.t.Fatal("hardware version")
	}
	next()
	bootloader, firmware = number(), number()
	if number() != 1 || len(data) != 0 {
		b.t.Fatal("trailing data")
	}
	return
}

func (b *bench) owner(data ...byte) []byte {
	b.t.Helper()
	r := b.ask(cmdOwner, tlv(cmdOwner, data))
	v, ok := value(r.payload, cmdOwner)
	if r.command != cmdOwner || !ok {
		b.t.Fatalf("owner % x: %#x % x", data, r.command, r.payload)
	}
	return v
}

func startPayload(size int) []byte {
	return tlv(cmdOTAStart, binary.BigEndian.AppendUint32([]byte{0}, uint32(size)))
}

func TestEveryModelProbesItsIdentityAndMTU(t *testing.T) {
	want := map[string]struct {
		name, service    string
		boot, stock, yow uint32
		identityOnly     bool
	}{
		"WBS13":  {"Body Smart", "WBS13", 2, 1311, 103, true},
		"WBS05":  {"Body+", "WBS05", 6, 1651, 100, true},
		"WBS05S": {"Body+", "WBS05S", 8, 171, 100, true},
		"WBS04":  {"Body Cardio", "WBS04", 12, 2231, 101, true},
		"WBS06":  {"Body", "WBS06", 4, 1181, 127, false},
	}
	for _, model := range Models[:5] { // the Bluetooth LE ones
		t.Run(model, func(t *testing.T) {
			w := want[model]
			b := newBench(t, Options{Model: strings.ToLower(model)})
			h := b.s.Hello()
			if h != (Hello{DeviceID: defaultMAC, Name: w.name, RSSI: -52, ModelCandidate: "WBS06", WPPProfile: w.service, IdentityOnly: w.identityOnly, MaxWrite: 244}) {
				t.Fatalf("%+v", h)
			}
			name, mac, secret, boot, firmware := b.probed()
			if name != w.name || mac != strings.ToLower(defaultMAC) || secret != defaultSecret || boot != w.boot || firmware != w.stock {
				t.Fatal(name, mac, secret, boot, firmware)
			}
			if b.s.target != int(w.yow) || b.s.owner() {
				t.Fatal("stock firmware")
			}
			// stock firmware has no server command
			b.refused(cmdOwner, tlv(cmdOwner, []byte{1, 5, 0}), errUnknownCommand)
			mtu := b.ask(cmdMTU, tlv(tlvMaxPacket, u16(512))).payload
			largest, _ := value(mtu, tlvMaxPacket)
			link, both := value(mtu, tlvPayload)
			if model == "WBS13" {
				if binary.BigEndian.Uint16(largest) != 512 || binary.BigEndian.Uint16(link) != 244 {
					t.Fatalf("% x", mtu)
				}
			} else if both || binary.BigEndian.Uint16(largest) != 244 {
				t.Fatalf("% x", mtu)
			}
			b.s.update(func(s *State) { s.Firmware = b.s.target })
			if !b.s.owner() {
				t.Fatal("YOW's firmware has the server command")
			}
		})
	}
}

func TestTheServerIsWrittenAndReadInPieces(t *testing.T) {
	b := newBench(t, Options{Model: "WBS13", Firmware: 103})
	if got := b.owner(1, 5, 0); !bytes.Equal(got, []byte{1, 5, 2, 0, 0}) {
		t.Fatalf("unset: % x", got)
	}
	for _, c := range []struct {
		scheme string
		mode   byte
	}{{"http", 0}, {"https", 1}} {
		host := c.scheme + ".example.test"
		check := func(op byte, got []byte) {
			t.Helper()
			if !bytes.Equal(got, []byte{1, op, 0, c.mode, 0}) {
				t.Fatalf("op %d: % x", op, got)
			}
		}
		check(2, b.owner(1, 2, 7, c.mode, byte(len(host))))
		for i := 0; i < len(host); i += 6 {
			piece := host[i:min(i+6, len(host))]
			check(3, b.owner(append([]byte{1, 3, 7, byte(i), byte(len(piece))}, piece...)...))
		}
		check(4, b.owner(1, 4, 7))
		var read []byte
		for len(read) < len(host) {
			got := b.owner(1, 5, byte(len(read)))
			if !bytes.Equal(got[:5], []byte{1, 5, 0, c.mode, byte(len(host))}) {
				t.Fatalf("% x", got)
			}
			read = append(read, got[5:]...)
		}
		if st := b.s.State(); string(read) != host || st.ServerHost != host || st.ServerScheme != c.scheme {
			t.Fatal(string(read), st)
		}
	}
	// an offset past the end is an empty piece
	if got := b.owner(1, 5, 200); len(got) != 5 {
		t.Fatalf("% x", got)
	}
	for name, data := range map[string][]byte{
		"short":                     {1, 5},
		"other version":             {2, 5, 0},
		"unknown operation":         {1, 9, 0},
		"empty host":                {1, 2, 1, 0, 0},
		"long host":                 {1, 2, 1, 0, 49},
		"unknown scheme":            {1, 2, 1, 2, 4},
		"piece without a write":     {1, 3, 1, 0, 1, 'a'},
		"store without a write":     {1, 4, 1},
		"begin with too much bytes": {1, 2, 1, 0, 4, 0},
	} {
		t.Run(name, func(t *testing.T) { b.t = t; b.refused(cmdOwner, tlv(cmdOwner, data), errRejected) })
	}
	b.t = t
	b.refused(cmdOwner, nil, errRejected)
	b.owner(1, 2, 3, 0, 4)
	b.refused(cmdOwner, tlv(cmdOwner, []byte{1, 3, 3, 2, 1, 'a'}), errRejected) // wrong offset
	b.refused(cmdOwner, tlv(cmdOwner, []byte{1, 4, 3}), errRejected)            // not complete

	// Body Cardio's first version and Body before 124 take http only
	for model, version := range map[string]int{"WBS04": 100, "WBS06": 123} {
		old := newBench(t, Options{Model: model, Firmware: version})
		old.refused(cmdOwner, tlv(cmdOwner, []byte{1, 2, 1, 1, 4}), errRejected)
	}
}

func TestWiFiTimeAndTheEndOfSetUp(t *testing.T) {
	b := newBench(t, Options{Model: "WBS05"})
	if r := b.ask(cmdReadWiFi, nil); r.command != cmdReadWiFi || len(r.payload) != 0 {
		t.Fatalf("% x", r.payload)
	}
	join := tlv(tlvWiFi, append(text("Home"), text("secret-pass")...))
	r := b.ask(cmdJoinWiFi, append(join, tlv(cmdComplete, nil)...))
	if v, _ := value(r.payload, tlvWiFiResult); r.command != cmdJoinWiFi || !bytes.Equal(v, []byte{0, 0}) {
		t.Fatalf("% x", r.payload)
	}
	stored, _ := value(b.ask(cmdReadWiFi, nil).payload, tlvWiFi)
	if !bytes.Equal(stored, []byte("\x04Home\x00")) {
		t.Fatalf("% x", stored)
	}
	for _, bad := range [][]byte{nil, text("Home"), append(text(""), text("x")...), append(append(text("a"), text("b")...), 0)} {
		b.refused(cmdJoinWiFi, tlv(tlvWiFi, bad), errRejected)
	}
	when := make([]byte, 16)
	binary.BigEndian.PutUint32(when, 1_800_000_000)
	binary.BigEndian.PutUint32(when[4:], 0xFFFFF1F0) // -3600
	if r := b.ask(cmdTime, tlv(cmdTime, when)); r.command != cmdTime {
		t.Fatal(r)
	}
	b.refused(cmdTime, tlv(cmdTime, when[:4]), errRejected)
	b.refused(0x999, nil, errUnknownCommand)
	if r := b.ask(cmdComplete, nil); r.command != cmdComplete || !b.l.closed {
		t.Fatal("set-up mode goes on")
	}
	st := b.s.State()
	if st.SSID != "Home" || st.Password != "secret-pass" || st.UTC != 1_800_000_000 || !st.SetupComplete {
		t.Fatalf("%+v", st)
	}
	for _, line := range []string{`"event":"wifi"`, `"goff":-3600`, `"event":"setup_complete"`, `"event":"refused"`} {
		if !strings.Contains(b.record.String(), line) {
			t.Errorf("the record lacks %s", line)
		}
	}
}

// send sends an image as a bridge does and returns the replies after the start.
func (b *bench) send(image []byte, size int) (commands []uint16) {
	for i := 0; i < len(image) && !b.l.closed; i += size {
		b.l.receive(image[i:min(i+size, len(image))])
		for _, r := range b.replies() {
			commands = append(commands, r.command)
		}
	}
	return commands
}

func TestAnUpdateIsAcknowledgedByWindowAndChangesTheVersion(t *testing.T) {
	image := bytes.Repeat([]byte("firmware"), 200) // 1600 bytes: 16 chunks of 100
	for model, want := range map[string][]uint16{
		"WBS13": {cmdOTAAck, cmdOTADone},            // window 15
		"WBS05": {cmdOTAAck, cmdOTAAck, cmdOTADone}, // window 8, the last one full
	} {
		b := newBench(t, Options{Model: model})
		r := b.ask(cmdOTAStart, startPayload(len(image)))
		if r.command != cmdOTAStart || len(r.payload) != 4 || r.payload[0] != 0 || binary.BigEndian.Uint16(r.payload[1:]) != 244 || int(r.payload[3]) != b.s.profile.window {
			t.Fatalf("% x", r.payload)
		}
		got := b.send(image, 100)
		if len(got) != len(want) {
			t.Fatalf("%s: %v", model, got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: %v", model, got)
			}
		}
		sum := sha256.Sum256(image)
		st := b.s.State()
		if !b.l.closed || st.Firmware != b.s.target || st.ImageSize != len(image) || st.ImageSHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("%+v", st)
		}
	}
	b := newBench(t, Options{Model: "WBS13"})
	for _, bad := range [][]byte{nil, tlv(cmdOTAStart, []byte{1, 0, 0, 0, 1}), startPayload(0), startPayload(maxImage + 1)} {
		b.refused(cmdOTAStart, bad, errRejected)
	}
	b.ask(cmdOTAStart, startPayload(10))
	b.send(make([]byte, 11), 11)
	if !b.l.closed || b.s.State().Firmware != 1311 {
		t.Fatal("too many bytes were taken")
	}
}

func TestFaults(t *testing.T) {
	t.Run("error frame", func(t *testing.T) {
		newBench(t, Options{Model: "WBS13", Faults: Faults{ErrorCommand: cmdProbe}}).refused(cmdProbe, nil, errRejected)
	})
	t.Run("wrong reply command", func(t *testing.T) {
		b := newBench(t, Options{Model: "WBS13", Faults: Faults{WrongReplyCommand: cmdProbe}})
		if r := b.ask(cmdProbe, nil); r.command != cmdProbe|0x8000 {
			t.Fatal(r.command)
		}
	})
	t.Run("unsupported identity", func(t *testing.T) {
		if _, _, _, boot, _ := newBench(t, Options{Model: "WBS13", Faults: Faults{Unsupported: true}}).probed(); boot != 99 {
			t.Fatal(boot)
		}
	})
	t.Run("fragmented notifications", func(t *testing.T) {
		b := newBench(t, Options{Model: "WBS13", Faults: Faults{Fragment: 3}})
		b.l.receive(frame(cmdReadWiFi, nil))
		var sizes []int
		for b.w.out.Len() > 0 {
			_, data, _ := readMessage(&b.w.out)
			sizes = append(sizes, len(data))
		}
		if len(sizes) != 2 || sizes[0] != 3 || sizes[1] != 2 {
			t.Fatal(sizes)
		}
	})
	t.Run("disconnect during an update", func(t *testing.T) {
		b := newBench(t, Options{Model: "WBS05", Faults: Faults{DisconnectAfter: 300}})
		b.ask(cmdOTAStart, startPayload(1000))
		if got := b.send(make([]byte, 1000), 100); !b.l.closed || len(got) != 0 || b.s.State().Firmware != 1651 {
			t.Fatal(got)
		}
	})
	t.Run("missing acknowledgment", func(t *testing.T) {
		b := newBench(t, Options{Model: "WBS05", Faults: Faults{DropAck: 1}})
		b.ask(cmdOTAStart, startPayload(2000))
		if got := b.send(make([]byte, 1700), 100); len(got) != 1 || got[0] != cmdOTAAck {
			t.Fatal(got)
		}
	})
}

func TestFramesMayArriveInPiecesAndABadHeaderEndsTheLink(t *testing.T) {
	b := newBench(t, Options{Model: "WBS13"})
	two := append(frame(cmdReadWiFi, nil), frame(cmdTime, nil)...)
	b.l.receive(two[:3])
	b.l.receive(two[3:7])
	b.l.receive(two[7:])
	if got := b.replies(); len(got) != 2 {
		t.Fatal(got)
	}
	b.l.receive(frame(cmdJoinWiFi, []byte{1, 2})[:6])
	if len(b.replies()) != 0 || b.l.closed {
		t.Fatal("a partial frame was handled")
	}
	for _, bad := range [][]byte{{2, 0, 1, 0, 0}, {1, 0, 1, 0xFF, 0xFF}} {
		b := newBench(t, Options{Model: "WBS13"})
		b.l.receive(bad)
		if !b.l.closed || b.w.out.Len() != 0 {
			t.Fatalf("% x was taken", bad)
		}
	}
	gone := newBench(t, Options{Model: "WBS13"})
	gone.w.fail = true
	gone.l.receive(frame(cmdReadWiFi, nil))
	if !gone.l.closed {
		t.Fatal("the link stays after a failed notification")
	}
	if _, ok := value([]byte{0, 1, 0, 9}, 1); ok {
		t.Fatal("a truncated value was read")
	}
}

func TestNewRefusesWhatIsNotAScale(t *testing.T) {
	for name, o := range map[string]Options{
		"model":     {Model: "WS30"},
		"mac":       {Model: "WBS13", MAC: "nope"},
		"secret":    {Model: "WBS13", Secret: "nope"},
		"small mtu": {Model: "WBS13", MTU: 22},
		"large mtu": {Model: "WBS13", MTU: 516},
	} {
		if s, err := New(o); err == nil || s != nil {
			t.Errorf("%s was accepted", name)
		}
	}
	s, err := New(Options{Model: "WBS13", MAC: "aa:bb:cc:dd:ee:ff", Secret: "ffeeddccbbaa9988", Firmware: 100, Target: 102, MTU: 23})
	if err != nil {
		t.Fatal(err)
	}
	if st := s.State(); st.MAC != "AA:BB:CC:DD:EE:FF" || st.Firmware != 100 || s.target != 102 || s.Hello().MaxWrite != 20 {
		t.Fatalf("%+v", st)
	}
	s.event("no record is kept") // and it does not panic
}

// broken is a listener that fails.
type broken struct{ net.Listener }

func (broken) Accept() (net.Conn, error) { return nil, errors.New("broken") }

func TestOverTCP(t *testing.T) {
	record := &bytes.Buffer{}
	s, err := New(Options{Model: "WBS13", Record: record})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Serve(broken{}); err == nil || err.Error() != "broken" {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { done <- s.Serve(l) }()
	dial := func(kind byte) net.Conn {
		t.Helper()
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		if err := writeMessage(c, kind, nil); err != nil {
			t.Fatal(err)
		}
		return c
	}
	hello := func(c net.Conn) {
		t.Helper()
		kind, data, err := readMessage(c)
		var h Hello
		if err != nil || kind != msgHello || json.Unmarshal(data, &h) != nil || h != s.Hello() {
			t.Fatal(kind, string(data), err)
		}
	}
	closed := func(c net.Conn) {
		t.Helper()
		if _, _, err := readMessage(c); err == nil {
			t.Fatal("the connection is open")
		}
	}
	scan := dial(msgScan)
	hello(scan)
	closed(scan)
	closed(dial('?'))

	c := dial(msgConnect)
	hello(c)
	if err := writeMessage(c, msgWrite, frame(cmdReadWiFi, nil)); err != nil {
		t.Fatal(err)
	}
	if kind, data, err := readMessage(c); err != nil || kind != msgNotify || !bytes.Equal(data, frame(cmdReadWiFi, nil)) {
		t.Fatal(kind, data, err)
	}
	_ = writeMessage(c, msgScan, nil) // only writes belong on a link
	closed(c)

	big := dial(msgConnect)
	hello(big)
	_, _ = big.Write([]byte{msgWrite, 0xFF, 0, 0, 0})
	closed(big)

	open := dial(msgConnect)
	hello(open)
	_ = l.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	closed(open)
	for _, line := range []string{`"event":"scan"`, `"event":"connect"`, `"event":"write","hex":"0101040000","ota":false`, `"event":"disconnect"`} {
		if !strings.Contains(record.String(), line) {
			t.Errorf("the record lacks %s: %s", line, record.String())
		}
	}

	// a bridge that is gone before the answer
	w := &wire{fail: true}
	_ = writeMessage(&w.in, msgConnect, nil)
	s.serveConn(w)
	if _, err := io.ReadAll(&w.in); err != nil {
		t.Fatal(err)
	}
}
