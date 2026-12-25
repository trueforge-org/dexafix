package wppsim

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

// packet is one data packet of the serial stream.
func packet(data []byte) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{1, 1}, uint16(len(data))), data...)
}

// stream reads and forgets what was sent: the pieces and the bytes they make.
func (b *bench) stream() (sizes []int, out []byte) {
	b.t.Helper()
	for b.w.out.Len() > 0 {
		kind, data, err := readMessage(&b.w.out)
		if err != nil || kind != msgNotify {
			b.t.Fatalf("%c %v", kind, err)
		}
		sizes, out = append(sizes, len(data)), append(out, data...)
	}
	return
}

// serial sends one command in a serial packet and returns the frames of the answer.
func (b *bench) serial(command uint16, payload []byte) []reply {
	b.t.Helper()
	b.l.receive(packet(frame(command, payload)))
	_, stream := b.stream()
	var wpp []byte
	for len(stream) > 0 {
		if len(stream) < 4 || stream[0] != 1 || stream[1] != 1 {
			b.t.Fatalf("not a data packet: % x", stream)
		}
		n := int(binary.BigEndian.Uint16(stream[2:]))
		wpp, stream = append(wpp, stream[4:4+n]...), stream[4+n:]
	}
	var out []reply
	for len(wpp) > 0 {
		n := int(binary.BigEndian.Uint16(wpp[3:]))
		out = append(out, reply{binary.BigEndian.Uint16(wpp[1:]), wpp[5 : 5+n]})
		wpp = wpp[5+n:]
	}
	return out
}

// one is serial with exactly one answer.
func (b *bench) one(command uint16, payload []byte) reply {
	b.t.Helper()
	got := b.serial(command, payload)
	if len(got) != 1 {
		b.t.Fatalf("command %#x: %v", command, got)
	}
	return got[0]
}

func TestEveryClassicModelTellsWhoItIs(t *testing.T) {
	for _, c := range []struct {
		o                              Options
		name, candidate                string
		boot, stock, yow, hardware     int
		packet, window, ownerAfterward int
	}{
		{Options{Model: "WBS03"}, "WS-30", "WBS03", 15, 921, 102, 0, 252, 8, 1},
		{Options{Model: "WBS02"}, "Withings WS50", "WBS02", 12, 1721, 1023, 0, 252, 8, 1},
		{Options{Model: "WBS06", Classic: true}, "Body", "WBS03", 4, 551, 127, 0xFFFFFF, 512, 4, 1},
		{Options{Model: "WBS03", Classic: true}, "WS-30", "WBS03", 15, 921, 102, 0, 252, 8, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newBench(t, c.o)
			if h := b.s.Hello(); h != (Hello{DeviceID: defaultMAC, Name: c.name, RSSI: -52, ModelCandidate: c.candidate, MaxWrite: 516}) {
				t.Fatalf("%+v", h)
			}
			data, _ := value(b.one(cmdProbe, nil).payload, tlvProbeReply)
			data = data[4:]
			var texts []string
			var numbers []int
			for _, kind := range "tttntnnn" {
				if kind == 't' {
					s, rest, ok := lengthPrefixed(data)
					if !ok {
						t.Fatal("short probe")
					}
					texts, data = append(texts, s), rest
				} else {
					numbers, data = append(numbers, int(binary.BigEndian.Uint32(data))), data[4:]
				}
			}
			if texts[0] != c.name || numbers[0] != c.hardware || numbers[1] != c.boot || numbers[2] != c.stock || len(data) != 0 {
				t.Fatal(texts, numbers)
			}
			if b.s.target != c.yow || b.s.owner() {
				t.Fatal("stock firmware")
			}
			// neither the MTU exchange nor, on stock firmware, the server command is known
			for _, command := range []uint16{cmdMTU, cmdOwner} {
				if r := b.one(command, nil); r.command != cmdError {
					t.Fatalf("command %#x was answered with %#x", command, r.command)
				}
			}
			r := b.one(cmdOTAStart, startPayload(1000))
			if !bytes.Equal(r.payload, []byte{0, byte(c.packet >> 8), byte(c.packet), byte(c.window)}) {
				t.Fatalf("% x", r.payload)
			}
			// the image, in serial packets of the offered size
			image := make([]byte, 1000)
			for rest := image; len(rest) > 0; {
				n := min(c.packet, len(rest))
				b.l.receive(packet(rest[:n]))
				rest = rest[n:]
			}
			if st := b.s.State(); st.Firmware != c.yow || st.ImageSize != 1000 || !b.l.closed {
				t.Fatalf("%+v", st)
			}
			if b.s.owner() != (c.ownerAfterward == 1) {
				t.Fatal("YOW's firmware")
			}
		})
	}
}

func TestTheClassicServerAndWiFi(t *testing.T) {
	b := newBench(t, Options{Model: "WBS02", Firmware: 1023})
	server := func(data ...byte) []byte {
		t.Helper()
		r := b.one(cmdOwner, tlv(cmdOwner, data))
		v, ok := value(r.payload, cmdOwner)
		if r.command != cmdOwner || !ok {
			t.Fatalf("% x: %#x % x", data, r.command, r.payload)
		}
		return v
	}
	if got := server(1, 0, 0); !bytes.Equal(got, []byte{1, 0, 2, 0}) {
		t.Fatalf("% x", got)
	}
	host := "scales.example.com"
	if got := server(append([]byte{1, 1, byte(len(host))}, host...)...); !bytes.Equal(got, append([]byte{1, 1, 0, byte(len(host))}, host...)) {
		t.Fatalf("% x", got)
	}
	if got := server(1, 0, 0); !bytes.Equal(got, append([]byte{1, 0, 0, byte(len(host))}, host...)) {
		t.Fatalf("% x", got)
	}
	if st := b.s.State(); st.ServerHost != host || st.ServerScheme != "http" {
		t.Fatalf("%+v", st)
	}
	long := append([]byte{1, 1, 60}, strings.Repeat("a", 60)...)
	for _, bad := range [][]byte{nil, {1, 0}, {2, 0, 0}, {1, 0, 0, 0}, {1, 1, 0}, {1, 1, 2, 'a'}, long, {1, 5, 0}} {
		if r := b.one(cmdOwner, tlv(cmdOwner, bad)); r.command != cmdError {
			t.Fatalf("% x was taken", bad)
		}
	}
	if r := b.one(cmdReadWiFi, nil); len(r.payload) != 0 {
		t.Fatalf("% x", r.payload)
	}
	b.one(cmdJoinWiFi, tlv(tlvWiFi, append(text("Home"), text("wifi-password")...)))
	v, _ := value(b.one(cmdReadWiFi, nil).payload, tlvWiFi)
	if !bytes.Equal(v, append(text("Home"), text("wifi-password")...)) {
		t.Fatalf("% x", v)
	}
}

func TestTheSerialStreamIsCutAnywhere(t *testing.T) {
	b := newBench(t, Options{Model: "WBS03"})
	ask := packet(frame(cmdReadWiFi, nil))
	// the reset is echoed and drops a half received frame
	stream := append(packet(frame(cmdReadWiFi, nil)[:3]), 1, 0)
	stream = append(stream, ask...)
	for _, c := range stream {
		b.l.receive([]byte{c})
	}
	if _, got := b.stream(); !bytes.Equal(got, append([]byte{1, 0}, ask...)) {
		t.Fatalf("% x", got)
	}
	// a frame split over two packets
	f := frame(cmdReadWiFi, nil)
	b.l.receive(append(packet(f[:2]), packet(f[2:])...))
	if _, got := b.stream(); !bytes.Equal(got, ask) {
		t.Fatalf("% x", got)
	}
	for _, bad := range [][]byte{{2, 0}, {1, 2}, {1, 1, 0, 0}, {1, 1, 0xFF, 0xFF}} {
		b := newBench(t, Options{Model: "WBS03"})
		b.l.receive(bad)
		if !b.l.closed || b.w.out.Len() != 0 {
			t.Fatalf("% x was taken", bad)
		}
	}
}

func TestClassicFaults(t *testing.T) {
	t.Run("no reset echo", func(t *testing.T) {
		b := newBench(t, Options{Model: "WBS03", Faults: Faults{NoResetEcho: true}})
		b.l.receive([]byte{1, 0})
		if b.w.out.Len() != 0 || b.l.closed {
			t.Fatal("the reset was answered")
		}
	})
	t.Run("first probe unanswered", func(t *testing.T) {
		b := newBench(t, Options{Model: "WBS03", Faults: Faults{DropProbe: true}})
		if got := b.serial(cmdProbe, nil); len(got) != 0 {
			t.Fatal(got)
		}
		if r := b.one(cmdProbe, nil); r.command != cmdProbe {
			t.Fatal(r)
		}
	})
	t.Run("fragmented replies", func(t *testing.T) {
		b := newBench(t, Options{Model: "WBS03", Faults: Faults{Fragment: 3}})
		b.l.receive(packet(frame(cmdReadWiFi, nil)))
		sizes, got := b.stream()
		f := frame(cmdReadWiFi, nil)
		if !bytes.Equal(got, append(packet(f[:3]), packet(f[3:])...)) {
			t.Fatalf("% x", got)
		}
		for _, n := range sizes {
			if n > 3 {
				t.Fatal(sizes)
			}
		}
	})
	t.Run("a small write limit", func(t *testing.T) {
		b := newBench(t, Options{Model: "WBS06", Classic: true, MaxWrite: 512})
		if b.s.Hello().MaxWrite != 512 {
			t.Fatalf("%+v", b.s.Hello())
		}
		if r := b.one(cmdOTAStart, startPayload(1000)); binary.BigEndian.Uint16(r.payload[1:]) != 512 {
			t.Fatalf("% x", r.payload)
		}
	})
}

func TestNewRefusesWhatIsNotAClassicScale(t *testing.T) {
	for name, o := range map[string]Options{
		"classic Body Smart":   {Model: "WBS13", Classic: true},
		"MTU of a Classic":     {Model: "WBS03", MTU: 100},
		"write limit of an LE": {Model: "WBS06", MaxWrite: 100},
		"tiny write limit":     {Model: "WBS03", MaxWrite: 19},
		"large write limit":    {Model: "WBS03", MaxWrite: 517},
	} {
		if s, err := New(o); err == nil || s != nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestAClassicWriteIsMarkedInTheRecord(t *testing.T) {
	record := &bytes.Buffer{}
	s, err := New(Options{Model: "WBS03", Record: record})
	if err != nil {
		t.Fatal(err)
	}
	w := &wire{}
	_ = writeMessage(&w.in, msgConnect, nil)
	_ = writeMessage(&w.in, msgWrite, []byte{1, 0})
	s.serveConn(w)
	if !strings.Contains(record.String(), `{"event":"write","hex":"0100","ota":false,"serial":true}`) {
		t.Fatal(record.String())
	}
}
