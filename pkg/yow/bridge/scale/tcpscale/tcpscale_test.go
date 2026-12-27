package tcpscale

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

var ctx = context.Background()

// serve runs handle for every connection of a simulator on a free port.
func serve(t *testing.T, handle func(request byte, conn net.Conn)) *Backend {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				if request, _, err := readMessage(conn); err == nil {
					handle(request, conn)
				}
			}()
		}
	}()
	return New(l.Addr().String())
}

func hello(conn net.Conn, id string) {
	rssi := -40
	b, _ := json.Marshal(Hello{DeviceID: id, Name: "Body", RSSI: &rssi, ModelCandidate: "WBS06", WPPProfile: "WBS06", IdentityOnly: true, MaxWrite: 182})
	_ = writeMessage(conn, 'H', b)
}

func scanned(t *testing.T, b *Backend) scale.Candidate {
	t.Helper()
	var found []scale.Candidate
	if err := b.Scan(ctx, func(c scale.Candidate) { found = append(found, c) }); err != nil || len(found) != 1 {
		t.Fatal(found, err)
	}
	return found[0]
}

func TestScanConnectWriteNotifyAndDisconnect(t *testing.T) {
	written := make(chan []byte, 1)
	b := serve(t, func(request byte, conn net.Conn) {
		hello(conn, "sim")
		if request != 'C' {
			return
		}
		kind, payload, err := readMessage(conn)
		if err != nil || kind != 'W' {
			return
		}
		written <- payload
		_ = writeMessage(conn, 'N', []byte("pong"))
		_, _ = io.Copy(io.Discard, conn)
	})
	c := scanned(t, b)
	if c.DeviceID != "sim" || c.Name != "Body" || *c.RSSI != -40 || c.ModelCandidate != "WBS06" || c.Presence != "seen" {
		t.Fatal(c)
	}
	got, gone := make(chan []byte, 1), make(chan struct{})
	link, err := b.Connect(ctx, "sim", func(p []byte) { got <- p }, func() { close(gone) })
	if err != nil {
		t.Fatal(err)
	}
	if link.MaxWrite() != 182 || link.Info() != (scale.TransportInfo{WPPProfile: "WBS06", IdentityOnly: true}) {
		t.Fatal(link.Info())
	}
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := link.Write(deadline, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	if string(<-written) != "ping" || string(<-got) != "pong" {
		t.Fatal("bytes")
	}
	done, stop := context.WithCancel(ctx)
	stop()
	if err := link.Write(done, []byte("x")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := link.Write(ctx, make([]byte, MaxMessage+1)); err == nil {
		t.Fatal("too large")
	}
	if err := link.Close(); err != nil {
		t.Fatal(err)
	}
	<-gone
	if err := link.Close(); err != nil {
		t.Fatal(err)
	}
	if err := link.Write(ctx, []byte("late")); err == nil {
		t.Fatal("written after close")
	}
}

func TestTheSimulatorCanDropTheLink(t *testing.T) {
	for name, send := range map[string]func(net.Conn){
		"closes":     func(net.Conn) {},
		"wrong type": func(c net.Conn) { _ = writeMessage(c, 'X', nil) },
		"too large":  func(c net.Conn) { _, _ = c.Write([]byte{'N', 0xff, 0, 0, 0}) },
		"cut short":  func(c net.Conn) { _, _ = c.Write([]byte{'N', 0, 0, 0, 9, 1}) },
	} {
		b := serve(t, func(request byte, conn net.Conn) {
			hello(conn, "sim")
			if request == 'C' {
				send(conn)
			}
		})
		scanned(t, b)
		gone := make(chan struct{})
		if _, err := b.Connect(ctx, "sim", func([]byte) { t.Error(name, "received") }, func() { close(gone) }); err != nil {
			t.Fatal(name, err)
		}
		select {
		case <-gone:
		case <-time.After(5 * time.Second):
			t.Fatal(name, "no disconnect")
		}
	}
}

func TestBadAnswersAreRefused(t *testing.T) {
	for want, answer := range map[string]func(net.Conn){
		"EOF":                func(net.Conn) {},
		"unexpected message": func(c net.Conn) { _ = writeMessage(c, 'N', nil) },
		"message too large":  func(c net.Conn) { _, _ = c.Write(binary.BigEndian.AppendUint32([]byte{'H'}, MaxMessage+1)) },
		"invalid character":  func(c net.Conn) { _ = writeMessage(c, 'H', []byte("x")) },
	} {
		b := serve(t, func(_ byte, conn net.Conn) { answer(conn) })
		if err := b.Scan(ctx, func(scale.Candidate) { t.Error("found") }); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(want, err)
		}
	}
}

func TestOnlyAScannedScaleConnects(t *testing.T) {
	id := "one"
	b := serve(t, func(request byte, conn net.Conn) {
		if request == 'C' {
			if id == "gone" {
				return
			}
			hello(conn, id)
			return
		}
		hello(conn, "one")
	})
	refused := func(device string) {
		t.Helper()
		if _, err := b.Connect(ctx, device, nil, nil); err == nil || err.Error() != "Scan again before connecting to this scale" {
			t.Fatal(err)
		}
	}
	refused("one") // no scan yet
	refused("")
	scanned(t, b)
	refused("two")
	id = "two" // another scale answers than the one seen
	refused("one")
	id = "gone"
	if _, err := b.Connect(ctx, "one", nil, nil); err == nil {
		t.Fatal("connected")
	}
}

func TestAScanEndsWithItsContext(t *testing.T) {
	stop, cancel := context.WithCancel(ctx)
	b := serve(t, func(_ byte, conn net.Conn) {
		cancel()
		_, _ = io.Copy(io.Discard, conn)
	})
	if err := b.Scan(stop, func(scale.Candidate) { t.Error("found") }); err != nil {
		t.Fatal(err)
	}
	// Nothing listens: an error, unless the scan is already over.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
	nobody := New(l.Addr().String())
	if err := nobody.Scan(ctx, nil); err == nil {
		t.Fatal("no error")
	}
	if err := nobody.Scan(stop, nil); err != nil {
		t.Fatal(err)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestAFailedWriteIsReported(t *testing.T) {
	if err := writeMessage(brokenWriter{}, 'S', nil); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeMessage(&b, 'S', []byte{1}); err != nil || !bytes.Equal(b.Bytes(), []byte{'S', 0, 0, 0, 1, 1}) {
		t.Fatal(b.Bytes(), err)
	}
}

func TestACancelledWriteDoesNotBlock(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	b := serve(t, func(request byte, conn net.Conn) {
		hello(conn, "sim")
		if request == 'C' {
			<-release // never read
		}
	})
	scanned(t, b)
	link, err := b.Connect(ctx, "sim", func([]byte) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = link.Close() })
	stop, cancel := context.WithCancel(ctx)
	time.AfterFunc(100*time.Millisecond, cancel)
	for err == nil {
		err = link.Write(stop, make([]byte, MaxMessage))
	}
}
