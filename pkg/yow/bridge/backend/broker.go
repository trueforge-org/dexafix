package bridgebackend

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	bridgerecord "github.com/trueforge-org/dexafix/pkg/yow/bridge/record"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// Actor is the user behind a command, and the household whose bridge it is for (0: none).
type Actor struct {
	UserID    int64  `json:"user"`
	Household int64  `json:"household,omitempty"`
	IP        string `json:"ip"`
	ChangeID  int64  `json:"change,omitempty"` // registered device chosen on the page
}

func (a Actor) holder() holder { return holder{a.UserID, a.Household} }

// holder names one bridge's owner: a person, for one household (0: none). A person pairs one bridge
// for each, and nothing of one reaches the panels of another, not even the same person's.
type holder struct{ user, household int64 }

// Enrolment is a scale record taken from the reply to a device.enroll the user asked for. The
// household is that of the bridge's pairing, never what the browser or the bridge says.
type Enrolment struct {
	Record          yowprofile.Record
	Label, TimeZone string
	HouseholdID     int64
}

// Refusal is an error of Config.Enrol whose text the panel may show.
type Refusal string

func (r Refusal) Error() string { return string(r) }

// Timings are the broker's clocks; a zero value is the default.
type Timings struct {
	Lease                 time.Duration // bridgeproto.Lease: a silent bridge is gone
	Fast, Medium, Idle    time.Duration // the poll: 250 ms, 1 s, 5 s
	FastFor, MediumFor    time.Duration // for 30 s after a message fast, up to 2 min medium, then idle
	Sync, Recheck, UIPing time.Duration // 30 s each
	Pending               time.Duration // 10 min: a command without any reply is forgotten
	Stale                 time.Duration // 30 s: a command relayed to the bridge's instance and not taken is removed
	Transfer              time.Duration // 60 s: a firmware image is moved to a bridge within this
	Busy                  time.Duration // 250 ms: before a command a busy bridge refused is asked again
	Prepare               time.Duration // 5 min: how long a firmware.generate waits for the image
	Poll                  time.Duration // 2 s: how often it is looked whether the image is there
	// Now is the clock of the command budget; nil means time.Now. Tests stop it.
	Now func() time.Time
}

func (t Timings) withDefaults() Timings {
	def := func(v *time.Duration, d time.Duration) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&t.Lease, bridgeproto.Lease)
	def(&t.Fast, 250*time.Millisecond)
	def(&t.Medium, time.Second)
	def(&t.Idle, 5*time.Second)
	def(&t.FastFor, 30*time.Second)
	def(&t.MediumFor, 2*time.Minute)
	def(&t.Sync, 30*time.Second)
	def(&t.Recheck, 30*time.Second)
	def(&t.UIPing, 30*time.Second)
	def(&t.Pending, 10*time.Minute)
	def(&t.Stale, 30*time.Second)
	def(&t.Transfer, time.Minute)
	def(&t.Busy, 250*time.Millisecond)
	def(&t.Prepare, 5*time.Minute)
	def(&t.Poll, 2*time.Second)
	return t
}

// The caps of sockets and commands.
const (
	// MaxUIPerPairing counts the panels of one person for one household, MaxUIPerUser those of the
	// person for all of them.
	MaxUIPerPairing = 4
	MaxUIPerUser    = 8
	MaxUI           = 128
	// MaxBridgeSockets counts the bridge sockets of one instance, replaced ones that still close too.
	// A pairing has one and, for a reconnect, a second; a person, over all households, has no more than
	// MaxBridgeSocketsPerUser, so that one with many cannot take the instance's.
	MaxBridgeSockets           = 32
	MaxBridgeSocketsPerPairing = 2
	MaxBridgeSocketsPerUser    = 4
	// ReservedBridgeSockets and ReservedUI of the caps of the instance are kept for those Config.Reserved
	// names, so that others cannot fill them all.
	ReservedBridgeSockets = 4
	ReservedUI            = 16
	// outQueue is how many messages may wait for a bridge that reads slowly.
	outQueue = 32
	// CommandsPerSecond is per pairing.
	CommandsPerSecond = 20
	// EventsPerSecond and EventBurst bound what a bridge may send; more closes its socket.
	EventsPerSecond = 100
	EventBurst      = 400
	uiQueue         = 64
	// readLimit is above the message cap, so that an oversize message is dropped and not fatal.
	readLimit = 4 * bridgeproto.MaxMessageBytes
)

// writeTimeout bounds one write or ping; tests shorten it.
var writeTimeout = 10 * time.Second

// Config is what the broker needs of its host.
type Config struct {
	Store Store
	Relay Relay
	// SleepOwner checks active household ownership. SleepHost returns the configured
	// HTTPS hostname, or empty when disabled. Missing callbacks deny access.
	SleepOwner func(ctx context.Context, userID, householdID int64) bool
	SleepHost  func(ctx context.Context) string
	// SleepBuild reports whether this SHA-256 is of a pinned patched build of the mat: nothing else is
	// installed, and nothing at all without the callback.
	SleepBuild func(sha256 string) bool
	// SleepEnrol adds the Sleep mat of a validated sleep.enroll reply as a pending device.
	// SleepAccount returns its sealed account credentials for the server-only sleep.set_account.
	// SleepComplete verifies both secrets are sealed before the set-up may complete. A missing
	// callback refuses the sleep enrolment flow.
	SleepEnrol    func(ctx context.Context, actor Actor, e SleepEnrolment) error
	SleepAccount  func(ctx context.Context, actor Actor, mac string) (SleepAccount, error)
	SleepComplete func(ctx context.Context, actor Actor, mac string) error
	// ChangeTarget rechecks device ownership and allowed destinations. ChangeKey reads the
	// selected mat's existing key only after checking the challenge MAC against that device.
	ChangeTarget func(context.Context, Actor, bridgeproto.Command) (ChangeTarget, error)
	ChangeKey    func(context.Context, Actor, string) (string, error)
	// Enrol adds the scale of a device.enroll reply.
	Enrol func(ctx context.Context, actor Actor, e Enrolment) error
	// Audit records a command; detail holds no secret.
	Audit func(ctx context.Context, actor Actor, detail string)
	// Observe records a successful identity probe for the authenticated holder of the paired bridge.
	Observe func(ctx context.Context, userID int64, observation Observation)
	// Allowed, when set, says whether a user may still have a bridge for a household. It is asked
	// when the bridge connects, on every ping, every recheck of a panel and before an enrolment:
	// false revokes the pairing, and an error closes the bridge's socket.
	Allowed func(ctx context.Context, userID, householdID int64) (bool, error)
	// Reserved, when set, says whether a user may use the sockets kept back; without it anybody may.
	Reserved func(ctx context.Context, userID int64) bool
	// Paired, when set, is told of a new pairing.
	Paired func(ctx context.Context, userID, householdID int64)
	// Firmware is the server's firmware store (transfer.go).
	Firmware Firmware
	Timings  Timings
}

// The refusals of a command; their texts are YOW's where it has one.
var (
	ErrDisconnected = errors.New("The bridge is disconnected")
	ErrNoPanel      = errors.New("Reconnect the browser's bridge panel")
	ErrReused       = errors.New("Command ID was reused")
	ErrPendingFull  = errors.New("Too many pending commands")
	ErrRate         = errors.New("Too many commands; slow down")
	ErrTooMany      = errors.New("Too many open bridge panels")
	ErrSlowBridge   = errors.New("The bridge is not keeping up; try again")
	ErrSleepBusy    = errors.New("The Sleep mat is being added; wait until it is done")
	errNotAllowed   = errors.New("the user may no longer add scales")
)

type pending struct {
	fingerprint, replyTo, name string
	target                     string // the operation that operation.get asks about
	operation                  string
	at                         time.Time   // of the command or its latest reply
	conn                       *helperConn // the socket it was queued for
	change                     *changeProbe
}

type enrolWanted struct {
	actor           Actor
	label, timeZone string
	at              time.Time
}

// Broker routes between the bridges and the browsers of the users who paired them. Nothing of one
// bridge reaches another user, or the panels of the same user for another household: what is about
// one bridge is in its line.
type Broker struct {
	cfg      Config
	t        Timings
	instance string
	rate     *edge.Limiter

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	wake   chan struct{}

	pubMu sync.Mutex         // one writer of relay rows at a time, so that their ids are in order
	sent  map[string][]int64 // the ids of the rows written per channel and direction, to trim them

	mu      sync.Mutex
	lines   map[string]*line // by helper id, or noBridge(holder)
	helpers int              // bridge sockets still open
	sockets map[holder]int   // those of one pairing
	uis     map[string]*uiConn
	closed  bool
}

// line is what this instance knows of one bridge. A holder with panels and no bridge has one without
// an id.
type line struct {
	id string // the helper id
	holder

	helper      *helperConn
	run         string // the bridge process that connected last
	snapshot    json.RawMessage
	pending     map[string]pending
	enrols      map[string]enrolWanted // by operation id
	sleeps      map[string]sleepWanted // by operation id
	sleepFlow   *sleepFlow             // the server's set_account sequence for a sleep.enroll reply
	sleepMAC    string                 // the enrolled mat on this connection, for sleep.complete
	change      *changeProbe           // signed-in mat, bound to this bridge socket and Bluetooth link
	sleepProbed string                 // the MAC of the last probed mat on this connection
	remote      time.Time              // until when another instance has panels
	cursor      int64                  // the last relay message for panels that was read
	origin      string                 // the instance that last wrote for panels
	synced      time.Time
	active      time.Time // the last message, for the pace of the poll
	polled      time.Time
	transfer    *transfer // the firmware image that moves to the bridge
}

// New returns a broker; Close ends it.
func New(cfg Config) *Broker {
	ctx, cancel := context.WithCancel(context.Background())
	b := &Broker{cfg: cfg, t: cfg.Timings.withDefaults(), instance: randomHex(8),
		rate: &edge.Limiter{Rate: CommandsPerSecond, Burst: CommandsPerSecond, Now: cfg.Timings.Now},
		ctx:  ctx, cancel: cancel, wake: make(chan struct{}, 1), sent: map[string][]int64{},
		lines: map[string]*line{}, sockets: map[holder]int{}, uis: map[string]*uiConn{}}
	b.wg.Add(1)
	go b.poll()
	return b
}

func noBridge(h holder) string {
	return "user " + strconv.FormatInt(h.user, 10) + " household " + strconv.FormatInt(h.household, 10)
}

func newLine(id string, h holder) *line {
	return &line{id: id, holder: h, polled: time.Now(), pending: map[string]pending{}, enrols: map[string]enrolWanted{}, sleeps: map[string]sleepWanted{}}
}

// lineOf is the line of the holder: the one with the bridge's socket if there is one. The caller
// holds mu.
func (b *Broker) lineOf(h holder) *line {
	var found *line
	for _, l := range b.lines {
		if l.holder == h && (found == nil || l.helper != nil) {
			found = l
		}
	}
	return found
}

// lineFor is the line of a pairing. It takes the place of the holder's other lines without a socket.
// The caller holds mu.
func (b *Broker) lineFor(br bridgerecord.Bridge) *line {
	l := b.lines[br.HelperID]
	if l == nil {
		l = newLine(br.HelperID, holder{br.UserID, br.HouseholdID})
		b.lines[l.id] = l
	}
	for key, old := range b.lines {
		if old != l && old.holder == l.holder && old.helper == nil {
			if old.active.After(l.active) {
				l.active = old.active
			}
			delete(b.lines, key)
		}
	}
	return l
}

// localHelper is the socket of the holder's bridge when this instance has it.
func (b *Broker) localHelper(h holder) *helperConn {
	b.mu.Lock()
	defer b.mu.Unlock()
	if l := b.lineOf(h); l != nil {
		return l.helper
	}
	return nil
}

// limit is a cap of the instance for a user: all of it for those the rest is kept for.
func (b *Broker) limit(ctx context.Context, user int64, all, reserved int) int {
	if b.cfg.Reserved == nil || b.cfg.Reserved(ctx, user) {
		return all
	}
	return all - reserved
}

func (b *Broker) allowed(ctx context.Context, user, household int64) (bool, error) {
	if b.cfg.Allowed == nil {
		return true, nil
	}
	return b.cfg.Allowed(ctx, user, household)
}

// checkRights revokes the holder's pairing once the user may no longer have it.
func (b *Broker) checkRights(ctx context.Context, h holder) {
	br, err := b.cfg.Store.BridgeOfUser(ctx, h.user, h.household, time.Now())
	if errors.Is(err, bridgerecord.ErrNotFound) {
		return
	}
	ok := true
	if err == nil {
		ok, err = b.allowed(ctx, br.UserID, br.HouseholdID)
	}
	if err == nil && !ok {
		err = b.Revoke(ctx, br.HelperID)
	}
	if err != nil {
		log.Warn().Err(err).Msg("could not check who may have the bridge")
	}
}

// Close closes every socket and stops the poll.
func (b *Broker) Close() {
	b.mu.Lock()
	b.closed = true
	for _, l := range b.lines {
		if l.helper != nil {
			l.helper.close(websocket.StatusGoingAway, "Server stopping")
		}
	}
	for _, u := range b.uis {
		u.close()
	}
	b.mu.Unlock()
	b.cancel()
	b.wg.Wait()
}

// touch notes a message of a holder's bridge or panel, so that the poll is fast for a while.
func (b *Broker) touch(h holder) {
	now := time.Now()
	b.mu.Lock()
	for _, l := range b.lines {
		if l.holder == h {
			l.active = now
		}
	}
	b.mu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// clientPrefix starts the ids of the panels of one holder.
func clientPrefix(h holder) string {
	return "u" + strconv.FormatInt(h.user, 10) + "-h" + strconv.FormatInt(h.household, 10) + "-"
}

// Command takes a command of a panel to the bridge, on this instance or another.
//
// yow:mirror server/ts/bridge.ts#command
func (b *Broker) Command(ctx context.Context, actor Actor, c bridgeproto.Command) error {
	if !strings.HasPrefix(c.ReplyTo, clientPrefix(actor.holder())) {
		return ErrNoPanel
	}
	if !b.rate.Allow(clientPrefix(actor.holder())) {
		return ErrRate
	}
	if err := b.mayPrepare(ctx, actor, c); err != nil {
		return err
	}
	h := b.localHelper(actor.holder())
	var helperID, run string // of a bridge on another instance
	if h == nil {
		st, err := b.Status(ctx, actor.UserID, actor.Household)
		if err != nil {
			return err
		}
		if !st.Connected {
			return ErrDisconnected
		}
		helperID = st.HelperID
		if actor.ChangeID != 0 {
			if _, err := b.changeTarget(ctx, actor, c); err != nil {
				return err
			}
			run = st.Run
		} else if bridgeproto.IsSleepCommand(c.Name) {
			run, err = b.sleepRun(ctx, actor, c, helperID)
			if err != nil {
				return err
			}
		}
	}
	// The record of the command comes before it is sent: nothing is done unrecorded.
	if detail, ok := auditDetail(c); ok {
		if actor.ChangeID != 0 {
			detail += " device=" + strconv.FormatInt(actor.ChangeID, 10)
		}
		b.cfg.Audit(ctx, actor, detail)
	}
	defer b.touch(actor.holder())
	if h != nil {
		return b.dispatch(h, actor, c)
	}
	id, err := b.publishID(ctx, helperID, dirDown, relayRecord{Type: relayCommand, Helper: run, Actor: actor, Message: c.Encode()})
	if err == nil {
		b.expireRelayed(id)
	}
	return err
}

// auditDetail describes a command without its secrets. The transfer of bytes is not recorded one
// chunk at a time: the begin and the finish of it are.
func auditDetail(c bridgeproto.Command) (string, bool) {
	if bridgeproto.IsSleepCommand(c.Name) {
		return "name=" + c.Name, true
	}
	if c.Name == bridgeproto.CmdArtifactChunk || c.Name == bridgeproto.CmdArtifactRead {
		return "", false
	}
	var p map[string]any
	_ = json.Unmarshal(c.Parameters, &p) // validated
	out := "name=" + c.Name + " operation=" + c.OperationID
	for _, k := range []string{"model", "recipe", "host", "transport", "ssid", "artifactId", "sha256", "confirmation", "label", "timeZone"} {
		if v, ok := p[k].(string); ok {
			out += " " + k + "=" + strconv.Quote(v)
		}
	}
	return out, true
}

// dispatch sends a command to the bridge of this instance, if it is the actor's own.
func (b *Broker) dispatch(h *helperConn, actor Actor, c bridgeproto.Command) error {
	var p struct{ Label, TimeZone, OperationID, Model, Recipe string }
	_ = json.Unmarshal(c.Parameters, &p) // validated
	l := h.line
	if l.holder != actor.holder() { // a line's holder never changes
		return ErrDisconnected
	}
	if strings.HasPrefix(c.ID, serverPrefix) || strings.HasPrefix(c.OperationID, serverPrefix) {
		return ErrReused // those are the server's own
	}
	if err := b.mayPrepare(b.ctx, actor, c); err != nil { // the right may be gone since it was sent
		return err
	}
	sleep := bridgeproto.IsSleepCommand(c.Name)
	if sleep && h.line.id != h.id {
		return ErrDisconnected
	}
	if actor.ChangeID == 0 && sleep && c.Name == bridgeproto.CmdSleepComplete && b.cfg.SleepComplete != nil {
		mac := b.sleepMACFor(h)
		if mac == "" {
			return ErrSleepDenied
		}
		if err := b.cfg.SleepComplete(b.ctx, actor, mac); err != nil {
			return err
		}
	}
	var change ChangeTarget
	if actor.ChangeID != 0 {
		var err error
		change, err = b.changeTarget(h.ctx, actor, c)
		if err != nil {
			return err
		}
	} else if sleep {
		run, err := b.sleepRun(b.ctx, actor, c, h.id)
		if err != nil {
			return err
		}
		if run != h.run {
			return ErrDisconnected
		}
	}
	now := time.Now()
	want := pending{fingerprint: c.Fingerprint(), replyTo: c.ReplyTo, name: c.Name, target: p.OperationID, operation: c.OperationID, at: now}
	b.mu.Lock()
	if l.sleepFlow != nil && c.Name != bridgeproto.CmdDescribe {
		b.mu.Unlock()
		return ErrSleepBusy
	}
	if actor.ChangeID != 0 {
		if l.helper != h {
			b.mu.Unlock()
			return ErrDisconnected
		}
		if err := l.checkChange(h, actor, c, change); err != nil {
			b.mu.Unlock()
			return err
		}
		if c.Name == bridgeproto.CmdSleepChangeProbe {
			want.change = &changeProbe{actor: actor, command: c, mac: change.MAC, helper: h}
		}
	}
	if sleep && (l.helper != h || !sleepLink(l.snapshot, c)) {
		b.mu.Unlock()
		return ErrDisconnected
	}
	if strings.HasPrefix(c.Name, "artifact.") && matArtifact(l.snapshot) {
		b.mu.Unlock()
		return ErrSleepDenied
	}
	if sleep && (c.Name == bridgeproto.CmdSleepConnect || c.Name == bridgeproto.CmdSleepDisconnect || c.Name == bridgeproto.CmdSleepProbe) {
		l.sleepMAC, l.sleepProbed, l.change = "", "", nil
	}
	l.expire(now, b.t.Pending)
	done, stopped, err := b.admit(h, c, want)
	// The bridge makes no image, so its firmware.generate never goes to it (a closed broker's sockets
	// take nothing).
	if !done && c.Name == bridgeproto.CmdFirmwareGenerate && !b.closed {
		b.startImage(h, actor, c, p.Model, p.Recipe)
		b.mu.Unlock()
		return nil
	}
	if done {
		b.mu.Unlock()
		if stopped {
			b.send(l, c.ReplyTo, marshal(bridgeproto.BrowserEvent{Protocol: bridgeproto.Protocol, Version: bridgeproto.Version,
				Kind: bridgeproto.KindResult, ID: c.ID, OperationID: c.OperationID, Name: c.Name, Result: marshal(map[string]bool{"stopped": true})}))
		}
		return err
	}
	if actor.ChangeID != 0 && bridgeproto.SleepChangeWrite(c.Name) {
		var params map[string]json.RawMessage
		_ = json.Unmarshal(c.Parameters, &params) // validated
		params["change"] = json.RawMessage(`true`)
		c.Parameters = marshal(params)
	}
	// Queueing never waits, so it is done under the lock: nothing is pending that was not queued.
	if err := h.write(c.Encode()); err != nil {
		b.mu.Unlock()
		return err
	}
	want.conn = h
	l.pending[c.ID] = want
	if c.Name == bridgeproto.CmdEnroll {
		if len(l.enrols) >= bridgeproto.MaxPendingCommands {
			clear(l.enrols) // replies that never came
		}
		l.enrols[c.OperationID] = enrolWanted{actor: actor, label: p.Label, timeZone: p.TimeZone, at: now}
	}
	if c.Name == bridgeproto.CmdSleepEnroll {
		if len(l.sleeps) >= bridgeproto.MaxPendingCommands {
			clear(l.sleeps)
		}
		var dev *string
		if c.DeviceID != nil {
			s := *c.DeviceID
			dev = &s
		}
		var gen *int64
		if c.ConnectionGeneration != nil {
			n := *c.ConnectionGeneration
			gen = &n
		}
		l.sleeps[c.OperationID] = sleepWanted{actor: actor, label: p.Label, timeZone: p.TimeZone, deviceID: dev, generation: gen, at: now}
	}
	b.mu.Unlock()
	return nil
}

// admit settles the commands that do not go to the bridge: done is true for those, refused with err
// or already taken care of. The caller holds mu.
func (b *Broker) admit(h *helperConn, c bridgeproto.Command, want pending) (done, stopped bool, err error) {
	l := h.line
	if l.transfer != nil {
		if handled, stopped, err := b.duringTransfer(l, c, want.target); handled {
			return true, stopped, err
		}
	}
	old, ok := l.pending[c.ID]
	switch {
	case ok && old.fingerprint != want.fingerprint:
		return true, false, ErrReused
	case !ok && len(l.pending) >= bridgeproto.MaxPendingCommands:
		return true, false, ErrPendingFull
	}
	// The same command again, while the socket it went to is still there, is not sent twice.
	return ok && old.conn == h, false, nil
}

// expire forgets the commands whose replies never came: a bridge that reconnects drops the replies it
// had queued. The caller holds mu.
func (l *line) expire(now time.Time, after time.Duration) {
	for id, p := range l.pending {
		if now.Sub(p.at) > after {
			delete(l.pending, id)
		}
	}
	for id, w := range l.enrols {
		if now.Sub(w.at) > after {
			delete(l.enrols, id)
		}
	}
	for id, w := range l.sleeps {
		if now.Sub(w.at) > after {
			delete(l.sleeps, id)
		}
	}
}

// handle takes one message of the bridge. It reports whether the bridge is still to be listened to.
//
// yow:mirror server/ts/bridge.ts#message
func (b *Broker) handle(h *helperConn, raw []byte) bool {
	e, err := bridgeproto.ParseEvent(raw)
	switch {
	case errors.Is(err, bridgeproto.ErrNotJSON):
		h.close(bridgeproto.CloseNotJSON, "Invalid JSON")
		return false
	case errors.Is(err, bridgeproto.ErrProtocol):
		h.close(bridgeproto.CloseProtocol, "Unsupported protocol")
		return false
	case err != nil:
		log.Debug().Err(err).Msg("dropped a message of the bridge")
		return h.alive()
	}
	if !h.alive() {
		return false
	}
	if e.Kind == bridgeproto.KindPing {
		if !b.renew(h) {
			return false
		}
		_ = h.write(bridgeproto.Pong()) // a bridge that reads nothing is cut off by the writer
		return true
	}
	l := h.line
	b.touch(l.holder)
	if strings.HasPrefix(e.ID, serverPrefix) {
		b.reply(l, e)
		return true
	}
	if snap, ok := e.Snapshot(); ok {
		b.mu.Lock()
		if l.helper != h {
			b.mu.Unlock()
			return false
		}
		l.snapshot = withoutServerOperation(safeSleepFields(snap))
		moving := l.transfer != nil && !l.transfer.preparing // its many snapshots would drown a slow panel: one follows
		b.mu.Unlock()
		if !moving {
			b.announce(l, b.listening(l))
		}
	}
	if e.Kind == bridgeproto.KindHello || e.Kind == bridgeproto.KindSnapshot {
		return true
	}
	b.mu.Lock()
	p, found := l.pending[e.ID]
	b.mu.Unlock()
	if bridgeproto.IsSleepCommand(e.Name) || bridgeproto.IsSleepCommand(p.name) {
		if !found || p.conn != h || p.operation != e.OperationID || p.name != e.Name {
			return true
		}
	}
	if op, ok := e.Operation(); ok {
		b.operation(l, safeSleepFields(op))
	}
	out, _ := e.Browser() // every other kind is relayed
	if bridgeproto.IsSleepCommand(e.Name) && len(out.Error) != 0 {
		out.Error = sleepFailure
	}
	out.Progress = safeSleepFields(out.Progress)
	if e.Name == bridgeproto.CmdDescribe || e.Name == bridgeproto.CmdOperationGet {
		out.Result = safeSleepFields(out.Result)
	}
	if e.Kind == bridgeproto.KindResult && e.Name == bridgeproto.CmdSleepProbe {
		var id struct {
			MAC string `json:"mac"`
		}
		if json.Unmarshal(e.RawResult(), &id) == nil {
			if mac := sleepMAC(id.MAC); mac != "" {
				b.mu.Lock()
				if l.helper == h {
					l.sleepProbed = mac
				}
				b.mu.Unlock()
			}
		}
	}
	if e.Kind == bridgeproto.KindResult && e.Name == bridgeproto.CmdDescribe {
		out.Result = withoutServerOperation(out.Result)
	}
	b.mu.Lock()
	route, known := l.pending[e.ID]
	operation := e.OperationID
	if known && route.name == bridgeproto.CmdOperationGet {
		operation = route.target // a reply that was lost may be asked for again
	}
	if known { // a command that is heard of is not forgotten
		route.at = time.Now()
		l.pending[e.ID] = route
	}
	want, enrol := l.enrols[operation]
	if enrol {
		want.at = time.Now()
		l.enrols[operation] = want
	}
	sleepWant, sleepEnrol := l.sleeps[operation]
	if sleepEnrol {
		sleepWant.at = time.Now()
		l.sleeps[operation] = sleepWant
	}
	b.mu.Unlock()
	to := e.ReplyTo
	if known {
		to = route.replyTo
	}
	send := true
	if e.Final() {
		if enrol {
			out = b.enrol(l, e, operation, want, out)
		}
		if sleepEnrol {
			b.mu.Lock()
			delete(l.sleeps, operation)
			b.mu.Unlock()
		}
		b.mu.Lock()
		var observed Observation
		var record bool
		if known && b.cfg.Observe != nil {
			observed, record = observationReply(h, out, route)
		}
		delete(l.pending, e.ID)
		if known && route.name == bridgeproto.CmdOperationGet && e.Settles(route.target) {
			for id, p := range l.pending {
				if p.operation == route.target {
					delete(l.pending, id)
				}
			}
		}
		b.mu.Unlock()
		if record {
			b.cfg.Observe(b.ctx, l.user, observed)
		}
		if sleepEnrol && e.Kind == bridgeproto.KindResult {
			if got, ok, err := e.SleepEnrolment(time.Now()); !ok {
				// not a sleep.enroll reply
			} else if err != nil {
				out = sleepEnrolFailure(out, "The bridge sent an unsupported Sleep mat record.", false)
			} else if err := b.startSleepEnrol(h, l, sleepWant, got, out, to); err != nil {
				out = sleepEnrolFailure(out, "The Sleep mat could not be added.", true)
			} else {
				send = false
			}
		}
	}
	if known && route.change != nil && e.Kind == bridgeproto.KindResult {
		if err := b.startMatChange(route.change, e, out); err == nil {
			send = false
		} else {
			out = sleepEnrolError(out, err, "The Sleep mat could not be signed in.")
		}
	}
	if send && to != "" {
		b.send(l, to, marshal(out))
	}
	return true
}

// enrol adds the scale of a reply to device.enroll. The panel gets the reply, or an error when the
// scale could not be added.
func (b *Broker) enrol(l *line, e bridgeproto.Event, operation string, want enrolWanted, out bridgeproto.BrowserEvent) bridgeproto.BrowserEvent {
	got, ok, err := e.Enrolment(time.Now())
	if !ok && (e.Kind == bridgeproto.KindResult || e.Name != bridgeproto.CmdEnroll) {
		return out // the reply to another command of the same operation
	}
	b.mu.Lock()
	delete(l.enrols, operation)
	b.mu.Unlock()
	if !ok {
		return out // the enrolment failed at the bridge
	}
	if err == nil {
		if got.TimeZone == "" {
			got.TimeZone = want.timeZone
		}
		// Asked again at this moment: the pairing may have outlived the right to it.
		var ok bool
		if ok, err = b.allowed(b.ctx, l.user, l.household); err == nil && !ok {
			err = errNotAllowed
		}
	}
	if err == nil {
		err = b.cfg.Enrol(b.ctx, want.actor, Enrolment{Record: got.Record, Label: want.label, TimeZone: got.TimeZone, HouseholdID: l.household})
	}
	if err != nil {
		log.Warn().Err(err).Msg("could not add the scale the bridge enrolled")
		message, retryable := "The server could not add the scale.", true
		var refused Refusal
		if errors.As(err, &refused) {
			message, retryable = string(refused), false
		}
		out.Kind, out.Result = bridgeproto.KindError, nil
		out.Error = marshal(map[string]any{"code": "enrol_failed", "message": message, "retryable": retryable})
	}
	return out
}

// operation keeps the state of a firmware update and tells the user's panels.
func (b *Broker) operation(l *line, op json.RawMessage) {
	b.mu.Lock()
	var snap map[string]json.RawMessage
	if json.Unmarshal(l.snapshot, &snap) == nil && snap != nil {
		snap["activeOperation"] = op
		l.snapshot = marshal(snap)
	}
	remote := time.Now().Before(l.remote)
	b.mu.Unlock()
	b.broadcast(l, marshal(bridgeproto.UIMessage{Kind: bridgeproto.UIOperation, Connected: true, Operation: op}), remote)
}

// connection describes the holder's bridge to a panel.
func (b *Broker) connection(h holder, kind, client string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := bridgeproto.UIMessage{Kind: kind, ClientID: client}
	if l := b.lineOf(h); l != nil && l.helper != nil {
		m.Connected, m.HelperID, m.Snapshot = true, l.id, l.snapshot
		if l.transfer != nil {
			m.Snapshot = withTransfer(l.snapshot, l.transfer)
		}
	}
	return marshal(m)
}

// listening reports whether another instance is known to have panels for the line.
func (b *Broker) listening(l *line) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return time.Now().Before(l.remote)
}

// heard notes that another instance has panels.
func (b *Broker) heard(l *line) {
	b.mu.Lock()
	l.remote = time.Now().Add(3 * b.t.Sync)
	b.mu.Unlock()
}

// announce tells the holder's panels that the bridge or its snapshot changed; remote also those of
// other instances.
func (b *Broker) announce(l *line, remote bool) {
	b.broadcast(l, b.connection(l.holder, bridgeproto.UIConnection, ""), remote)
}

func (b *Broker) broadcast(l *line, msg []byte, remote bool) {
	b.mu.Lock()
	for _, u := range b.uis {
		if u.holder == l.holder {
			u.send(msg)
		}
	}
	b.mu.Unlock()
	if remote {
		b.toPanels(l.id, "", msg)
	}
}

// toHolder gives a message to every panel of the line's holder, wherever it is.
func (b *Broker) toHolder(l *line, msg []byte) { b.broadcast(l, msg, b.listening(l)) }

// send gives a message to one panel, wherever it is. The bridge names the panel, so it is only ever
// one of the holder's own.
func (b *Broker) send(l *line, client string, msg []byte) {
	if !strings.HasPrefix(client, clientPrefix(l.holder)) {
		return
	}
	b.mu.Lock()
	u := b.uis[client]
	if u != nil {
		u.send(msg)
	}
	b.mu.Unlock()
	if u == nil && b.listening(l) {
		b.toPanels(l.id, client, msg)
	}
}

func (b *Broker) toPanels(helperID, to string, msg []byte) {
	if err := b.publish(b.ctx, helperID, dirUp, relayRecord{To: to, Message: msg}); err != nil && b.ctx.Err() == nil {
		log.Warn().Err(err).Msg("could not relay a message of the bridge")
	}
}

// Revoke ends the pairing and closes the bridge's socket, wherever it is.
func (b *Broker) Revoke(ctx context.Context, helperID string) error {
	if err := b.cfg.Store.RevokeBridge(ctx, helperID); err != nil {
		return err
	}
	l := b.revoked(helperID)
	err := b.dropCommands(ctx, helperID) // what waits for the revoked bridge is never sent
	// Another instance may hold its socket, also when this one had one: the bridge may have moved
	// there without this instance having read that yet.
	err = errors.Join(err, b.publish(ctx, helperID, dirDown, relayRecord{Type: relayRevoke, Helper: helperID}))
	if l != nil {
		b.touch(l.holder)
	}
	return err
}

// revoked closes the socket of a revoked pairing on this instance, and tells the panels. The line is
// nil when this instance knows nothing of the bridge.
func (b *Broker) revoked(helperID string) (l *line) {
	b.mu.Lock()
	if l = b.lines[helperID]; l != nil && l.helper != nil {
		l.helper.close(bridgeproto.CloseRevoked, "Pairing revoked")
		l.helper, l.snapshot = nil, nil
		l.sleepMAC, l.sleepProbed = "", ""
		clear(l.pending)
		clear(l.enrols)
		clear(l.sleeps)
		if f := l.sleepFlow; f != nil {
			l.sleepFlow = nil
			f.cancel()
		}
	}
	b.mu.Unlock()
	if l != nil {
		b.announce(l, true)
	} else {
		b.toPanels(helperID, "", marshal(bridgeproto.UIMessage{Kind: bridgeproto.UIConnection}))
	}
	return l
}

func marshal(v any) []byte {
	b, _ := json.Marshal(v) // strings, booleans and decoded JSON cannot fail
	return b
}
