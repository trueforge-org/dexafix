package bridgeclassic

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func fast() *Timings {
	return &Timings{Open: 100 * time.Millisecond, Write: 100 * time.Millisecond,
		Close: 100 * time.Millisecond, ScanStop: 100 * time.Millisecond}
}

type logged struct {
	mu    sync.Mutex
	lines []string
}

func (l *logged) logf(format string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, format)
}

func (l *logged) has(part string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.lines, func(s string) bool { return strings.Contains(s, part) })
}

type block struct {
	data []byte
	err  error
}

type fakeConn struct {
	blocks     chan block
	closed     chan struct{}
	closes     atomic.Int32
	closeErr   error
	closeHang  chan struct{} // non-nil: Close waits for it
	writeHang  bool          // Write waits until Close
	short      bool
	writeErr   error
	mu         sync.Mutex
	written    [][]byte
	writeBegan chan struct{} // non-nil: told when a write starts
}

func newConn() *fakeConn {
	return &fakeConn{blocks: make(chan block, 16), closed: make(chan struct{})}
}

func (f *fakeConn) Read(p []byte) (int, error) {
	select {
	case b := <-f.blocks:
		return copy(p, b.data), b.err
	case <-f.closed:
		return 0, errors.New("closed")
	}
}

func (f *fakeConn) Write(p []byte) (int, error) {
	if f.writeBegan != nil {
		f.writeBegan <- struct{}{}
	}
	if f.writeHang {
		<-f.closed
		return 0, errors.New("closed")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.written = append(f.written, p)
	if f.short {
		return len(p) - 1, nil
	}
	return len(p), f.writeErr
}

func (f *fakeConn) Close() error {
	f.closes.Add(1)
	close(f.closed)
	if f.closeHang != nil {
		<-f.closeHang
	}
	return f.closeErr
}

func (f *fakeConn) MaxWrite() int { return 516 }

type fakeRadio struct {
	devices []Device
	scan    func(ctx context.Context, found func(Device)) error
	open    func(ctx context.Context, address string) (Conn, error)
}

func (f *fakeRadio) Scan(ctx context.Context, found func(Device)) error {
	if f.scan != nil {
		return f.scan(ctx, found)
	}
	for _, d := range f.devices {
		found(d)
	}
	return nil
}

func (f *fakeRadio) Open(ctx context.Context, address string) (Conn, error) {
	return f.open(ctx, address)
}

const addr = "00:24:E4:01:02:03"

func rssi(n int) *int { return &n }

func collect(t *testing.T, b *Backend, ctx context.Context) ([]scale.Candidate, error) {
	t.Helper()
	var got []scale.Candidate
	err := b.Scan(ctx, func(c scale.Candidate) { got = append(got, c) })
	return got, err
}

func TestAScanListsScalesThatAreSeenPairedOrConnected(t *testing.T) {
	r := &fakeRadio{devices: []Device{
		{Address: "11:11:11:11:11:11", Name: "Headphones", Seen: true},
		{Address: "22:22:22:22:22:22", Name: "WS-30", Paired: true, RSSI: rssi(-1)},
		{Address: "33:33:33:33:33:33", Name: "ws50 test", Seen: true, RSSI: rssi(-40)},
		{Address: "00-24-e4-aa-bb-cc", Connected: true},
		{Address: "44:44:44:44:44:44", Name: "WS-30"}, // neither heard nor paired
	}}
	got, err := collect(t, &Backend{Radio: r}, context.Background())
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %+v", err, got)
	}
	want := []scale.Candidate{
		{DeviceID: "22:22:22:22:22:22", Name: "WS-30", ModelCandidate: "WBS03", Presence: "paired_only"},
		{DeviceID: "33:33:33:33:33:33", Name: "ws50 test", ModelCandidate: "WBS02", Presence: "seen"},
		{DeviceID: "00-24-e4-aa-bb-cc", Name: "Withings device", ModelCandidate: "WBS03", Presence: "connected"},
	}
	if got[1].RSSI == nil || *got[1].RSSI != -40 {
		t.Errorf("signal %v", got[1].RSSI)
	}
	got[1].RSSI = nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestAScanReportsADeviceAgainOnlyWhenItChanges(t *testing.T) {
	r := &fakeRadio{devices: []Device{
		{Address: addr, Seen: true, RSSI: rssi(-70)},
		{Address: addr, RSSI: rssi(-60)},
		{Address: addr, Name: "WS-50"},
		{Address: addr, Connected: true},
		{Address: "55:55:55:55:55:55", Seen: true}, // the name comes later
		{Address: "55:55:55:55:55:55", Name: "WS30"},
	}}
	got, err := collect(t, &Backend{Radio: r}, context.Background())
	if err != nil || len(got) != 4 {
		t.Fatalf("%v %+v", err, got)
	}
	if got[1].Name != "WS-50" || got[1].ModelCandidate != "WBS02" || got[1].Presence != "seen" || *got[1].RSSI != -60 {
		t.Errorf("%+v", got[1])
	}
	if got[2].Presence != "connected" || got[3].Presence != "seen" || got[3].Name != "WS30" {
		t.Errorf("%+v", got)
	}
}

func TestAScanEndsWithItsContext(t *testing.T) {
	t.Run("a radio that stops", func(t *testing.T) {
		r := &fakeRadio{scan: func(ctx context.Context, _ func(Device)) error { <-ctx.Done(); return ctx.Err() }}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		if _, err := collect(t, &Backend{Radio: r}, ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a radio that stops a little late", func(t *testing.T) {
		var freed atomic.Bool
		r := &fakeRadio{scan: func(ctx context.Context, _ func(Device)) error {
			<-ctx.Done()
			time.Sleep(10 * time.Millisecond)
			freed.Store(true)
			return nil
		}}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := collect(t, &Backend{Radio: r, Timings: &Timings{ScanStop: 5 * time.Second}}, ctx); err != nil || !freed.Load() {
			t.Fatal(err, freed.Load())
		}
	})
	t.Run("a radio that never returns", func(t *testing.T) {
		release, reported := make(chan struct{}), make(chan struct{})
		r := &fakeRadio{scan: func(_ context.Context, found func(Device)) error {
			<-release
			found(Device{Address: addr, Seen: true})
			close(reported)
			return nil
		}}
		log := &logged{}
		b := &Backend{Radio: r, Timings: fast(), Logf: log.logf}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var got atomic.Int32
		if err := b.Scan(ctx, func(scale.Candidate) { got.Add(1) }); err != nil || !log.has("still running") {
			t.Fatal(err)
		}
		close(release)
		<-reported
		if got.Load() != 0 {
			t.Error("a device was reported after the scan ended")
		}
	})
}

func TestAFailedScanSaysSo(t *testing.T) {
	broken := errors.New("no adapter")
	r := &fakeRadio{scan: func(context.Context, func(Device)) error { return broken }}
	if _, err := collect(t, &Backend{Radio: r}, context.Background()); !errors.Is(err, broken) {
		t.Fatal(err)
	}
}

func TestASilentInquiry(t *testing.T) {
	silent := func(devices ...Device) *fakeRadio {
		return &fakeRadio{scan: func(_ context.Context, found func(Device)) error {
			for _, d := range devices {
				found(d)
			}
			return ErrNoInquiry
		}}
	}
	t.Run("without devices is an error", func(t *testing.T) {
		if _, err := collect(t, &Backend{Radio: silent()}, context.Background()); !errors.Is(err, errSilent) {
			t.Fatal(err)
		}
	})
	t.Run("with paired devices lists them", func(t *testing.T) {
		log := &logged{}
		got, err := collect(t, &Backend{Radio: silent(Device{Address: addr, Paired: true}), Logf: log.logf}, context.Background())
		if err != nil || len(got) != 1 || !log.has("paired devices") {
			t.Fatal(err, got)
		}
	})
	t.Run("of a cancelled scan is nothing", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := collect(t, &Backend{Radio: silent()}, ctx); err != nil {
			t.Fatal(err)
		}
	})
}

// session is a connected link over a fake channel.
type session struct {
	t        *testing.T
	conn     *fakeConn
	link     scale.Transport
	log      *logged
	received chan []byte
	lost     chan struct{}
	losses   atomic.Int32
}

func connect(t *testing.T, conn *fakeConn) *session {
	t.Helper()
	s := &session{t: t, conn: conn, log: &logged{}, received: make(chan []byte, 16), lost: make(chan struct{}, 16)}
	b := &Backend{Radio: &fakeRadio{devices: []Device{{Address: addr, Seen: true}},
		open: func(context.Context, string) (Conn, error) { return conn, nil }}, Timings: fast(), Logf: s.log.logf}
	if _, err := collect(t, b, context.Background()); err != nil {
		t.Fatal(err)
	}
	link, err := b.Connect(context.Background(), addr, func(p []byte) { s.received <- p },
		func() { s.losses.Add(1); s.lost <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	s.link = link
	t.Cleanup(func() { _ = link.Close() })
	return s
}

func (s *session) waitLost() {
	s.t.Helper()
	select {
	case <-s.lost:
	case <-time.After(5 * time.Second):
		s.t.Fatal("the link was not reported lost")
	}
}

func TestEachBlockReadIsCopiedAndTheEndOfTheStreamDisconnects(t *testing.T) {
	for name, last := range map[string]error{"end of stream": io.EOF, "a broken stream": errors.New("reset")} {
		t.Run(name, func(t *testing.T) {
			conn := newConn()
			conn.blocks <- block{data: []byte("ab")}
			conn.blocks <- block{}
			conn.blocks <- block{data: []byte("cd"), err: last}
			s := connect(t, conn)
			if a, b := <-s.received, <-s.received; string(a) != "ab" || string(b) != "cd" {
				t.Fatalf("%q %q", a, b)
			}
			s.waitLost()
			if err := s.link.Close(); err != nil || conn.closes.Load() != 1 || s.losses.Load() != 1 {
				t.Fatal(err, conn.closes.Load(), s.losses.Load())
			}
			if s.log.has("serial connection closed") == errors.Is(last, io.EOF) {
				t.Error("log", s.log.lines)
			}
			if err := s.link.Write(context.Background(), []byte{1}); !errors.Is(err, errClosed) {
				t.Error(err)
			}
		})
	}
}

func TestAWriteSendsACopy(t *testing.T) {
	s := connect(t, newConn())
	data := []byte{1, 0}
	if err := s.link.Write(context.Background(), data); err != nil {
		t.Fatal(err)
	}
	data[0] = 9
	if len(s.conn.written) != 1 || s.conn.written[0][0] != 1 {
		t.Fatal(s.conn.written)
	}
	if s.link.MaxWrite() != 516 || s.link.Info() != (scale.TransportInfo{}) {
		t.Error(s.link.MaxWrite(), s.link.Info())
	}
}

func TestAFailedWriteClosesTheLinkAndSendsNothingAgain(t *testing.T) {
	broken := errors.New("broken pipe")
	for name, c := range map[string]struct {
		set  func(*fakeConn)
		want error
	}{
		"an error":    {func(f *fakeConn) { f.writeErr = broken }, broken},
		"short":       {func(f *fakeConn) { f.short = true }, io.ErrShortWrite},
		"no progress": {func(f *fakeConn) { f.writeHang = true }, context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			conn := newConn()
			c.set(conn)
			conn.closeErr = errors.New("close failed")
			s := connect(t, conn)
			if err := s.link.Write(context.Background(), []byte{1, 2}); !errors.Is(err, c.want) {
				t.Fatal(err)
			}
			s.waitLost()
			if conn.closes.Load() != 1 || len(conn.written) > 1 || !s.log.has("Closing the Classic") {
				t.Error(conn.closes.Load(), conn.written, s.log.lines)
			}
		})
	}
}

func TestWritesGoOneAtATime(t *testing.T) {
	conn := newConn()
	conn.writeHang, conn.writeBegan = true, make(chan struct{}, 4)
	s := connect(t, conn)
	first := make(chan error, 1)
	go func() { first <- s.link.Write(context.Background(), []byte{1}) }()
	<-conn.writeBegan
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.link.Write(ctx, []byte{2}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	waiting := make(chan error, 1)
	go func() { waiting <- s.link.Write(context.Background(), []byte{3}) }()
	if err := s.link.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-first; err == nil {
		t.Fatal("the write on a closed link succeeded")
	}
	if err := <-waiting; !errors.Is(err, errClosed) {
		t.Fatal(err)
	}
}

func TestAWriteOfAnEndedContextLeavesTheLinkOpen(t *testing.T) {
	s := connect(t, newConn())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Both the free slot and the ended context are ready: either way nothing is written.
	for range 20 {
		if err := s.link.Write(ctx, []byte{1}); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	if s.conn.closes.Load() != 0 || len(s.conn.written) != 0 {
		t.Fatal(s.conn.closes.Load(), s.conn.written)
	}
}

func TestCloseDoesNotWaitForASystemThatHangs(t *testing.T) {
	conn := newConn()
	conn.closeHang = make(chan struct{})
	t.Cleanup(func() { close(conn.closeHang) })
	s := connect(t, conn)
	if err := s.link.Close(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	s.waitLost()
}

func TestOnlyADeviceOfTheLastScanIsConnected(t *testing.T) {
	r := &fakeRadio{devices: []Device{{Address: addr, Seen: true}, {Address: "44:44:44:44:44:44", Name: "WS-30"}}}
	b := &Backend{Radio: r}
	ignore := func([]byte) {}
	try := func(id string) {
		t.Helper()
		if _, err := b.Connect(context.Background(), id, ignore, func() {}); !errors.Is(err, errScanAgain) {
			t.Fatal(id, err)
		}
	}
	try(addr) // no scan yet
	if _, err := collect(t, b, context.Background()); err != nil {
		t.Fatal(err)
	}
	try("44:44:44:44:44:44") // reported by the radio, but not listed
	r.devices = nil
	if _, err := collect(t, b, context.Background()); err != nil {
		t.Fatal(err)
	}
	try(addr)
}

func TestOpeningIsBounded(t *testing.T) {
	scanned := func(t *testing.T, open func(context.Context, string) (Conn, error), log *logged) *Backend {
		t.Helper()
		b := &Backend{Radio: &fakeRadio{devices: []Device{{Address: addr, Seen: true}}, open: open}, Timings: fast(), Logf: log.logf}
		if _, err := collect(t, b, context.Background()); err != nil {
			t.Fatal(err)
		}
		return b
	}
	try := func(b *Backend, ctx context.Context) error {
		_, err := b.Connect(ctx, addr, func([]byte) {}, func() {})
		return err
	}
	t.Run("a refusal is passed on", func(t *testing.T) {
		refused := errors.New("refused")
		b := scanned(t, func(context.Context, string) (Conn, error) { return nil, refused }, &logged{})
		if err := try(b, context.Background()); !errors.Is(err, refused) {
			t.Fatal(err)
		}
	})
	for name, closeErr := range map[string]error{"a late channel is closed": nil, "a late channel that does not close": errors.New("stuck")} {
		t.Run(name, func(t *testing.T) {
			conn, release, log := newConn(), make(chan struct{}), &logged{}
			conn.closeErr = closeErr
			b := scanned(t, func(context.Context, string) (Conn, error) { <-release; return conn, nil }, log)
			if err := try(b, context.Background()); !errors.Is(err, errNoAnswer) {
				t.Fatal(err)
			}
			close(release)
			<-conn.closed
			for deadline := time.Now().Add(5 * time.Second); closeErr != nil && !log.has("late Classic"); time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the failure was not logged")
				}
			}
		})
	}
	t.Run("cancelling is not a timeout", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		b := scanned(t, func(octx context.Context, _ string) (Conn, error) {
			cancel()
			<-octx.Done()
			return nil, octx.Err()
		}, &logged{})
		if err := try(b, ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}

func TestTheDefaultTimings(t *testing.T) {
	if got := (&Backend{}).timings(); got != DefaultTimings() || got.ScanStop >= 5*time.Second || got.Open < 85*time.Second {
		t.Fatalf("%+v", got)
	}
	(&Backend{}).logf("nothing")
}
