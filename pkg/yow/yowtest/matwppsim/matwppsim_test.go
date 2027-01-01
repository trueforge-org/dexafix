package matwppsim

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	password = "password123"
	key      = "0123456789abcdef0123456789ABCDEF"
)

// wire is a connection that records what the mat sends, and fails to send on demand.
type wire struct {
	net.Conn
	in, out bytes.Buffer
	fail    bool
	closed  bool
}

func (w *wire) Read(p []byte) (int, error) { return w.in.Read(p) }
func (w *wire) Close() error               { w.closed = true; return nil }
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

// bench is a mat with one link, driven frame by frame.
type bench struct {
	t      *testing.T
	m      *Mat
	w      *wire
	l      *link
	record *bytes.Buffer
}

func newBench(t *testing.T, o Options) *bench {
	t.Helper()
	record := &bytes.Buffer{}
	o.Record = record
	if o.PostFlashDelay == 0 {
		o.PostFlashDelay = time.Hour // tests call selfDisconnect themselves
	}
	m, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	w := &wire{}
	b := &bench{t: t, m: m, w: w, l: &link{m: m, c: w, locked: o.Linked}, record: record}
	t.Cleanup(b.l.HostDisconnected)
	return b
}

// reopen is the next connection to the same mat.
func (b *bench) reopen() {
	b.w = &wire{}
	b.l = &link{m: b.m, c: b.w, locked: b.m.State().Linked}
}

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

func (b *bench) ask(command uint16, payload []byte) reply {
	b.t.Helper()
	b.l.receive(frame(command, payload))
	got := b.replies()
	if len(got) != 1 {
		b.t.Fatalf("command %#x: %v", command, got)
	}
	return got[0]
}

func (b *bench) refused(command uint16, payload []byte, code int32) {
	b.t.Helper()
	r := b.ask(command, payload)
	v, ok := value(r.payload, tlvError)
	if r.command != cmdError || !ok || len(v) != 6 || binary.BigEndian.Uint16(v) != command || int32(binary.BigEndian.Uint32(v[2:])) != code {
		b.t.Fatalf("command %#x % x: %#x % x", command, payload, r.command, r.payload)
	}
}

func (b *bench) owner(data ...byte) []byte {
	b.t.Helper()
	r := b.ask(cmdOwner, tlv(tlvOwner, data))
	v, ok := value(r.payload, tlvOwner)
	if r.command != cmdOwner || !ok {
		b.t.Fatalf("owner % x: %#x % x", data, r.command, r.payload)
	}
	return v
}

func (b *bench) server(host string, mode byte) {
	b.t.Helper()
	b.owner(1, 2, 7, mode, byte(len(host)))
	for i := 0; i < len(host); i += 6 {
		piece := host[i:min(i+6, len(host))]
		b.owner(append([]byte{1, 3, 7, byte(i), byte(len(piece))}, piece...)...)
	}
	b.owner(1, 4, 7)
}

func join(ssid, pass string) []byte { return tlv(tlvWifi, append(text(ssid), text(pass)...)) }

func (b *bench) join(ssid, pass string) []byte {
	b.t.Helper()
	r := b.ask(cmdWifiJoin, join(ssid, pass))
	v, ok := value(r.payload, tlvWifiResult)
	if r.command != cmdWifiJoin || !ok || len(v) != 10+int(v[3]) {
		b.t.Fatalf("% x", r.payload)
	}
	return v
}

func account(id uint32, user, again string) []byte {
	data := append(binary.BigEndian.AppendUint32(nil, id), text(user)...)
	return append(tlv(tlvAccountUser, data), tlv(tlvAccountKey, text(again))...)
}

func start(size int) []byte {
	return tlv(tlvOTAStart, binary.BigEndian.AppendUint32([]byte{0}, uint32(size)))
}

func (b *bench) send(image []byte, size int) (commands []uint16) {
	for i := 0; i < len(image) && !b.l.isClosed(); i += size {
		b.l.receive(image[i:min(i+size, len(image))])
		for _, r := range b.replies() {
			commands = append(commands, r.command)
		}
	}
	return commands
}

func TestAFactoryMatTellsItsIdentityOnEitherLayout(t *testing.T) {
	for _, l := range GATTLayouts() {
		b := newBench(t, Options{Layout: l.Name})
		h := b.m.Hello()
		if h.Layout != l.Name || h.ServiceUUID != l.ServiceUUID || h.WPPProfile != l.WPPProfile || h.MaxWrite != 244 ||
			h.Name != "Sleep" || h.DeviceID != defaultMAC {
			t.Fatalf("%+v", h)
		}
		r := b.ask(cmdProbe, nil)
		data, ok := value(r.payload, tlvProbeReply)
		state, ok2 := value(r.payload, tlvFactoryState)
		if r.command != cmdProbe || !ok || !ok2 || !bytes.Equal(state, []byte{1}) ||
			!bytes.Contains(data, []byte(defaultSecret)) || !bytes.Contains(data, []byte(strings.ToLower(defaultMAC))) {
			t.Fatalf("% x", r.payload)
		}
		if m := b.ask(cmdMTU, nil); m.command != cmdMTU {
			t.Fatal(m)
		}
		b.refused(0x999, nil, errUnknownCommand)
	}
}

func TestALinkedMatOnlyChallenges(t *testing.T) {
	b := newBench(t, Options{Linked: true})
	r := b.ask(cmdProbe, nil)
	if _, ok := value(r.payload, tlvChallenge); r.command != cmdChallenge || !ok {
		t.Fatal(r)
	}
	b.refused(cmdWifiSaved, nil, errRejected)
}

func TestStockFirmwareHasNoOwnerTarget(t *testing.T) {
	b := newBench(t, Options{})
	b.refused(cmdOwner, tlv(tlvOwner, []byte{1, 5, 0}), errUnknownCommand)
}

func TestTheOwnerTargetIsWrittenAndReadInPieces(t *testing.T) {
	b := newBench(t, Options{Firmware: 129})
	if got := b.owner(1, 5, 0); !bytes.Equal(got, []byte{1, 5, 2, 0, 0}) {
		t.Fatalf("% x", got)
	}
	for mode, scheme := range []string{"http", "https"} {
		host := scheme + ".example.test"
		b.server(host, byte(mode))
		var read []byte
		for len(read) < len(host) {
			got := b.owner(1, 5, byte(len(read)))
			if !bytes.Equal(got[:5], []byte{1, 5, 0, byte(mode), byte(len(host))}) {
				t.Fatalf("% x", got)
			}
			read = append(read, got[5:]...)
		}
		if st := b.m.State(); string(read) != host || st.ServerHost != host || st.ServerScheme != scheme {
			t.Fatal(string(read), st)
		}
	}
	for _, bad := range [][]byte{{1, 5}, {2, 5, 0}, {1, 9, 0}, {1, 2, 1, 0, 0}, {1, 2, 1, 0, 49}, {1, 2, 1, 2, 4}, {1, 3, 1, 0, 1, 'a'}, {1, 4, 1}} {
		b.refused(cmdOwner, tlv(tlvOwner, bad), errRejected)
	}
	b.refused(cmdOwner, nil, errRejected)
}

func TestWifiScansJoinsAndFailsLikeTheFirmwareSays(t *testing.T) {
	b := newBench(t, Options{Firmware: 129, Networks: []WifiNetwork{
		{SSID: "Home", RSSI: -40, AuthFlags: 8, Password: password}, {SSID: "Guest", RSSI: -70, AuthFlags: 1},
	}})
	if r := b.ask(cmdWifiSaved, nil); len(r.payload) != 0 {
		t.Fatal(r)
	}
	b.l.receive(frame(cmdWifiScan, tlv(tlvScanRequest, []byte{0})))
	got := b.replies()
	if len(got) != 3 || len(got[2].payload) != 0 {
		t.Fatal(got)
	}
	if v, ok := value(got[0].payload, tlvWifiScanEntry); !ok || !bytes.Equal(v, []byte{4, 'H', 'o', 'm', 'e', 0xd8, 0, 8}) {
		t.Fatalf("% x", v)
	}
	b.refused(cmdWifiScan, nil, errRejected)

	codes := func(v []byte) []byte {
		n := int(v[3])
		return []byte{v[0], v[1], v[2], v[4+n], v[5+n]}
	}
	// No owner target yet: a build from 116 has nothing to look up.
	if got := codes(b.join("Home", password)); !bytes.Equal(got, []byte{0, 0, 1, 255, 255}) {
		t.Fatal(got)
	}
	b.server("192.0.2.7:8443", 1)
	for name, c := range map[string]struct {
		ssid, pass string
		want       []byte
	}{
		"no network": {"Elsewhere", password, []byte{3, 1, 255, 255, 255}},
		"wrong key":  {"Home", "wrong-password", []byte{2, 1, 255, 255, 255}},
	} {
		if got := codes(b.join(c.ssid, c.pass)); !bytes.Equal(got, c.want) {
			t.Fatal(name, got)
		}
	}
	if b.m.State().SSID != "" {
		t.Fatal("a failed join was saved")
	}
	v := b.join("Home", password)
	if !bytes.Equal(codes(v), []byte{0, 0, 0, 0, 0}) || !bytes.Equal(v[4:8], []byte{192, 0, 2, 7}) || binary.BigEndian.Uint32(v[10:]) != 0xffffffff {
		t.Fatalf("% x", v)
	}
	if st := b.m.State(); st.SSID != "Home" || st.Password != password {
		t.Fatal(st)
	}
	if r := b.ask(cmdWifiSaved, nil); r.command != cmdWifiSaved || len(r.payload) == 0 {
		t.Fatal(r)
	}
	for _, bad := range [][]byte{nil, text("Home"), append(text(""), text("x")...), append(append(text("a"), text("b")...), 0)} {
		b.refused(cmdWifiJoin, tlv(tlvWifi, bad), errRejected)
	}
	b.refused(cmdWifiJoin, nil, errRejected)
	for name, c := range map[string]struct {
		o    Options
		want []byte
	}{
		"dhcp":        {Options{DHCPFails: true}, []byte{0, 1, 255, 255, 255}},
		"lookup":      {Options{DNSFails: true}, []byte{0, 0, 1, 255, 255}},
		"unreachable": {Options{ServerUnreachable: true}, []byte{0, 0, 0, 1, 255}},
		"refused":     {Options{ServerRefuses: true}, []byte{0, 0, 0, 2, 255}},
		"unverified":  {Options{WifiSaveCode: 3}, []byte{0, 0, 0, 0, 3}},
		// Before 116 the factory name is looked up, so no owner target is needed for it.
		"105": {Options{Firmware: 105}, []byte{0, 0, 0, 0, 0}},
	} {
		if c.o.Firmware == 0 {
			c.o.Firmware = 129
		}
		other := newBench(t, c.o)
		if name != "105" {
			other.server("mat.example", 1)
		}
		if got := codes(other.join("HomeNet", password)); !bytes.Equal(got, c.want) {
			t.Fatal(name, got)
		}
	}
	stamped := newBench(t, Options{Firmware: 129, TrialStamp: 0x80000009})
	stamped.server("mat.example", 1)
	v = stamped.join("HomeNet", password)
	if !bytes.Equal(v[4:8], []byte{192, 0, 2, 10}) || binary.BigEndian.Uint32(v[10:]) != 0x80000009 {
		t.Fatalf("% x", v)
	}
}

func TestSetUpAccountRebootAndDisconnect(t *testing.T) {
	b := newBench(t, Options{})
	for _, bad := range [][]byte{nil, account(0, key, key), account(1, "", ""), account(1, key+"x", key+"x"), account(1, key, key[1:]),
		append(tlv(tlvAccountUser, []byte{0, 0, 0, 1, 9, 'a'}), tlv(tlvAccountKey, text("a"))...)} {
		b.refused(cmdAccountSecret, bad, errRejected)
	}
	if r := b.ask(cmdAccountSecret, account(3, key, key)); r.command != cmdAccountSecret {
		t.Fatal(r)
	}
	if r := b.ask(cmdComplete, nil); r.command != cmdComplete {
		t.Fatal(r)
	}
	b.refused(cmdReboot, nil, errRejected)
	restart := tlv(tlvRebootDelay, make([]byte, 4))
	if r := b.ask(cmdReboot, restart); r.command != cmdReboot || b.l.isClosed() || b.m.State().SetupComplete {
		t.Fatal("restart must be acknowledged without ending setup or closing the link", r)
	}
	b.refused(cmdDisconnect, []byte{1}, errRejected)
	if r := b.ask(cmdDisconnect, nil); r.command != cmdDisconnect || !b.l.isClosed() {
		t.Fatal(r)
	}
	b.l.receive(frame(cmdProbe, nil)) // the link is gone
	if len(b.replies()) != 0 {
		t.Fatal("answered on a closed link")
	}
	st := b.m.State()
	if st.UserID != 3 || st.AccountSecret != key || !st.Linked || !st.SetupComplete || st.Reboots != 0 {
		t.Fatalf("%+v", st)
	}
	other := newBench(t, Options{})
	if r := other.ask(cmdReboot, restart); r.command != cmdReboot || !other.l.isClosed() || other.m.State().Reboots != 1 {
		t.Fatal(r)
	}
	if said := b.record.String(); strings.Contains(said, key) || strings.Contains(said, defaultSecret) {
		t.Error(said)
	}
}

func TestAnUpdateIsAppliedOnlyWhenTheMatDisconnectsItself(t *testing.T) {
	image := bytes.Repeat([]byte("firmware"), 100) // 800 bytes: 8 chunks of 100
	b := newBench(t, Options{Window: 4})
	for _, bad := range [][]byte{nil, tlv(tlvOTAStart, []byte{1, 0, 0, 0, 1}), start(0), start(maxImage + 1)} {
		b.refused(cmdOTAStart, bad, errRejected)
	}
	r := b.ask(cmdOTAStart, start(len(image)))
	if r.command != cmdOTAStart || !bytes.Equal(r.payload, []byte{0, 0, 244, 4}) {
		t.Fatalf("% x", r.payload)
	}
	if got := b.send(image, 100); !slices.Equal(got, []uint16{cmdOTAAck, cmdOTAAck, cmdOTADone}) {
		t.Fatal(got)
	}
	if b.m.State().Firmware != 6201 {
		t.Fatal("applied before the mat rebooted")
	}
	b.l.selfDisconnect()
	b.l.selfDisconnect()
	b.l.HostDisconnected()
	if st := b.m.State(); st.Firmware != 129 || st.ImageSize != len(image) || !b.w.closed {
		t.Fatalf("%+v", st)
	}
	// A patched mat keeps its version unless told otherwise.
	if same := newBench(t, Options{Firmware: 105}); same.m.target != 105 {
		t.Fatal(same.m.target)
	}
}

func TestAnUpdateIsCancelledByWhateverEndsTheLinkEarly(t *testing.T) {
	image := make([]byte, 800)
	for name, c := range map[string]struct {
		o     Options
		after func(*bench)
		want  string
	}{
		"host leaves at once": {after: func(b *bench) { b.l.HostDisconnected(); b.l.selfDisconnect() }, want: "host disconnected"},
		"link lost":           {o: Options{Faults: Faults{DisconnectAfter: 300}}, want: "link lost"},
		"notify fails":        {want: "host disconnected"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, c.o)
			b.ask(cmdOTAStart, start(len(image)))
			if name == "notify fails" {
				b.w.fail = true
			}
			b.send(image, 100)
			if c.after != nil {
				c.after(b)
			}
			if b.m.State().Firmware != 6201 || !strings.Contains(b.record.String(), c.want) {
				t.Fatal(b.record.String())
			}
		})
	}
	t.Run("too many bytes", func(t *testing.T) {
		b := newBench(t, Options{})
		b.ask(cmdOTAStart, start(10))
		b.send(make([]byte, 11), 11)
		if !b.l.isClosed() || !strings.Contains(b.record.String(), "too many bytes") {
			t.Fatal(b.record.String())
		}
	})
	t.Run("host leaves during the transfer", func(t *testing.T) {
		b := newBench(t, Options{})
		b.ask(cmdOTAStart, start(len(image)))
		b.send(image[:100], 100)
		b.l.HostDisconnected()
		if !strings.Contains(b.record.String(), "host disconnected") {
			t.Fatal(b.record.String())
		}
	})
	t.Run("no self disconnect", func(t *testing.T) {
		b := newBench(t, Options{Faults: Faults{NoSelfDisconnect: true}})
		b.ask(cmdOTAStart, start(len(image)))
		b.send(image, 100)
		if b.l.timer != nil || b.l.pending == nil {
			t.Fatal("the mat reboots")
		}
	})
}

func TestFaults(t *testing.T) {
	newBench(t, Options{Faults: Faults{ErrorCommand: cmdProbe}}).refused(cmdProbe, nil, errRejected)
	if r := newBench(t, Options{Faults: Faults{WrongReplyCommand: cmdProbe}}).ask(cmdProbe, nil); r.command != cmdProbe|0x8000 {
		t.Fatal(r.command)
	}
	dropped := newBench(t, Options{Faults: Faults{DropCommand: cmdComplete}})
	dropped.l.receive(frame(cmdComplete, nil))
	if len(dropped.replies()) != 0 || dropped.m.State().SetupComplete {
		t.Fatal("the reply was sent or setup finished too soon")
	}
	if r := dropped.ask(cmdMTU, nil); r.command != cmdMTU {
		t.Fatal(r)
	}
	dropped.l.HostDisconnected()
	if !dropped.m.State().SetupComplete {
		t.Fatal("losing the link did not finish setup")
	}
	missing := newBench(t, Options{Window: 1, Faults: Faults{DropAck: 1}})
	missing.ask(cmdOTAStart, start(200))
	if got := missing.send(make([]byte, 200), 100); !slices.Equal(got, []uint16{cmdOTAAck, cmdOTADone}) {
		t.Fatal(got)
	}
	pieces := newBench(t, Options{Faults: Faults{Fragment: 3}})
	pieces.l.receive(frame(cmdMTU, nil))
	_, data, _ := readMessage(&pieces.w.out)
	if len(data) != 3 {
		t.Fatal(len(data))
	}
}

func TestFramesMayArriveInPiecesAndABadHeaderEndsTheLink(t *testing.T) {
	b := newBench(t, Options{})
	two := append(frame(cmdMTU, nil), frame(cmdMTU, nil)...)
	b.l.receive(two[:3])
	b.l.receive(two[3:7])
	b.l.receive(two[7:])
	if got := b.replies(); len(got) != 2 {
		t.Fatal(got)
	}
	b.l.receive(frame(cmdWifiJoin, []byte{1, 2})[:6])
	if len(b.replies()) != 0 || b.l.isClosed() {
		t.Fatal("a partial frame was handled")
	}
	for _, bad := range [][]byte{{2, 0, 1, 0, 0}, {1, 0, 1, 0xFF, 0xFF}} {
		b := newBench(t, Options{})
		b.l.receive(bad)
		if !b.l.isClosed() || b.w.out.Len() != 0 {
			t.Fatalf("% x was taken", bad)
		}
	}
	if _, ok := value([]byte{0, 1, 0, 9}, 1); ok {
		t.Fatal("a truncated value was read")
	}
}

func TestNewRefusesWhatIsNotAMat(t *testing.T) {
	for name, o := range map[string]Options{
		"layout": {Layout: "x"}, "mac": {MAC: "nope"}, "secret": {Secret: "nope"},
		"small mtu": {MTU: 22}, "large mtu": {MTU: 516}, "small window": {Window: -1}, "large window": {Window: 33},
	} {
		if m, err := New(o); err == nil || m != nil {
			t.Errorf("%s was accepted", name)
		}
	}
	m, err := New(Options{MAC: "aa:bb:cc:dd:ee:ff", Secret: "ffeeddccbbaa9988", Bootloader: 4, Target: 105, MTU: 23})
	if err != nil {
		t.Fatal(err)
	}
	if st := m.State(); st.MAC != "AA:BB:CC:DD:EE:FF" || st.Bootloader != 4 || st.Secret != "ffeeddccbbaa9988" ||
		m.target != 105 || m.Hello().MaxWrite != 20 || m.postFlashDelay != 501*time.Millisecond {
		t.Fatalf("%+v", st)
	}
	m.event("no record is kept") // and it does not panic
}

// broken is a listener that fails.
type broken struct{ net.Listener }

func (broken) Accept() (net.Conn, error) { return nil, errors.New("broken") }

func TestOverTCP(t *testing.T) {
	record := &bytes.Buffer{}
	m, err := New(Options{Record: record, PostFlashDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Serve(broken{}); err == nil || err.Error() != "broken" {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { done <- m.Serve(ln) }()
	dial := func(kind byte) net.Conn {
		t.Helper()
		c, err := net.Dial("tcp", ln.Addr().String())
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
		if err != nil || kind != msgHello || json.Unmarshal(data, &h) != nil || h != m.Hello() {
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
	if err := writeMessage(c, msgWrite, frame(cmdWifiSaved, nil)); err != nil {
		t.Fatal(err)
	}
	if kind, data, err := readMessage(c); err != nil || kind != msgNotify || !bytes.Equal(data, frame(cmdWifiSaved, nil)) {
		t.Fatal(kind, data, err)
	}
	_ = writeMessage(c, msgScan, nil) // only writes belong on a link
	closed(c)

	big := dial(msgConnect)
	hello(big)
	_, _ = big.Write([]byte{msgWrite, 0xFF, 0, 0, 0})
	closed(big)

	// an update: the mat drops the link itself and then runs the new version
	u := dial(msgConnect)
	hello(u)
	_ = writeMessage(u, msgWrite, frame(cmdOTAStart, start(10)))
	if _, _, err := readMessage(u); err != nil {
		t.Fatal(err)
	}
	_ = writeMessage(u, msgWrite, make([]byte, 10))
	if _, _, err := readMessage(u); err != nil {
		t.Fatal(err)
	}
	closed(u)
	if m.State().Firmware != 129 {
		t.Fatal("not updated")
	}

	open := dial(msgConnect)
	hello(open)
	_ = ln.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	closed(open)
	for _, line := range []string{`"event":"scan"`, `"event":"connect"`, `"event":"ota"`, `"event":"disconnect"`} {
		if !strings.Contains(record.String(), line) {
			t.Errorf("the record lacks %s: %s", line, record.String())
		}
	}

	// a client that is gone before the answer
	w := &wire{fail: true}
	_ = writeMessage(&w.in, msgConnect, nil)
	m.serveConn(w)
	if _, err := io.ReadAll(&w.in); err != nil {
		t.Fatal(err)
	}
}

func TestALinkedMatWithAKeyTakesASignIn(t *testing.T) {
	key := strings.Repeat("k", 32)
	const mac = "24:e4:2f:5a:00:01"
	answer := func(secret string) []byte {
		out := tlv(tlvProof, text(string(proof(challenge(), mac, secret))))
		return append(out, tlv(tlvChallenge, append(text(mac), text("ours")...))...)
	}
	for _, badProof := range []bool{false, true} {
		b := newBench(t, Options{Linked: true, AccountSecret: key, Faults: Faults{BadProof: badProof}})
		b.ask(cmdProbe, nil)
		b.refused(cmdChallenge, answer("wrong"), errSignIn)
		b.refused(cmdChallenge, nil, errSignIn)
		b.l.receive(frame(cmdChallenge, answer(key)))
		got := b.replies()
		if len(got) != 2 || got[0].command != cmdChallenge || got[1].command != cmdProbe {
			t.Fatal(got)
		}
		v, ok := value(got[0].payload, tlvProof)
		if !ok || bytes.Equal(v, text(string(proof([]byte("ours"), mac, key)))) == badProof {
			t.Fatalf("% x", v)
		}
		b.ask(cmdWifiSaved, nil)
	}
}

func TestAMatCanForgetOrSwapWhatItWasTold(t *testing.T) {
	b := newBench(t, Options{Faults: Faults{OtherKey: true, ForgetSettings: true}})
	key := []byte(strings.Repeat("k", 32))
	user := append(binary.BigEndian.AppendUint32(nil, 3), text(string(key))...)
	b.ask(cmdAccountSecret, append(tlv(tlvAccountUser, user), tlv(tlvAccountKey, text(string(key)))...))
	if st := b.m.State(); st.AccountSecret == string(key) || !st.Linked {
		t.Fatalf("%+v", st)
	}
	b.ask(cmdComplete, nil)
	b.l.HostDisconnected()
	if st := b.m.State(); st.Linked || st.AccountSecret != "" || !st.SetupComplete {
		t.Fatalf("%+v", st)
	}
}
