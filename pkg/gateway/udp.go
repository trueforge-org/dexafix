package gateway

import (
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/shared/edge"
)

// The default limits of a UDP listener.
const (
	DefaultMaxDatagram    = 1500
	DefaultUDPRate        = 40 // datagrams a second per source address
	DefaultUDPBurst       = 80
	DefaultUDPGlobalRate  = 500
	DefaultUDPGlobalBurst = 1000
	DefaultUDPQueue       = 256
)

// Datagram is one accepted datagram.
type Datagram struct {
	From netip.AddrPort // an IPv4-mapped address is given as IPv4
	Data []byte         // the handler's own copy
}

// UDPOptions configure a UDP listener. Handle is required; the zero value of every limit is its
// default.
type UDPOptions struct {
	// Handle is called for each datagram that passed the limits, on one of Workers goroutines. It
	// must not call Close.
	Handle func(Datagram)
	// MaxDatagram is the largest datagram accepted; longer ones are dropped.
	MaxDatagram int
	// Rate and Burst limit each source address (an IPv6 one by its /64).
	Rate  float64
	Burst int
	// GlobalRate and GlobalBurst limit all sources together.
	GlobalRate  float64
	GlobalBurst int
	// Queue is how many datagrams may wait for a worker; more are dropped, never waited for.
	Queue int
	// Workers is the number of handling goroutines (1, which keeps the order of arrival).
	Workers int
}

// UDPStats counts the datagrams dropped, by reason.
type UDPStats struct {
	TooLarge    uint64
	RateLimited uint64
	QueueFull   uint64
}

// PacketConn is what a UDP listener needs of a socket; a *net.UDPConn is one.
type PacketConn interface {
	ReadFromUDPAddrPort([]byte) (int, netip.AddrPort, error)
	WriteToUDPAddrPort([]byte, netip.AddrPort) (int, error)
	Close() error
}

// UDP is a bounded listener on one socket. There is no reply unless the caller sends one, so a
// flood costs what reading and counting costs.
type UDP struct {
	o      UDPOptions
	source edge.Limiter
	global edge.Limiter

	tooLarge, limited, full atomic.Uint64
	closed                  atomic.Bool

	mu      sync.Mutex
	conn    PacketConn
	serving chan struct{} // closed when Serve has returned
}

var (
	// ErrNotServing is returned by Send before Serve.
	ErrNotServing = errors.New("gateway: the UDP listener has no socket")
	errServing    = errors.New("gateway: the UDP listener already has a socket")
)

// NewUDP returns a listener that has no socket yet.
func NewUDP(o UDPOptions) *UDP {
	if o.MaxDatagram <= 0 {
		o.MaxDatagram = DefaultMaxDatagram
	}
	if o.Rate <= 0 {
		o.Rate = DefaultUDPRate
	}
	if o.Burst <= 0 {
		o.Burst = DefaultUDPBurst
	}
	if o.GlobalRate <= 0 {
		o.GlobalRate = DefaultUDPGlobalRate
	}
	if o.GlobalBurst <= 0 {
		o.GlobalBurst = DefaultUDPGlobalBurst
	}
	if o.Queue <= 0 {
		o.Queue = DefaultUDPQueue
	}
	if o.Workers <= 0 {
		o.Workers = 1
	}
	return &UDP{o: o,
		source: edge.Limiter{Rate: o.Rate, Burst: o.Burst},
		global: edge.Limiter{Rate: o.GlobalRate, Burst: o.GlobalBurst}}
}

// Serve reads from conn until Close (nil then) or a read error, and closes conn. It returns when
// the workers have finished. A UDP serves one socket, once.
func (u *UDP) Serve(conn PacketConn) error {
	u.mu.Lock()
	switch {
	case u.closed.Load():
		u.mu.Unlock()
		return conn.Close()
	case u.conn != nil:
		u.mu.Unlock()
		return errServing
	}
	u.conn = conn
	done := make(chan struct{})
	u.serving = done
	u.mu.Unlock()
	defer close(done)

	queue := make(chan Datagram, u.o.Queue)
	var workers sync.WaitGroup
	for range u.o.Workers {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for d := range queue {
				u.handle(d)
			}
		}()
	}
	err := u.read(conn, queue)
	close(queue)
	workers.Wait()
	if u.closed.Load() {
		return nil
	}
	_ = conn.Close()
	return err
}

func (u *UDP) read(conn PacketConn, queue chan<- Datagram) error {
	// One byte more than accepted, so that a longer datagram is seen to be longer.
	buf := make([]byte, u.o.MaxDatagram+1)
	for {
		n, from, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return err
		}
		if n > u.o.MaxDatagram {
			u.tooLarge.Add(1)
			continue
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		// The source first, so that one sender over its rate takes nothing from the others.
		if !u.source.Allow(sourceKey(from.Addr())) || !u.global.Allow("") {
			u.limited.Add(1)
			continue
		}
		// This goroutine is the only sender, so room seen here is still there at the send.
		if len(queue) == cap(queue) {
			u.full.Add(1)
			continue
		}
		queue <- Datagram{From: from, Data: append([]byte(nil), buf[:n]...)}
	}
}

// sourceKey names the rate bucket of an address: an IPv6 one by its /64.
func sourceKey(a netip.Addr) string {
	if a.Is6() {
		p, _ := a.Prefix(64) // cannot fail: 64 bits fit an IPv6 address
		return p.String()
	}
	return a.String()
}

// handle runs the handler for one datagram; those still queued at Close are dropped.
func (u *UDP) handle(d Datagram) {
	if u.closed.Load() {
		return
	}
	defer func() {
		if v := recover(); v != nil {
			log.Error().Interface("panic", v).Msg("gateway datagram handler failed")
		}
	}()
	u.o.Handle(d)
}

// Send writes one datagram from the listening socket.
func (u *UDP) Send(to netip.AddrPort, data []byte) error {
	u.mu.Lock()
	conn := u.conn
	u.mu.Unlock()
	if conn == nil {
		return ErrNotServing
	}
	_, err := conn.WriteToUDPAddrPort(data, to)
	return err
}

// Stats returns what was dropped so far.
func (u *UDP) Stats() UDPStats {
	return UDPStats{TooLarge: u.tooLarge.Load(), RateLimited: u.limited.Load(), QueueFull: u.full.Load()}
}

// Close closes the socket and waits for Serve to end. It may be called more than once.
func (u *UDP) Close() {
	u.mu.Lock()
	first := !u.closed.Swap(true)
	conn, done := u.conn, u.serving
	u.mu.Unlock()
	if conn == nil {
		return
	}
	if first {
		_ = conn.Close()
	}
	<-done
}
