package bridgeclassic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"
)

// MacKind says what a MacEvent is about.
type MacKind int

// The events of IOBluetooth.
const (
	MacDevice      MacKind = iota // Device: a paired device, or one the inquiry told about
	MacHeard                      // the inquiry answered: any of its callbacks came
	MacInquiryDone                // Status: the inquiry ended; 0 also when it was stopped
	MacOpening                    // the Serial Port service was found and its channel is being opened
	MacOpened                     // MTU: the channel is open
	MacData                       // Data: received bytes, a copy that the receiver owns
	MacWritten                    // Status: a write ended
	MacClosed                     // the channel closed
	MacFailed                     // Message: a call or a callback failed
)

// MacEvent is what IOBluetooth tells, through the callbacks of its delegates.
type MacEvent struct {
	Kind    MacKind
	Device  Device
	Status  int // an IOReturn
	MTU     int
	Data    []byte
	Message string
}

// Mac is what the Radio of macOS needs of IOBluetooth. No call blocks: each is handed to the main
// run loop, which answers with events. report is called on the main thread, so it must not block;
// events may still come after stop or Close.
type Mac interface {
	// Inquiry reports the paired devices and runs an inquiry of so many seconds (1 to 48).
	Inquiry(seconds int, report func(MacEvent)) (stop func())
	// Channel starts the service lookup (SDP) of a device.
	Channel(address string, report func(MacEvent)) MacChannel
}

// MacChannel is the RFCOMM channel of one device. Its methods may be called from any goroutine.
type MacChannel interface {
	// Poll moves the opening on: it looks at the cached services and opens the channel when the
	// Serial Port service is there, and notices a channel that is open.
	Poll()
	// Write starts one write of a copy of p. MacWritten tells how it ended.
	Write(p []byte)
	// Close closes the channel, or gives up opening it.
	Close()
}

// MacTimings are how long IOBluetooth may take.
type MacTimings struct {
	Poll    time.Duration // between two looks at the opening
	Service time.Duration // for the service lookup
	Open    time.Duration // for the channel
}

// DefaultMacTimings are YOW's: the first channel of a WBS06 on firmware 551 took over 25 s.
func DefaultMacTimings() MacTimings {
	return MacTimings{Poll: 100 * time.Millisecond, Service: 25 * time.Second, Open: 60 * time.Second}
}

// The inquiry of macOS takes 1 to 48 seconds, and the default MTU of RFCOMM is 127.
const (
	maxInquiry = 48
	defaultMTU = 127
)

// IOBluetooth is the Radio of macOS.
type IOBluetooth struct {
	Mac     Mac
	Timings *MacTimings // nil: DefaultMacTimings
}

var _ Radio = (*IOBluetooth)(nil)

func (b *IOBluetooth) timings() MacTimings {
	if b.Timings != nil {
		return *b.Timings
	}
	return DefaultMacTimings()
}

// events is the queue between the main thread and a waiting call: it keeps the order and never blocks.
type events struct {
	mu      sync.Mutex
	pending []MacEvent
	ready   chan struct{} // holds one
}

func newEvents() *events { return &events{ready: make(chan struct{}, 1)} }

func (q *events) add(e MacEvent) {
	q.mu.Lock()
	q.pending = append(q.pending, e)
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *events) take() []MacEvent {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.pending
	q.pending = nil
	return out
}

// Scan runs an inquiry until ctx ends or macOS completes it. It returns ErrNoInquiry when ctx ended
// and the inquiry never answered.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_macos.py#Backend.scan
func (b *IOBluetooth) Scan(ctx context.Context, found func(Device)) error {
	seconds := maxInquiry
	if deadline, ok := ctx.Deadline(); ok {
		seconds = min(maxInquiry, max(1, int(time.Until(deadline).Round(time.Second)/time.Second)))
	}
	q := newEvents()
	stop := b.Mac.Inquiry(seconds, q.add)
	defer stop()
	heard := false
	for {
		over := false
		select {
		case <-ctx.Done():
			over = true
		case <-q.ready:
		}
		for _, e := range q.take() {
			switch e.Kind {
			case MacDevice:
				found(e.Device)
			case MacHeard:
				heard = true
			case MacInquiryDone:
				if e.Status != 0 {
					return fmt.Errorf("Classic inquiry failed (%d)", e.Status)
				}
				return nil
			case MacFailed:
				return errors.New(e.Message)
			}
		}
		if over {
			if !heard {
				return ErrNoInquiry
			}
			return nil
		}
	}
}

// Open looks up the Serial Port service of a device and opens its channel.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_macos.py#Backend.connect
func (b *IOBluetooth) Open(ctx context.Context, address string) (Conn, error) {
	t := b.timings()
	c := &macConn{opening: newEvents(), ready: make(chan struct{}, 1), written: make(chan int, 1), closed: make(chan struct{})}
	c.channel = b.Mac.Channel(address, c.report)
	poll := time.NewTicker(t.Poll)
	defer poll.Stop()
	limit := time.NewTimer(t.Service)
	defer limit.Stop()
	fail := func(err error) (Conn, error) {
		// A pending open is cancelled too, so that it cannot connect later.
		_ = c.Close()
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return fail(ctx.Err())
		case <-limit.C:
			return fail(fmt.Errorf("the serial channel did not open in time: %w", context.DeadlineExceeded))
		case <-poll.C:
			c.channel.Poll()
		case <-c.opening.ready:
			for _, e := range c.opening.take() {
				switch e.Kind {
				case MacOpening:
					limit.Reset(t.Open)
				case MacOpened:
					c.mtu = e.MTU
					if err := c.failure(); err != nil {
						return fail(err)
					}
					return c, nil
				case MacFailed:
					return fail(errors.New(e.Message))
				case MacClosed:
					return fail(errors.New("the scale's serial connection closed while connecting"))
				}
			}
		}
	}
}

// macConn is the Conn of IOBluetooth.
type macConn struct {
	channel MacChannel
	mtu     int
	opening *events       // what Open waits for
	ready   chan struct{} // holds one: there is something to read
	written chan int      // holds one: the status of the write
	closed  chan struct{}
	once    sync.Once

	mu     sync.Mutex
	blocks [][]byte
	ended  error // why nothing more comes: io.EOF when the channel closed
}

var _ Conn = (*macConn)(nil)

// report takes an event of the channel, on the main thread.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_macos.py#Delegate.rfcommChannelData_data_length_
func (c *macConn) report(e MacEvent) {
	switch e.Kind {
	case MacData:
		c.mu.Lock()
		if c.ended == nil && len(e.Data) > 0 {
			c.blocks = append(c.blocks, e.Data)
		}
		c.mu.Unlock()
		c.wake()
		return
	case MacWritten:
		select {
		case c.written <- e.Status:
		default:
		}
		return
	case MacClosed:
		c.end(io.EOF)
	case MacFailed:
		c.end(errors.New(e.Message))
	}
	c.opening.add(e)
}

func (c *macConn) wake() {
	select {
	case c.ready <- struct{}{}:
	default:
	}
}

func (c *macConn) end(why error) {
	c.mu.Lock()
	if c.ended == nil {
		c.ended = why
	}
	c.mu.Unlock()
	c.wake()
}

func (c *macConn) failure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ended
}

// Read returns what came, and then why nothing more does.
func (c *macConn) Read(p []byte) (int, error) {
	for {
		c.mu.Lock()
		if len(c.blocks) > 0 {
			n := copy(p, c.blocks[0])
			if c.blocks[0] = c.blocks[0][n:]; len(c.blocks[0]) == 0 {
				c.blocks = slices.Delete(c.blocks, 0, 1)
			}
			c.mu.Unlock()
			return n, nil
		}
		err := c.ended
		c.mu.Unlock()
		if err != nil {
			return 0, err
		}
		select {
		case <-c.ready:
		case <-c.closed:
			return 0, io.EOF
		}
	}
}

// Write waits for the completion of the channel, so that the main thread never blocks.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_macos.py#Transport.write
func (c *macConn) Write(p []byte) (int, error) {
	if c.failure() != nil {
		return 0, errClosed
	}
	select {
	case <-c.closed:
		return 0, errClosed
	case <-c.written: // of a write that was given up
	default:
	}
	c.channel.Write(p)
	for {
		select {
		case status := <-c.written:
			if status != 0 {
				return 0, fmt.Errorf("IOBluetooth status %d", status)
			}
			return len(p), nil
		case <-c.closed:
			return 0, errClosed
		case <-time.After(100 * time.Millisecond):
			// A channel that closed may never complete the write.
			if c.failure() != nil {
				return 0, errClosed
			}
		}
	}
}

// Close closes the channel.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_macos.py#Transport.disconnect
func (c *macConn) Close() error {
	c.once.Do(func() {
		close(c.closed)
		c.channel.Close()
	})
	return nil
}

// MaxWrite is the MTU of the channel.
func (c *macConn) MaxWrite() int {
	if c.mtu <= 0 {
		return defaultMTU
	}
	return c.mtu
}
