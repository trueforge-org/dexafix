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
)

type fakeMac struct {
	inquiry []MacEvent
	seconds int
	stopped bool

	address string
	channel *fakeChannel
	start   []MacEvent // reported by Channel
}

func (m *fakeMac) Inquiry(seconds int, report func(MacEvent)) func() {
	m.seconds = seconds
	for _, e := range m.inquiry {
		report(e)
	}
	return func() { m.stopped = true }
}

func (m *fakeMac) Channel(address string, report func(MacEvent)) MacChannel {
	m.address = address
	m.channel.report = report
	for _, e := range m.start {
		report(e)
	}
	return m.channel
}

type fakeChannel struct {
	report func(MacEvent)
	onPoll func(n int)
	write  func(p []byte)

	mu     sync.Mutex
	polls  int
	closes int
}

func (c *fakeChannel) Poll() {
	c.mu.Lock()
	c.polls++
	n := c.polls
	c.mu.Unlock()
	if c.onPoll != nil {
		c.onPoll(n)
	}
}

func (c *fakeChannel) Write(p []byte) {
	if c.write != nil {
		c.write(p)
	}
}

func (c *fakeChannel) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closes++
}

func (c *fakeChannel) closeCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closes
}

func macFast() *MacTimings {
	return &MacTimings{Poll: time.Millisecond, Service: 50 * time.Millisecond, Open: time.Second}
}

func TestMacScanReportsDevicesUntilTheInquiryIsDone(t *testing.T) {
	mac := &fakeMac{inquiry: []MacEvent{
		{Kind: MacDevice, Device: Device{Address: "00-24-e4-00-00-01", Paired: true}},
		{Kind: MacHeard},
		{Kind: MacInquiryDone},
	}}
	var found []string
	err := (&IOBluetooth{Mac: mac}).Scan(context.Background(), func(d Device) { found = append(found, d.Address) })
	if err != nil || !slices.Equal(found, []string{"00-24-e4-00-00-01"}) || mac.seconds != 48 || !mac.stopped {
		t.Fatalf("err %v, found %v, seconds %d, stopped %v", err, found, mac.seconds, mac.stopped)
	}
}

func TestMacScanFailures(t *testing.T) {
	for _, c := range []struct {
		event MacEvent
		want  string
	}{
		{MacEvent{Kind: MacInquiryDone, Status: 5}, "Classic inquiry failed (5)"},
		{MacEvent{Kind: MacFailed, Message: "Turn on Bluetooth"}, "Turn on Bluetooth"},
	} {
		err := (&IOBluetooth{Mac: &fakeMac{inquiry: []MacEvent{c.event}}}).Scan(context.Background(), func(Device) {})
		if err == nil || err.Error() != c.want {
			t.Errorf("got %v, want %q", err, c.want)
		}
	}
}

func TestMacScanThatEndsWithItsContext(t *testing.T) {
	for name, c := range map[string]struct {
		events []MacEvent
		want   error
	}{
		"silent": {nil, ErrNoInquiry},
		"heard":  {[]MacEvent{{Kind: MacHeard}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			mac := &fakeMac{inquiry: c.events}
			err := (&IOBluetooth{Mac: mac}).Scan(ctx, func(Device) {})
			if !errors.Is(err, c.want) || mac.seconds != 1 {
				t.Fatalf("err %v, seconds %d", err, mac.seconds)
			}
		})
	}
}

func open(t *testing.T, ch *fakeChannel) Conn {
	t.Helper()
	mac := &fakeMac{channel: ch}
	ch.onPoll = func(n int) {
		switch n {
		case 1:
			ch.report(MacEvent{Kind: MacOpening})
		case 2:
			ch.report(MacEvent{Kind: MacOpened, MTU: 672})
		}
	}
	conn, err := (&IOBluetooth{Mac: mac, Timings: macFast()}).Open(context.Background(), "aa")
	if err != nil || mac.address != "aa" || conn.MaxWrite() != 672 {
		t.Fatalf("open: %v", err)
	}
	ch.onPoll = nil
	return conn
}

func TestMacChannelReadsInOrderAndEnds(t *testing.T) {
	ch := &fakeChannel{}
	conn := open(t, ch)
	ch.report(MacEvent{Kind: MacData})
	ch.report(MacEvent{Kind: MacData, Data: []byte("abc")})
	ch.report(MacEvent{Kind: MacData, Data: []byte("d")})
	ch.report(MacEvent{Kind: MacClosed})
	ch.report(MacEvent{Kind: MacData, Data: []byte("late")})
	ch.report(MacEvent{Kind: MacFailed, Message: "later"})
	var got []string
	p := make([]byte, 2)
	for {
		n, err := conn.Read(p)
		if err != nil {
			if err != io.EOF {
				t.Fatal(err)
			}
			break
		}
		got = append(got, string(p[:n]))
	}
	if !slices.Equal(got, []string{"ab", "c", "d"}) {
		t.Fatalf("read %q", got)
	}
	if _, err := conn.Write([]byte("x")); err != errClosed {
		t.Fatalf("write after the end: %v", err)
	}
}

func TestMacChannelReadWaitsForDataAndClose(t *testing.T) {
	ch := &fakeChannel{}
	conn := open(t, ch)
	go func() {
		time.Sleep(10 * time.Millisecond)
		ch.report(MacEvent{Kind: MacData, Data: []byte("a")})
	}()
	p := make([]byte, 4)
	if n, err := conn.Read(p); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	go func() {
		time.Sleep(10 * time.Millisecond)
		_ = conn.Close()
		_ = conn.Close()
	}()
	if _, err := conn.Read(p); err != io.EOF {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("x")); err != errClosed || ch.closeCount() != 1 {
		t.Fatal(err, ch.closeCount())
	}
}

func TestMacChannelWrites(t *testing.T) {
	ch := &fakeChannel{}
	conn := open(t, ch)
	ch.report(MacEvent{Kind: MacWritten, Status: 9}) // of an older write
	ch.report(MacEvent{Kind: MacWritten, Status: 9})
	ch.write = func([]byte) { ch.report(MacEvent{Kind: MacWritten}) }
	if n, err := conn.Write([]byte("ab")); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	ch.write = func([]byte) { ch.report(MacEvent{Kind: MacWritten, Status: 7}) }
	if _, err := conn.Write([]byte("ab")); err == nil || !strings.Contains(err.Error(), "status 7") {
		t.Fatal(err)
	}
	ch.write = func([]byte) { go func() { _ = conn.Close() }() }
	if _, err := conn.Write([]byte("ab")); err != errClosed {
		t.Fatal(err)
	}
}

func TestMacWriteThatNeverCompletesEndsWithTheChannel(t *testing.T) {
	ch := &fakeChannel{}
	conn := open(t, ch)
	ch.write = func([]byte) { ch.report(MacEvent{Kind: MacClosed}) }
	if _, err := conn.Write([]byte("ab")); err != errClosed {
		t.Fatal(err)
	}
}

func TestMacOpenFailures(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, c := range map[string]struct {
		ctx    context.Context
		events []MacEvent
		want   string
	}{
		"failed":             {context.Background(), []MacEvent{{Kind: MacFailed, Message: "SDP query failed (3)"}}, "SDP query failed (3)"},
		"closed":             {context.Background(), []MacEvent{{Kind: MacClosed}}, "closed while connecting"},
		"closed when opened": {context.Background(), []MacEvent{{Kind: MacOpened}, {Kind: MacClosed}}, "EOF"},
		"cancelled":          {cancelled, nil, "canceled"},
		"too slow":           {context.Background(), nil, "did not open in time"},
	} {
		t.Run(name, func(t *testing.T) {
			ch := &fakeChannel{}
			b := &IOBluetooth{Mac: &fakeMac{channel: ch, start: c.events}, Timings: macFast()}
			_, err := b.Open(c.ctx, "aa")
			if err == nil || !strings.Contains(err.Error(), c.want) || ch.closeCount() != 1 {
				t.Fatalf("err %v, closes %d", err, ch.closeCount())
			}
		})
	}
}

func TestMacDefaults(t *testing.T) {
	if (&IOBluetooth{}).timings() != DefaultMacTimings() || (&macConn{}).MaxWrite() != 127 {
		t.Fatal("defaults")
	}
}
