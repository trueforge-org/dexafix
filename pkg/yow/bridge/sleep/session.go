package sleep

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Transport is the open link to a Sleep mat.
type Transport = scale.Transport

// TransportInfo is what discovery said before probing.
type TransportInfo = scale.TransportInfo

// Timings are the waits of a session. DefaultTimings are the ones the working reference uses.
type Timings struct {
	Response         time.Duration // for an ordinary command
	Probe            time.Duration // for the 0x0101 identity reply
	WifiScan         time.Duration // for the whole scan, including saved SSID
	WifiJoin         time.Duration // for 0x0103; the firmware allows at least 90 seconds
	OTAStart         time.Duration // for 0x0401
	OTAAck           time.Duration // for 0x0402
	OTAComplete      time.Duration // for 0x0403
	OTAPause         time.Duration // after each window acknowledgment
	OTAPacket        time.Duration // between chunks that are not a window end
	OTADisconnect    time.Duration // for the mat to drop the link after 0x0403
	RebootReply      time.Duration // for the 0x0151 acknowledgment
	RebootDisconnect time.Duration // for the mat to drop the link after 0x0151
	Write            time.Duration // for one write of the transport
}

// DefaultTimings returns the timeouts and pacing of the working reference.
func DefaultTimings() Timings {
	return Timings{
		Response: 8 * time.Second, Probe: 15 * time.Second, WifiScan: 25 * time.Second,
		WifiJoin: 90 * time.Second, OTAStart: 90 * time.Second, OTAAck: 60 * time.Second,
		OTAComplete: 90 * time.Second, OTAPause: 30 * time.Millisecond,
		OTAPacket: 35 * time.Millisecond, OTADisconnect: 10 * time.Second,
		RebootReply: 4 * time.Second, RebootDisconnect: 2 * time.Second, Write: 30 * time.Second,
	}
}

// Options change what a session does by default; the zero value is for production use.
type Options struct {
	Timings  *Timings                         // nil: DefaultTimings
	Now      func() time.Time                 // nil: time.Now
	TargetID func() byte                      // owner write id, 1 to 255; nil: random
	Logf     func(format string, args ...any) // nil: silent; never given a password or secret
}

// maxInbox is how many unread frames are kept of a mat that sends without being asked.
const maxInbox = 1024

type inboxItem struct {
	frame scale.Frame
	err   error
}

// Session speaks to one connected Sleep mat. The operations must not overlap; Receive, Disconnected
// and the accessors may be called at any time. Nothing but Probe is allowed before a successful
// probe of this connection.
type Session struct {
	timings  Timings
	now      func() time.Time
	targetID func() byte
	logf     func(string, ...any)

	signal chan struct{}

	mu              sync.Mutex
	transport       Transport
	decoder         *scale.Decoder
	inbox           []inboxItem
	identity        *deviceIdentity
	changeChallenge *scale.Frame // one use on this link; guarded by mu
	otaStarted      bool
	gone            chan struct{}
	linkDown        bool
}

// New prepares a session. Attach the transport afterwards, since notifications may arrive while it
// connects.
func New(o Options) *Session {
	s := &Session{
		timings: DefaultTimings(), now: o.Now, targetID: o.TargetID, logf: o.Logf,
		signal: make(chan struct{}, 1), decoder: &scale.Decoder{}, gone: make(chan struct{}),
	}
	if o.Timings != nil {
		s.timings = *o.Timings
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.targetID == nil {
		s.targetID = func() byte { return byte(1 + rand.IntN(255)) }
	}
	if s.logf == nil {
		s.logf = func(string, ...any) {}
	}
	return s
}

// Attach gives the session a new connected link and requires a new probe.
func (s *Session) Attach(t Transport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.transport = t
	s.decoder = &scale.Decoder{}
	s.inbox = nil
	s.identity, s.changeChallenge = nil, nil
	s.otaStarted = false
	s.gone = make(chan struct{})
	s.linkDown = false
	for {
		select {
		case <-s.signal:
		default:
			return
		}
	}
}

// Close disconnects the transport, if one is attached.
func (s *Session) Close() error {
	if t := s.link(); t != nil {
		return t.Close()
	}
	return nil
}

func (s *Session) link() Transport {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.transport
}

func (s *Session) linkIsDown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.linkDown
}

func (s *Session) goneChan() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gone
}

func notify(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (s *Session) push(items ...inboxItem) {
	for _, item := range items {
		// The loss of the link is never dropped, however full the inbox is.
		if len(s.inbox) < maxInbox || item.err == ErrDisconnected {
			s.inbox = append(s.inbox, item)
		}
	}
	notify(s.signal)
}

// purge drops what arrived before a new request was sent: nothing of it can be the answer.
func (s *Session) purge() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inbox = nil
}

// Receive takes the bytes of a notification. It is the receive callback of a transport.
func (s *Session) Receive(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	frames, err := s.decoder.Feed(data)
	if err != nil {
		s.push(inboxItem{err: err})
		return
	}
	for _, f := range frames {
		s.push(inboxItem{frame: f})
	}
}

// Disconnected ends a waiting operation and ends the probed connection. It belongs in the
// disconnected callback of a transport.
func (s *Session) Disconnected() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.identity, s.changeChallenge = nil, nil
	if !s.linkDown {
		s.linkDown = true
		close(s.gone)
	}
	s.push(inboxItem{err: ErrDisconnected})
}

// expired is the error of a wait that ended: the caller's own, or the mat's silence.
func expired(parent context.Context) error {
	if err := parent.Err(); err != nil {
		return err
	}
	return ErrTimeout
}

// next takes the oldest unread frame; wait is parent with the timeout of the operation.
func (s *Session) next(parent, wait context.Context) (scale.Frame, error) {
	for {
		s.mu.Lock()
		if len(s.inbox) > 0 {
			item := s.inbox[0]
			s.inbox = s.inbox[1:]
			s.mu.Unlock()
			return item.frame, item.err
		}
		s.mu.Unlock()
		select {
		case <-s.signal:
		case <-wait.Done():
			return scale.Frame{}, expired(parent)
		}
	}
}

// pause sleeps, unless ctx ends first.
func pause(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Session) writePacket(ctx context.Context, t Transport, packet []byte) error {
	wctx, cancel := context.WithTimeout(ctx, s.timings.Write)
	defer cancel()
	err := t.Write(wctx, packet)
	if err != nil && wctx.Err() != nil {
		return expired(ctx)
	}
	return err
}

// send splits a frame into the writes the link accepts, as the reference does, and sends each once.
func (s *Session) send(ctx context.Context, data []byte) error {
	s.mu.Lock()
	t, down := s.transport, s.linkDown
	s.mu.Unlock()
	if t == nil || down {
		return ErrDisconnected
	}
	limit := t.MaxWrite()
	if limit < 1 {
		return protocolError("Invalid Bluetooth write size")
	}
	for len(data) > 0 {
		n := min(limit, len(data))
		if err := s.writePacket(ctx, t, data[:n]); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

// rejected reports the command an error frame refuses, and the error.
func rejected(f scale.Frame) (uint16, error) {
	value, err := f.Value(0x110)
	if err != nil {
		return 0, err
	}
	if len(value) != 6 {
		return 0, protocolError("Invalid WPP error")
	}
	command := binary.BigEndian.Uint16(value)
	return command, protocolError(fmt.Sprintf("Sleep mat rejected command %#x: %d",
		command, int32(binary.BigEndian.Uint32(value[2:]))))
}

// wait reads frames until match accepts one of the reply to command. An error frame for that command
// fails the operation; unrelated and stale notifications are dropped.
func (s *Session) wait(ctx context.Context, command uint16, timeout time.Duration, match func(scale.Frame) (bool, error)) (scale.Frame, error) {
	wctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		f, err := s.next(ctx, wctx)
		if err != nil {
			return scale.Frame{}, err
		}
		if f.Command == 0x100 {
			of, err := rejected(f)
			if of == command || of == 0 {
				return scale.Frame{}, err
			}
		} else {
			ok, err := match(f)
			if err != nil {
				return scale.Frame{}, err
			}
			if ok {
				return f, nil
			}
		}
		// A mat that keeps talking must not keep the wait alive.
		if wctx.Err() != nil {
			return scale.Frame{}, expired(ctx)
		}
	}
}

func (s *Session) requestMatching(ctx context.Context, command uint16, payload []byte, timeout time.Duration, match func(scale.Frame) (bool, error)) (scale.Frame, error) {
	// Every payload here is far below the frame limit, so encoding cannot fail.
	packet, _ := scale.Encode(command, payload)
	s.purge()
	if err := s.send(ctx, packet); err != nil {
		return scale.Frame{}, err
	}
	return s.wait(ctx, command, timeout, match)
}

func (s *Session) request(ctx context.Context, command uint16, payload []byte, timeout time.Duration) (scale.Frame, error) {
	return s.requestMatching(ctx, command, payload, timeout, func(f scale.Frame) (bool, error) {
		return f.Command == command, nil
	})
}

var probePayload = scale.EncodeTLV(0x12a, []byte{1, 1, 0, 0, 0, 1})

// Probe identifies the mat over 0x0101 and decides whether this session may do anything else.
// A mat linked to a Withings account answers 0x0128; a Body Comp or another device answers with
// its own name.
func (s *Session) Probe(ctx context.Context) (Identity, error) {
	id, _, err := s.ProbeSignIn(ctx, "")
	return id, err
}

// ProbeSignIn is Probe for a mat that may hold an account key: when the mat asks for a sign-in
// and accountSecret is not empty, it answers with that key and checks the mat's own proof. asked
// reports that the mat asked, also when the sign-in then failed.
func (s *Session) ProbeSignIn(ctx context.Context, accountSecret string) (Identity, bool, error) {
	return s.probe(ctx, accountSecret, nil)
}

// ProbeChange reads the challenged MAC before answering. With no key, a successful result is
// only the MAC and does not unlock the link. With a key, expected must be the selected mat's MAC.
func (s *Session) ProbeChange(ctx context.Context, expected, key string) (id Identity, mac string, err error) {
	id, _, err = s.probe(ctx, key, func(raw string) error {
		var err error
		mac, err = normalizeMAC(raw)
		if err != nil {
			return err
		}
		if expected != "" && expected != mac {
			return ErrSignInMismatch
		}
		return nil
	})
	if key == "" && mac != "" && err == ErrLinkedToWithings {
		err = nil
	}
	return id, mac, err
}

func (s *Session) probe(ctx context.Context, accountSecret string, checkMAC func(string) error) (id Identity, asked bool, err error) {
	s.mu.Lock()
	held := s.changeChallenge
	s.identity, s.changeChallenge = nil, nil
	s.mu.Unlock()
	var frame scale.Frame
	if held != nil && checkMAC != nil && accountSecret != "" {
		frame = *held
	} else {
		frame, err = s.requestMatching(ctx, 0x101, probePayload, s.timings.Probe, func(f scale.Frame) (bool, error) {
			return f.Command == 0x101 || f.Command == 0x128, nil
		})
		if err != nil {
			return Identity{}, false, err
		}
	}
	if frame.Command == 0x128 {
		asked = true
		if checkMAC != nil {
			mac, _, err := parseChallenge(frame)
			if err != nil {
				return Identity{}, asked, err
			}
			if err := checkMAC(string(mac)); err != nil {
				return Identity{}, asked, err
			}
		}
		if accountSecret == "" {
			if checkMAC != nil {
				s.mu.Lock()
				s.changeChallenge = &frame
				s.mu.Unlock()
			}
			return Identity{}, asked, ErrLinkedToWithings
		}
		if frame, err = s.signIn(ctx, frame, accountSecret); err != nil {
			return Identity{}, asked, err
		}
	}
	if checkMAC != nil && !asked {
		return Identity{}, false, protocolError("This Sleep mat did not ask for a sign-in")
	}
	p, err := decodeProbeFrame(frame)
	if err != nil {
		return Identity{}, asked, err
	}
	id, spec, err := validateProbeIdentity(p, asked)
	if err != nil {
		return Identity{}, asked, err
	}
	if checkMAC != nil {
		if err := checkMAC(id.MAC); err != nil {
			return Identity{}, asked, err
		}
	}
	// The working reference exchanges the MTU right after the identity; the mat's figure is not used,
	// the link's own write size is.
	if _, err := s.request(ctx, 0x155, scale.EncodeTLV(0x990, []byte{2, 0}), s.timings.Response); err != nil {
		return Identity{}, asked, err
	}
	id.ObservedAt = timestamp(s.now())
	s.mu.Lock()
	s.identity = &deviceIdentity{Identity: id, secret: p.secret, spec: spec}
	s.mu.Unlock()
	s.logf("Sleep mat probed: firmware %d bootloader %d", id.FirmwareVersion, id.BootloaderVersion)
	return id, asked, nil
}

func (s *Session) current() (deviceIdentity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.identity == nil {
		return deviceIdentity{}, ErrNotProbed
	}
	return *s.identity, nil
}

// Identity returns the probed identity without its secret.
func (s *Session) Identity() (Identity, error) {
	id, err := s.current()
	if err != nil {
		return Identity{}, err
	}
	return id.Identity, nil
}

// Secret returns the mat's factory secret, for enrolment. Callers keep it out of logs and errors.
func (s *Session) Secret() (string, error) {
	id, err := s.current()
	if err != nil {
		return "", err
	}
	return id.secret, nil
}

// OTAStarted reports whether a START was sent on the attached link. From then on the outcome of a
// failure is unknown and the transfer cannot be cancelled.
func (s *Session) OTAStarted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.otaStarted
}

func (s *Session) waitDisconnected(ctx context.Context, timeout time.Duration) (bool, error) {
	ch := s.goneChan()
	select {
	case <-ch:
		return true, nil
	default:
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		return true, nil
	case <-ctx.Done():
		return false, ctx.Err()
	case <-timer.C:
		return false, nil
	}
}
