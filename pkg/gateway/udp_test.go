package gateway

import (
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRead struct {
	data []byte
	from netip.AddrPort
	err  error
}

// fakeConn hands out scripted reads. A read is taken only when the one before has been dealt with,
// so after sync() every earlier datagram has been counted or queued.
type fakeConn struct {
	reads  chan fakeRead
	closed chan struct{}
	closes atomic.Int32
	wrote  chan fakeRead
}

func newFakeConn() *fakeConn {
	return &fakeConn{reads: make(chan fakeRead), closed: make(chan struct{}), wrote: make(chan fakeRead, 1)}
}

func (c *fakeConn) ReadFromUDPAddrPort(p []byte) (int, netip.AddrPort, error) {
	select {
	case r := <-c.reads:
		return copy(p, r.data), r.from, r.err
	case <-c.closed:
		return 0, netip.AddrPort{}, net.ErrClosed
	}
}

func (c *fakeConn) WriteToUDPAddrPort(p []byte, to netip.AddrPort) (int, error) {
	c.wrote <- fakeRead{data: p, from: to}
	return len(p), nil
}

func (c *fakeConn) Close() error {
	if c.closes.Add(1) == 1 {
		close(c.closed)
	}
	return nil
}

func (c *fakeConn) send(from string, data string) {
	c.reads <- fakeRead{data: []byte(data), from: netip.MustParseAddrPort(from)}
}

// sync waits until the reader is done with everything sent before: the marker is too long to be
// accepted, and only the second one is taken after the first was counted.
func (c *fakeConn) sync(max int) {
	c.send("192.0.2.99:1", string(make([]byte, max+1)))
}

func serve(u *UDP, c PacketConn) chan error {
	done := make(chan error, 1)
	go func() { done <- u.Serve(c) }()
	return done
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
		panic("unreachable")
	}
}

func TestAUDPListenerHandsOnDatagramsOverARealSocketAndAnswersFromIt(t *testing.T) {
	ln, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan Datagram, 4)
	u := NewUDP(UDPOptions{Handle: func(d Datagram) { got <- d }, MaxDatagram: 8})
	done := serve(u, ln)
	client, err := net.DialUDP("udp", nil, ln.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	for _, m := range []string{"123456789", "hello"} {
		if _, err := client.Write([]byte(m)); err != nil {
			t.Fatal(err)
		}
	}
	d := receive(t, got)
	if string(d.Data) != "hello" || !d.From.Addr().Is4() {
		t.Fatalf("got %q from %v", d.Data, d.From)
	}
	if s := u.Stats(); s.TooLarge != 1 {
		t.Fatalf("stats %+v", s)
	}
	if err := u.Send(d.From, []byte("back")); err != nil {
		t.Fatal(err)
	}
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 16)
	n, err := client.Read(buf)
	if err != nil || string(buf[:n]) != "back" {
		t.Fatalf("read %q, %v", buf[:n], err)
	}
	u.Close()
	u.Close()
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestEachSourceAndAllTogetherAreRateLimited(t *testing.T) {
	got := make(chan Datagram, 16)
	u := NewUDP(UDPOptions{Handle: func(d Datagram) { got <- d }, MaxDatagram: 8,
		Rate: 0.001, Burst: 1, GlobalRate: 0.001, GlobalBurst: 3})
	c := newFakeConn()
	done := serve(u, c)
	c.send("192.0.2.1:1", "a")
	c.send("192.0.2.1:2", "same ip")
	c.send("[2001:db8::1]:1", "b")
	c.send("[2001:db8::2]:1", "same /64")
	c.send("[::ffff:192.0.2.2]:1", "c")
	c.send("192.0.2.3:1", "global")
	c.sync(8)
	c.sync(8)
	for _, want := range []string{"a", "b", "c"} {
		d := receive(t, got)
		if string(d.Data) != want {
			t.Fatalf("got %q, want %q", d.Data, want)
		}
		if want == "c" && d.From != netip.MustParseAddrPort("192.0.2.2:1") {
			t.Fatalf("not unmapped: %v", d.From)
		}
	}
	if s := u.Stats(); s.RateLimited != 3 {
		t.Fatalf("stats %+v", s)
	}
	u.Close()
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestAFullQueueDropsAndCloseLeavesTheQueuedUnhandled(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var handled atomic.Int32
	u := NewUDP(UDPOptions{MaxDatagram: 8, Queue: 1, Handle: func(Datagram) {
		if handled.Add(1) == 1 {
			close(started)
			<-release
		}
	}})
	c := newFakeConn()
	done := serve(u, c)
	c.send("192.0.2.1:1", "busy")
	receive(t, started)
	c.send("192.0.2.1:1", "queued")
	c.send("192.0.2.1:1", "dropped")
	c.sync(8)
	c.sync(8)
	if s := u.Stats(); s.QueueFull != 1 {
		t.Fatalf("stats %+v", s)
	}
	closed := make(chan struct{})
	go func() { u.Close(); close(closed) }()
	receive(t, c.closed)
	select {
	case <-closed:
		t.Fatal("Close did not wait for the handler")
	default:
	}
	close(release)
	receive(t, closed)
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
	if n := handled.Load(); n != 1 {
		t.Fatalf("handled %d", n)
	}
}

func TestAPanickingHandlerDoesNotStopTheListener(t *testing.T) {
	got := make(chan string, 1)
	u := NewUDP(UDPOptions{Handle: func(d Datagram) {
		if string(d.Data) == "boom" {
			panic("boom")
		}
		got <- string(d.Data)
	}})
	c := newFakeConn()
	done := serve(u, c)
	c.send("192.0.2.1:1", "boom")
	c.send("192.0.2.1:1", "after")
	if v := receive(t, got); v != "after" {
		t.Fatalf("got %q", v)
	}
	u.Close()
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestAReadErrorEndsServeAndClosesTheSocket(t *testing.T) {
	u := NewUDP(UDPOptions{Handle: func(Datagram) {}, Workers: 3})
	c := newFakeConn()
	done := serve(u, c)
	broken := errors.New("broken")
	c.reads <- fakeRead{err: broken}
	if err := receive(t, done); !errors.Is(err, broken) {
		t.Fatalf("got %v", err)
	}
	if c.closes.Load() != 1 {
		t.Fatal("not closed")
	}
	u.Close()
}

func TestAUDPListenerTakesOneSocketAndNoneAfterClose(t *testing.T) {
	u := NewUDP(UDPOptions{Handle: func(Datagram) {}})
	if err := u.Send(netip.MustParseAddrPort("192.0.2.1:1"), nil); !errors.Is(err, ErrNotServing) {
		t.Fatalf("got %v", err)
	}
	c := newFakeConn()
	done := serve(u, c)
	c.sync(DefaultMaxDatagram)
	if err := u.Serve(newFakeConn()); !errors.Is(err, errServing) {
		t.Fatalf("a second socket: %v", err)
	}
	u.Close()
	receive(t, done)

	for _, late := range []*UDP{u, NewUDP(UDPOptions{Handle: func(Datagram) {}})} {
		late.Close()
		after := newFakeConn()
		if err := late.Serve(after); err != nil || after.closes.Load() != 1 {
			t.Fatalf("Serve after Close: %v, closed %d times", err, after.closes.Load())
		}
	}
}
