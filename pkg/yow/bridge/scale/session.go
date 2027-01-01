package scale

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Timings are the waits of a session. DefaultTimings are YOW's.
type Timings struct {
	ClassicResetWait  time.Duration // for the echo of the serial reset
	ClassicSettle     time.Duration // after the reset
	ClassicProbeFirst time.Duration // for the first classic probe, which is retried once
	Response          time.Duration // for a reply
	WifiJoin          time.Duration
	OTAStart          time.Duration
	OTAAck            time.Duration
	OTAComplete       time.Duration
	OTAPause          time.Duration // after each BLE window
	OTAPauseClassic   time.Duration // after each classic window
	Write             time.Duration // for one write of the transport
}

// DefaultTimings returns YOW's timings.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#CLASSIC_PROBE_FIRST_TIMEOUT
func DefaultTimings() Timings {
	return Timings{
		ClassicResetWait: time.Second, ClassicSettle: 250 * time.Millisecond, ClassicProbeFirst: 5 * time.Second,
		Response: 20 * time.Second, WifiJoin: 90 * time.Second,
		OTAStart: 90 * time.Second, OTAAck: 60 * time.Second, OTAComplete: 90 * time.Second,
		OTAPause: 30 * time.Millisecond, OTAPauseClassic: 5 * time.Millisecond, Write: 30 * time.Second,
	}
}

// Options change what a session does by default; the zero value is for production use.
type Options struct {
	Timings  *Timings                         // nil: DefaultTimings
	Now      func() time.Time                 // nil: time.Now
	TargetID func() byte                      // the id of a server write, 1 to 255; nil: random
	Logf     func(format string, args ...any) // nil: silent; never given a secret
}

// maxInbox is how many unread frames are kept of a scale that sends without being asked.
const maxInbox = 1024

type inboxItem struct {
	frame Frame
	err   error
}

// Session speaks to one connected scale. The operations (Probe, SetServer, Install and so on) must
// not overlap; Receive, Disconnected and the accessors may be called at any time.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession
type Session struct {
	timings  Timings
	now      func() time.Time
	targetID func() byte
	logf     func(string, ...any)

	signal, reset chan struct{}

	mu         sync.Mutex
	transport  Transport
	kind       string // "ble" or "classic": the framing chosen by discovery
	spec       model
	decode     func([]byte) ([]Frame, error)
	inbox      []inboxItem
	identity   *identity
	mtu        int
	otaStarted bool
}

// New prepares a session for a candidate model (YOW's key). Attach the transport afterwards, since
// notifications may arrive while it connects.
func New(modelKey string, o Options) (*Session, error) {
	spec, ok := lookup(modelKey)
	if !ok {
		return nil, valueError("Unsupported model")
	}
	s := &Session{
		timings: DefaultTimings(), now: o.Now, targetID: o.TargetID, logf: o.Logf, spec: spec, mtu: spec.mtu,
		kind: "ble", signal: make(chan struct{}, 1), reset: make(chan struct{}, 1),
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
	if spec.classic {
		s.kind = "classic"
		s.decode = (&SerialDecoder{OnReset: func() { notify(s.reset) }}).Feed
	} else {
		s.decode = (&Decoder{}).Feed
	}
	return s, nil
}

// Attach gives the session its open link.
func (s *Session) Attach(t Transport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.transport = t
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

func notify(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (s *Session) push(items ...inboxItem) {
	for _, item := range items {
		if len(s.inbox) < maxInbox {
			s.inbox = append(s.inbox, item)
		}
	}
	notify(s.signal)
}

// Receive takes the bytes of a notification. It is the receive callback of Backend.Connect.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.receive
func (s *Session) Receive(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	frames, err := s.decode(data)
	if err != nil {
		s.push(inboxItem{err: err})
		return
	}
	for _, f := range frames {
		s.push(inboxItem{frame: f})
	}
}

// Disconnected ends a waiting operation. It belongs in the disconnected callback of Backend.Connect.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.disconnected
func (s *Session) Disconnected() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.push(inboxItem{err: errDisconnected})
}

// expired is the error of a wait that ended: the caller's own, or the scale's silence.
func expired(parent context.Context) error {
	if err := parent.Err(); err != nil {
		return err
	}
	return ErrTimeout
}

// next takes the oldest unread frame; wait is parent with the timeout of the operation.
func (s *Session) next(parent, wait context.Context) (Frame, error) {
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
			return Frame{}, expired(parent)
		}
	}
}

// pause sleeps, unless ctx ends first.
func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// write gives one packet to the transport, within the write timeout.
func (s *Session) write(ctx context.Context, packet []byte) error {
	t := s.link()
	if t == nil {
		return errDisconnected
	}
	wctx, cancel := context.WithTimeout(ctx, s.timings.Write)
	defer cancel()
	err := t.Write(wctx, packet)
	if err != nil && wctx.Err() != nil {
		return expired(ctx)
	}
	return err
}

// send frames data for the transport and writes it.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.send
func (s *Session) send(ctx context.Context, data []byte) error {
	if s.kind == "classic" {
		var err error
		if data, err = SerialPacket(data); err != nil {
			return err
		}
	}
	if t := s.link(); t != nil && len(data) > t.MaxWrite() {
		return protocolError("Command exceeds the Bluetooth write limit")
	}
	return s.write(ctx, data)
}

// wait reads frames until the one of this command. An error frame of the scale fails it, and so does
// OTA progress where another reply is expected.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.wait
func (s *Session) wait(ctx context.Context, command uint16, timeout time.Duration) (Frame, error) {
	wctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		f, err := s.next(ctx, wctx)
		switch {
		case err != nil:
			return Frame{}, err
		case f.Command == 0x100:
			value, err := f.Value(0x110)
			if err != nil {
				return Frame{}, err
			}
			if len(value) != 6 {
				return Frame{}, protocolError("Invalid WPP error")
			}
			return Frame{}, protocolError(fmt.Sprintf("Scale rejected command %#x: %d",
				binary.BigEndian.Uint16(value), int32(binary.BigEndian.Uint32(value[2:]))))
		case command == 0x101 && f.Command == 0x128:
			return Frame{}, protocolError("Device requires authentication (WPP 0x0128); no identity returned")
		case f.Command == command:
			return f, nil
		case f.Command >= 0x401 && f.Command <= 0x403:
			return Frame{}, protocolError("Unexpected OTA response order")
		}
		if wctx.Err() != nil {
			return Frame{}, expired(ctx)
		}
	}
}

// request sends a control frame and waits for its reply.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.request
func (s *Session) request(ctx context.Context, command uint16, payload []byte, timeout time.Duration) (Frame, error) {
	packet, err := Encode(command, payload)
	if err != nil {
		return Frame{}, err
	}
	// Each control frame goes in one ATT write; the scale is not assumed to reassemble.
	if s.kind != "classic" && len(packet) > s.writeSize() {
		return Frame{}, protocolError("Control frame exceeds the scale's negotiated MTU")
	}
	if err := s.send(ctx, packet); err != nil {
		return Frame{}, err
	}
	return s.wait(ctx, command, timeout)
}

func (s *Session) writeSize() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mtu
}

var (
	macSeparators = strings.NewReplacer(":", "", "-", "")
	macHex        = regexp.MustCompile(`^[0-9A-F]{12}$`)
	secretHex     = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)
)

var probeRequest = EncodeTLV(0x12a, []byte{1, 1, 0, 0, 0, 1})

// readIdentity asks the scale who it is. Over classic the serial stream is reset first.
func (s *Session) readIdentity(ctx context.Context) (Frame, error) {
	if s.kind != "classic" {
		return s.request(ctx, 0x101, probeRequest, s.timings.Response)
	}
	select {
	case <-s.reset:
	default:
	}
	if err := s.write(ctx, []byte{1, 0}); err != nil {
		return Frame{}, err
	}
	// Some firmware does not echo the reset: give it time instead of requiring a reply.
	select {
	case <-s.reset:
	case <-ctx.Done():
		return Frame{}, ctx.Err()
	case <-time.After(s.timings.ClassicResetWait):
	}
	if err := pause(ctx, s.timings.ClassicSettle); err != nil {
		return Frame{}, err
	}
	reply, err := s.request(ctx, 0x101, probeRequest, s.timings.ClassicProbeFirst)
	if err != nil && IsTimeout(err) && ctx.Err() == nil {
		// The first probe can race the start of a WS-30. Only this read-only request is repeated,
		// on the same stream.
		s.logf("Classic first identity probe timed out; retrying the read-only probe once")
		return s.request(ctx, 0x101, probeRequest, s.timings.Response)
	}
	return reply, err
}

// Probe identifies the scale, which decides what the session may do with it, and returns the
// identity without the secret.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.probe
func (s *Session) Probe(ctx context.Context) (Identity, error) {
	// A failed probe must not leave what an earlier one allowed.
	s.mu.Lock()
	s.identity, s.mtu = nil, s.spec.mtu
	t := s.transport
	s.mu.Unlock()
	reply, err := s.readIdentity(ctx)
	if err != nil {
		return Identity{}, err
	}
	p, err := decodeProbe(reply)
	if err != nil {
		return Identity{}, err
	}
	// A Sleep mat answers the identity request too, also over the pair of the WBS12. Without an
	// identity the session allows nothing else.
	if t.Info().WPPProfile == sleepModel || SleepCandidate(p.name, nil) {
		return Identity{}, valueError("This is a Withings Sleep mat (WSM02), not a scale. It cannot be set up yet")
	}
	p.mac = strings.ToUpper(macSeparators.Replace(p.mac))
	if !macHex.MatchString(p.mac) {
		return Identity{}, protocolError("Probe contains an invalid device identity")
	}
	// The service pair is not a model id: a model is taken over only for the exact identity seen
	// with its pair.
	info := t.Info()
	classic := s.kind == "classic"
	modern := info.WPPProfile == "WBS13"
	spec := s.spec
	promote := func(key, name string, bootloader int64) {
		if !classic && info.WPPProfile == key && p.name == name && p.bootloaderVersion == bootloader && p.hardwareVersion == 0xffffff {
			spec = mustLookup(key)
		}
	}
	if !classic && modern {
		spec = mustLookup("WBS13")
	}
	promote("WBS04", "Body Cardio", 12)
	promote("WBS05", "Body+", 6)
	promote("WBS05S", "Body+", 8)
	// WBS08 (Body Scan) is identified by its service pair; the name and bootloader below still have
	// to match its profile.
	if !classic && info.WPPProfile == "WBS08" {
		spec = mustLookup("WBS08")
	}
	// Never identify Body Comp by the service alone: Sleep uses the same pair.
	if !classic && info.WPPProfile == SharedWPPProfile {
		spec = mustLookup("WBS12")
		if !spec.name.MatchString(p.name) {
			return Identity{}, valueError("Unrecognized identity on the shared WBS12/WSM02 service; setup unavailable")
		}
	}
	mtu := spec.mtu
	if classic {
		if matched, ok := classicModelFor(p.bootloaderVersion, p.name); ok {
			spec = matched
		}
		mtu = spec.mtu
		if spec.classicOTA {
			mtu = 512
		}
	}
	s.mu.Lock()
	s.spec, s.mtu = spec, mtu
	s.mu.Unlock()
	supported := spec.name.MatchString(p.name) &&
		p.bootloaderVersion == spec.bootloader &&
		(spec.hardware == 0 || p.hardwareVersion == spec.hardware) &&
		(!spec.requireModern || modern) &&
		(spec.key != "WBS04" || info.WPPProfile == "WBS04") &&
		(spec.key != "WBS05" || info.WPPProfile == "WBS05" || (classic && spec.classicOTA)) &&
		(spec.key != "WBS05S" || info.WPPProfile == "WBS05S") &&
		(slices.Contains([]string{"WBS13", "WBS04", "WBS05", "WBS05S", "WBS08"}, spec.key) || !info.IdentityOnly)
	// TEMPORARY diagnostic for a WBS08 "not supported" report; remove once resolved.
	s.logf("DEBUG supported=%v spec=%s name=%q wantName=%q bootloader=%d wantBootloader=%d hardware=%d wantHardware=%d classic=%v modern=%v wppProfile=%q identityOnly=%v",
		supported, spec.key, p.name, spec.name.String(), p.bootloaderVersion, spec.bootloader, p.hardwareVersion, spec.hardware, classic, modern, info.WPPProfile, info.IdentityOnly)
	// A factory-new Body Smart answers with an empty secret: show the identity without it.
	if !secretHex.MatchString(p.secret) && ((supported && spec.key != "WBS13") || p.secret != "") {
		return Identity{}, protocolError("Probe contains an invalid device identity")
	}
	// v551 does not know command 0x155: finish the probe so that the user can be sent to classic.
	legacy := spec.key == "WBS06" && p.firmwareVersion == legacyWBS06
	if !classic && supported && !legacy {
		if err := s.negotiate(ctx, spec, t.MaxWrite()); err != nil {
			return Identity{}, err
		}
	}
	at := s.now().UTC()
	s.mu.Lock()
	s.identity = &identity{probeData: p, model: spec.key, observed: at, supported: supported}
	s.otaStarted = false
	s.mu.Unlock()
	out, _ := s.Identity() // set above
	if out.ConnectionWarning != nil {
		s.logf("%s", *out.ConnectionWarning)
	}
	return out, nil
}

// negotiate asks a BLE scale how long a write may be.
func (s *Session) negotiate(ctx context.Context, spec model, maxWrite int) error {
	reply, err := s.request(ctx, 0x155, EncodeTLV(0x990, []byte{2, 0}), s.timings.Response)
	if err != nil {
		return err
	}
	var mtu int
	if spec.key == "WBS13" {
		// Its handler answers 0x990, the biggest packet, and 0x992, the ATT MTU minus three.
		packet, err := reply.Value(0x990)
		if err != nil {
			return err
		}
		att, err := reply.Value(0x992)
		if err != nil {
			return err
		}
		if len(packet) != 2 || len(att) != 2 {
			return protocolError("Invalid WBS13 MTU response")
		}
		a, b := int(binary.BigEndian.Uint16(packet)), int(binary.BigEndian.Uint16(att))
		if a < 20 || a > 512 || b < 20 || b > 512 {
			return protocolError("Invalid WBS13 MTU limits")
		}
		mtu = min(a, b, maxWrite)
	} else {
		values, err := reply.TLVs()
		if err != nil {
			return err
		}
		for _, v := range values {
			for i := 0; i+1 < len(v.Value); i += 2 {
				n := int(binary.BigEndian.Uint16(v.Value[i:]))
				if n >= 20 && n <= 512 && (mtu == 0 || n < mtu) {
					mtu = n
				}
			}
		}
		if mtu == 0 {
			mtu = 20
		}
	}
	s.mu.Lock()
	s.mtu = mtu
	s.mu.Unlock()
	return nil
}
