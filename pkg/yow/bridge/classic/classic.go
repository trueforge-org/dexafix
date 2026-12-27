// Package bridgeclassic is the Go translation of YourOwnWeigh's Bluetooth Classic transports
// (bridge/src/yow_bridge/transports/classic_linux.py and classic_macos.py): which devices of a
// discovery are scales, how one is connected, and how its serial stream is read, written and closed.
// It drives no radio itself: Backend does so over the small Radio and Conn interfaces, which the
// program in bridge/ implements with the calls of each system. So the order of the steps, the waits
// and the clean-up are the same everywhere and are tested here, without Bluetooth.
package bridgeclassic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Radio is the Bluetooth Classic of a system.
type Radio interface {
	// Scan runs an inquiry and reports the remembered and connected devices too, until ctx ends
	// (its deadline, if any, is the length asked for) or there is nothing more to report. It need
	// not filter: every device may be reported, and again whenever something about it changes.
	// It should return soon after ctx ends, once the radio is free; a call that cannot be
	// interrupted is left behind, and Open or another Scan may then run while it finishes.
	Scan(ctx context.Context, found func(Device)) error
	// Open looks up the Serial Port service of a device that Scan reported (SDP) and opens its
	// RFCOMM channel. ctx bounds the opening only, not the life of the Conn.
	Open(ctx context.Context, address string) (Conn, error)
}

// Conn is an open RFCOMM channel. Read and Write are each called from one goroutine at a time, and
// Close may be called while either waits: it must make both return.
type Conn interface {
	// Read blocks until there are bytes. It returns io.EOF when the scale closed the channel.
	Read(p []byte) (int, error)
	// Write sends all of p, or fails. It is given at most MaxWrite bytes.
	Write(p []byte) (int, error)
	// Close ends the channel and whatever was set up for it. It is called once.
	Close() error
	// MaxWrite is the biggest packet one Write takes: 516 for a stream the system splits itself,
	// else what the channel negotiated.
	MaxWrite() int
}

// Device is what a system knows of a device during a scan.
type Device struct {
	Address string // what Open takes, and the device id of the bridge
	Name    string // "" when the device told none
	RSSI    *int   // nil when the system tells none
	// Seen: this inquiry heard it. A remembered pairing is not presence.
	Seen, Paired, Connected bool
}

// ErrNoInquiry is what Scan returns when the inquiry never answered at all, as macOS does without
// the Bluetooth permission. The remembered devices stay usable.
var ErrNoInquiry = errors.New("the Classic inquiry did not respond")

// Timings are how long each call of the system may take. No platform library can be trusted to
// return.
type Timings struct {
	Open     time.Duration // for the service lookup and the channel
	Write    time.Duration // for one write
	Close    time.Duration
	ScanStop time.Duration // for a scan to end after its context did
}

// DefaultTimings returns the timings. YOW gives a service lookup 25 s and the channel 60 s (a first
// open of WBS06 v551 took over 25 s), and a write 30 s. ScanStop stays below the 5 s the agent
// waits for a scan to end when a connect arrives.
func DefaultTimings() Timings {
	return Timings{Open: 90 * time.Second, Write: 30 * time.Second, Close: 10 * time.Second, ScanStop: 3 * time.Second}
}

const unnamed = "Withings device"

var (
	errScanAgain = &scale.Error{Kind: scale.ValueError, Message: "Scan again before connecting to this scale"}
	errNoAnswer  = &scale.Error{Kind: scale.ConnectionError,
		Message: "The scale did not answer; put it back in setup mode, scan and connect again"}
	errSilent = &scale.Error{Kind: scale.ConnectionError,
		Message: "Classic discovery did not respond. Check that Bluetooth is on and this program may use it, then retry."}
	errClosed = &scale.Error{Kind: scale.ConnectionError, Message: "RFCOMM channel is closed"}
)

// Backend is the scale.Backend of a Radio. It holds the devices of its last scan: a new scan forgets
// them, and only they can be connected.
type Backend struct {
	Radio   Radio
	Timings *Timings // nil: DefaultTimings
	Logf    func(format string, args ...any)

	mu   sync.Mutex
	last *scan
}

var _ scale.Backend = (*Backend)(nil)

func (b *Backend) timings() Timings {
	if b.Timings != nil {
		return *b.Timings
	}
	return DefaultTimings()
}

func (b *Backend) logf(format string, args ...any) {
	if b.Logf != nil {
		b.Logf(format, args...)
	}
}

// scan is what one call of Scan learnt. A radio that was left behind may still report into it, which
// does nothing once it is over.
type scan struct {
	mu      sync.Mutex
	over    bool
	devices map[string]*known
	listed  int // the devices reported as candidates
}

type known struct {
	name     string
	seen     bool
	rssi     *int
	reported *scale.Candidate // nil until it is a candidate
}

// isScale reports whether a device may be a scale: by its name, or by an address of Withings.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#scale_candidate
func isScale(address, name string) bool {
	if _, ok := scale.ClassicModel(name); ok {
		return true
	}
	return strings.HasPrefix(strings.ReplaceAll(strings.ToUpper(address), "-", ":"), "00:24:E4:")
}

// report merges what is new of a device and passes it on when it is, or becomes, another candidate.
// Only a device that was heard, is paired or is connected is listed.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_macos.py#Backend.remember
func (s *scan) report(d Device, found func(scale.Candidate)) {
	// found is called under the lock, so that nothing is reported after Scan returned.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return
	}
	k := s.devices[d.Address]
	if k == nil {
		k = &known{}
		s.devices[d.Address] = k
	}
	if d.Name != "" {
		k.name = d.Name
	}
	if d.RSSI != nil {
		k.rssi = d.RSSI
	}
	k.seen = k.seen || d.Seen
	if !isScale(d.Address, k.name) || (!k.seen && !d.Paired && !d.Connected) {
		return
	}
	// The probe finds the real model; a scale without a telling name is tried as a WS-30.
	model, ok := scale.ClassicModel(k.name)
	if !ok {
		model = "WBS03"
	}
	c := scale.Candidate{DeviceID: d.Address, Name: k.name, ModelCandidate: model, Presence: "paired_only"}
	if c.Name == "" {
		c.Name = unnamed
	}
	if k.seen {
		c.Presence, c.RSSI = "seen", k.rssi
	}
	if d.Connected {
		c.Presence = "connected"
	}
	if last := k.reported; last != nil {
		if last.Name == c.Name && last.Presence == c.Presence {
			return // only the signal changed
		}
	} else {
		s.listed++
	}
	k.reported = &c
	found(c)
}

// Scan reports the scales of an inquiry, and the paired and connected ones, until ctx ends. It
// returns then even when the system's call does not.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Backend.scan
func (b *Backend) Scan(ctx context.Context, found func(scale.Candidate)) error {
	s := &scan{devices: map[string]*known{}}
	b.mu.Lock()
	b.last = s
	b.mu.Unlock()
	done := make(chan error, 1)
	go func() { done <- b.Radio.Scan(ctx, func(d Device) { s.report(d, found) }) }()
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		select {
		case err = <-done:
		case <-time.After(b.timings().ScanStop):
			b.logf("Classic discovery is still running; not waiting for it")
		}
	}
	s.mu.Lock()
	s.over = true
	listed := s.listed
	s.mu.Unlock()
	cancelled := errors.Is(ctx.Err(), context.Canceled)
	switch {
	case errors.Is(err, ErrNoInquiry) && !cancelled:
		if listed == 0 {
			return errSilent
		}
		b.logf("Classic discovery did not respond; showing paired devices. You can still try to connect.")
		return nil
	case ctx.Err() != nil:
		return nil // the end of ctx ends a scan
	}
	return err
}

func (b *Backend) listed(address string) bool {
	b.mu.Lock()
	s := b.last
	b.mu.Unlock()
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.devices[address]
	return k != nil && k.reported != nil
}

// Connect opens the serial channel of a scale of the last scan and reads it until it closes.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Backend.connect
func (b *Backend) Connect(ctx context.Context, deviceID string, receive func([]byte), disconnected func()) (scale.Transport, error) {
	if !b.listed(deviceID) {
		return nil, errScanAgain
	}
	t := b.timings()
	conn, err := b.open(ctx, deviceID, t)
	if err != nil {
		return nil, err
	}
	l := &link{conn: conn, maxWrite: conn.MaxWrite(), timings: t, logf: b.logf, lost: disconnected,
		writing: make(chan struct{}, 1), closed: make(chan struct{})}
	go l.read(receive)
	return l, nil
}

// open is Radio.Open within its time. A channel that opens too late is closed again.
func (b *Backend) open(ctx context.Context, address string, t Timings) (Conn, error) {
	octx, cancel := context.WithTimeout(ctx, t.Open)
	defer cancel()
	type result struct {
		conn Conn
		err  error
	}
	done := make(chan result)
	gone := make(chan struct{})
	go func() {
		conn, err := b.Radio.Open(octx, address)
		select {
		case done <- result{conn, err}:
		case <-gone:
			if err == nil {
				if err := within(t.Close, conn.Close); err != nil {
					b.logf("Closing a late Classic connection failed: %v", err)
				}
			}
		}
	}()
	var r result
	select {
	case r = <-done:
	case <-octx.Done():
		close(gone)
		r.err = octx.Err()
	}
	if errors.Is(r.err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil, errNoAnswer
	}
	return r.conn, r.err
}

// within runs a call of the system that cannot be interrupted, and gives up after timeout.
func within(timeout time.Duration, call func() error) error {
	done := make(chan error, 1)
	go func() { done <- call() }()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		return context.DeadlineExceeded
	}
}

// link is the scale.Transport of one Conn.
type link struct {
	conn     Conn
	maxWrite int
	timings  Timings
	logf     func(format string, args ...any)
	lost     func()

	writing  chan struct{} // holds one: the write in progress
	closed   chan struct{} // closed when the link ends
	once     sync.Once
	closeErr error
}

func (l *link) MaxWrite() int { return l.maxWrite }

// Info is empty: nothing is known of a classic scale before it is probed.
func (l *link) Info() scale.TransportInfo { return scale.TransportInfo{} }

func (l *link) isClosed() bool {
	select {
	case <-l.closed:
		return true
	default:
		return false
	}
}

// Close ends the channel and says once that the scale is gone.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Transport.close
func (l *link) Close() error {
	l.once.Do(func() {
		close(l.closed)
		l.closeErr = within(l.timings.Close, l.conn.Close)
		l.lost()
	})
	return l.closeErr
}

// read passes a copy of each block on. The end of the stream means disconnected.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Transport.read
func (l *link) read(receive func([]byte)) {
	buf := make([]byte, 64<<10)
	for {
		n, err := l.conn.Read(buf)
		if l.isClosed() {
			break
		}
		if n > 0 {
			receive(slices.Clone(buf[:n]))
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				l.logf("Classic serial connection closed: %v", err)
			}
			break
		}
	}
	if err := l.Close(); err != nil {
		l.logf("Closing the Classic connection failed: %v", err)
	}
}

// Write sends one packet, one at a time. A failure closes the link: what reached the scale is not
// known, so nothing is sent again.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Transport.write
func (l *link) Write(ctx context.Context, data []byte) error {
	select {
	case l.writing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-l.closed:
		return errClosed
	}
	defer func() { <-l.writing }()
	if l.isClosed() {
		return errClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data = slices.Clone(data)
	wctx, cancel := context.WithTimeout(ctx, l.timings.Write)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		n, err := l.conn.Write(data)
		if err == nil && n < len(data) {
			err = io.ErrShortWrite
		}
		done <- err
	}()
	var err error
	select {
	case err = <-done:
	case <-wctx.Done():
		err = wctx.Err()
	}
	if err != nil {
		if cerr := l.Close(); cerr != nil {
			l.logf("Closing the Classic connection failed: %v", cerr)
		}
		return fmt.Errorf("RFCOMM write failed: %w", err)
	}
	return nil
}
