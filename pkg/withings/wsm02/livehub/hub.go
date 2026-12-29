// Package livehub keeps the Sleep mats whose live stream is armed: it authenticates the UDP
// datagrams they send, drops replays, keeps the stream going with START control packets and hands
// the accepted frames on. It does no I/O of its own: datagrams are given to it and it sends
// through a function the caller provides.
//
// The wire contract is in docs/developer/38-wsm02-extras-protocol.md.
package livehub

import (
	"errors"
	"net/netip"
	"sync"
	"time"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// The defaults of Options.
const (
	DefaultMaxMats       = 64
	DefaultFPS     uint8 = 5
	// DefaultLifetime and DefaultInterval are what the reference hub uses: a START every 4
	// seconds that lasts 12.
	DefaultLifetime uint8 = 12
	DefaultInterval       = 4 * time.Second
)

var (
	// ErrNoID is returned for an empty mat id.
	ErrNoID = errors.New("livehub: empty mat id")
	// ErrNoKey is returned for an all-zero live key.
	ErrNoKey = errors.New("livehub: no live key")
	// ErrExpired is returned when the arming would already be over.
	ErrExpired = errors.New("livehub: the expiry is not in the future")
	// ErrFull is returned when MaxMats mats are armed.
	ErrFull = errors.New("livehub: too many armed mats")
)

// Update is one accepted frame of an armed mat.
type Update struct {
	ID    string
	Frame matlive.Frame
	// Missing is the number of frames lost before this one.
	Missing uint32
	// Rebooted says that the mat's counters started again.
	Rebooted bool
}

// Options configure a Hub. Send is required.
type Options struct {
	// Send writes a control packet to a mat, from the socket the frames arrive on: the mat answers
	// to where a packet came from. It must not block and must not call back into the Hub. A lost
	// packet is made up for by the next one, so the Hub does nothing with the error.
	Send func(to netip.AddrPort, packet []byte) error
	// OnFrame, when set, gets every accepted frame, on the goroutine that called Datagram.
	OnFrame func(Update)
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// MaxMats bounds the mats kept (DefaultMaxMats).
	MaxMats int
	// FPS and Lifetime are what a START asks for (DefaultFPS, DefaultLifetime); values over the
	// protocol's maximum are lowered to it.
	FPS      uint8
	Lifetime uint8
	// Interval is the shortest time between two START packets to one mat (DefaultInterval).
	Interval time.Duration
	// MatPort is the port control packets go to, at the address the frames come from
	// (matlive.DefaultUDPPort, where the mat listens).
	MatPort uint16
}

// mat is what the Hub keeps of one mat. An expired or disarmed one stays while there is room, so
// that its replay state survives a new arming with the same key.
type mat struct {
	id      string
	key     matlive.Key
	until   time.Time
	tracker matlive.ReplayTracker
	from    netip.AddrPort   // of the last accepted frame; invalid before the first
	sent    time.Time        // of the last START
	seq     uint32           // of the last control packet
	restart bool             // the next START restarts the mat's 15 minutes
	cal     *matlive.Control // calibration to repeat until the mat echoes it
}

func (m *mat) armed(now time.Time) bool { return now.Before(m.until) }

type packet struct {
	to   netip.AddrPort
	data []byte
}

// Hub is safe for concurrent use.
type Hub struct {
	o      Options
	mu     sync.Mutex
	mats   map[string]*mat
	byFrom map[netip.AddrPort]*mat
}

// New returns a Hub with no armed mats.
func New(o Options) *Hub {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.MaxMats <= 0 {
		o.MaxMats = DefaultMaxMats
	}
	if o.FPS == 0 {
		o.FPS = DefaultFPS
	}
	o.FPS = min(o.FPS, matlive.MaxFPS)
	if o.Lifetime == 0 {
		o.Lifetime = DefaultLifetime
	}
	o.Lifetime = min(o.Lifetime, matlive.MaxLifetime)
	if o.Interval <= 0 {
		o.Interval = DefaultInterval
	}
	if o.MatPort == 0 {
		o.MatPort = matlive.DefaultUDPPort
	}
	return &Hub{o: o, mats: map[string]*mat{}, byFrom: map[netip.AddrPort]*mat{}}
}

// Arm accepts the frames of a mat under key until the given time, or moves that time. A mat whose
// address is known is sent a START at once. Every call makes the next START restart the mat's 15
// minute limit, so call it while somebody is watching, not on a fixed loop.
func (h *Hub) Arm(id string, key matlive.Key, until time.Time) error {
	now := h.o.Now()
	switch {
	case id == "":
		return ErrNoID
	case key.IsZero():
		return ErrNoKey
	case !until.After(now):
		return ErrExpired
	}
	h.mu.Lock()
	m := h.mats[id]
	if m != nil && m.key != key {
		h.remove(m)
		m = nil
	}
	if m == nil {
		if !h.makeRoom(now) {
			h.mu.Unlock()
			return ErrFull
		}
		m = &mat{id: id, key: key}
		h.mats[id] = m
	}
	m.until = until
	m.restart = true
	m.cal = nil // the reply that arms restates what it wants written
	var out []packet
	if m.from.IsValid() {
		out = append(out, h.control(m, matlive.OpStart, now))
	}
	h.mu.Unlock()
	h.send(out)
	return nil
}

// Disarm stops accepting a mat's frames and sends it a STOP when its address is known.
func (h *Hub) Disarm(id string) {
	now := h.o.Now()
	h.mu.Lock()
	var out []packet
	if m := h.mats[id]; m != nil && m.armed(now) {
		if m.from.IsValid() {
			out = append(out, h.control(m, matlive.OpStop, now))
		}
		m.until = time.Time{}
		m.cal = nil
	}
	h.mu.Unlock()
	h.send(out)
}

// Armed returns the number of armed mats.
func (h *Hub) Armed() int {
	now := h.o.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, m := range h.mats {
		if m.armed(now) {
			n++
		}
	}
	return n
}

// Datagram takes one datagram received from a source. Anything that is not a new frame of an armed
// mat is dropped without a reply. It does not keep data.
func (h *Hub) Datagram(from netip.AddrPort, data []byte) {
	// The cheap checks come first: they cost an unknown sender's datagram nothing but this.
	if len(data) != matlive.FrameSize || string(data[:len(matlive.TelemetryMagic)]) != matlive.TelemetryMagic {
		return
	}
	now := h.o.Now()
	h.mu.Lock()
	m, frame, ok := h.authenticate(from, data, now)
	if !ok {
		h.mu.Unlock()
		return
	}
	verdict, missing := m.tracker.ObserveFrame(frame, now)
	if verdict != matlive.VerdictAccept && verdict != matlive.VerdictRestart {
		h.mu.Unlock()
		return
	}
	if m.from != from {
		if h.byFrom[m.from] == m {
			delete(h.byFrom, m.from)
		}
		m.from = from
	}
	h.byFrom[from] = m
	if c := m.cal; c != nil && echoes(frame, *c) {
		m.cal = nil
	}
	var out []packet
	if h.due(m, now) {
		out = h.refresh(m, now)
	}
	h.mu.Unlock()
	h.send(out)
	if h.o.OnFrame != nil {
		h.o.OnFrame(Update{ID: m.id, Frame: frame, Missing: missing, Rebooted: verdict == matlive.VerdictRestart})
	}
}

// Tick sends the START packets that are due to armed mats that have been heard from, so that a
// stream goes on when frames are lost for a while. Call it about once a second.
func (h *Hub) Tick() {
	now := h.o.Now()
	h.mu.Lock()
	var out []packet
	for _, m := range h.mats {
		if m.armed(now) && m.from.IsValid() && h.due(m, now) {
			out = append(out, h.refresh(m, now)...)
		}
	}
	h.mu.Unlock()
	h.send(out)
}

// authenticate finds the armed mat whose key tagged the frame: the one last heard at the source
// first, then the others. Callers hold the lock.
func (h *Hub) authenticate(from netip.AddrPort, data []byte, now time.Time) (*mat, matlive.Frame, bool) {
	hint := h.byFrom[from]
	if hint != nil && hint.armed(now) {
		if f, err := matlive.DecodeTelemetry(data, hint.key); err == nil {
			return hint, f, true
		}
	}
	for _, m := range h.mats {
		if m == hint || !m.armed(now) {
			continue
		}
		if f, err := matlive.DecodeTelemetry(data, m.key); err == nil {
			return m, f, true
		}
	}
	return nil, matlive.Frame{}, false
}

func (h *Hub) due(m *mat, now time.Time) bool {
	return m.sent.IsZero() || now.Sub(m.sent) >= h.o.Interval
}

// control builds the next control packet for a mat whose address is known. Callers hold the lock.
func (h *Hub) control(m *mat, op matlive.Op, now time.Time) packet {
	c := matlive.Control{Op: op, FPS: h.o.FPS, Lifetime: h.o.Lifetime}
	if op == matlive.OpStart {
		c.Restart, m.restart = m.restart, false
		m.sent = now
	}
	return h.controlWith(m, c, now)
}

// controlWith numbers and signs one control packet for a mat whose address is known. The caller
// holds the lock.
func (h *Hub) controlWith(m *mat, c matlive.Control, now time.Time) packet {
	m.seq = matlive.NextControlSeq(m.seq, now)
	c.Seq = m.seq
	if c.FPS == 0 {
		c.FPS = h.o.FPS
	}
	if c.Lifetime == 0 {
		c.Lifetime = h.o.Lifetime
	}
	// The values are in range by construction (New), so this cannot fail.
	data, _ := matlive.EncodeControl(c, m.key)
	return packet{to: netip.AddrPortFrom(m.from.Addr(), h.o.MatPort), data: data}
}

// refresh is the START that keeps the stream going and, while one is waiting, the calibration
// packet. Callers hold the lock.
func (h *Hub) refresh(m *mat, now time.Time) []packet {
	out := []packet{h.control(m, matlive.OpStart, now)}
	if m.cal != nil {
		out = append(out, h.controlWith(m, *m.cal, now))
	}
	return out
}

func echoes(f matlive.Frame, c matlive.Control) bool {
	return f.DPEnterMin == c.DPEnterMin && f.PForestEnter == c.PForestEnter && f.ExitEmptyTicks == c.ExitTicks &&
		f.PartnerRatio == c.PartnerRatio && f.PartnerWeight == c.PartnerWeight &&
		f.Flags.CalEnabled == c.CalEnabled && !f.Flags.NVDirty
}

// SetCalibration has an armed mat written these calibration limits. The packet goes out at once
// when the mat's address is known, and again with every START until a frame echoes the limits as
// saved, the mat is armed again or the arming ends. It returns false for an unknown or unarmed mat
// and for a control that is not OpSetCalibration.
func (h *Hub) SetCalibration(id string, c matlive.Control) bool {
	if c.Op != matlive.OpSetCalibration {
		return false
	}
	now := h.o.Now()
	h.mu.Lock()
	m := h.mats[id]
	if m == nil || !m.armed(now) {
		h.mu.Unlock()
		return false
	}
	m.cal = &c
	var out []packet
	if m.from.IsValid() {
		out = append(out, h.controlWith(m, c, now))
	}
	h.mu.Unlock()
	h.send(out)
	return true
}

func (h *Hub) send(out []packet) {
	for _, p := range out {
		_ = h.o.Send(p.to, p.data)
	}
}

// makeRoom drops the mat whose arming ended longest ago when the Hub is full. It returns false
// when every mat is armed. Callers hold the lock.
func (h *Hub) makeRoom(now time.Time) bool {
	if len(h.mats) < h.o.MaxMats {
		return true
	}
	var oldest *mat
	for _, m := range h.mats {
		if !m.armed(now) && (oldest == nil || m.until.Before(oldest.until)) {
			oldest = m
		}
	}
	if oldest == nil {
		return false
	}
	h.remove(oldest)
	return true
}

// remove forgets a mat. Callers hold the lock.
func (h *Hub) remove(m *mat) {
	delete(h.mats, m.id)
	if h.byFrom[m.from] == m {
		delete(h.byFrom, m.from)
	}
}
