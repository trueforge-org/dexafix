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
	yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"
)

// Actor is the administrator behind a command.
type Actor struct {
	AdminID int64  `json:"admin"`
	IP      string `json:"ip"`
}

// Enrolment is a scale record taken from the reply to a device.enroll the administrator asked for.
type Enrolment struct {
	Record          yowcommon.Record
	Label, TimeZone string
}

// Timings are the broker's clocks; a zero value is the default.
type Timings struct {
	Lease                 time.Duration // bridgeproto.Lease: a silent bridge is gone
	Fast, Medium, Idle    time.Duration // the poll: 250 ms, 1 s, 5 s
	FastFor, MediumFor    time.Duration // for 30 s after a message fast, up to 2 min medium, then idle
	Sync, Recheck, UIPing time.Duration // 30 s each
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
	return t
}

// The caps of sockets and commands.
const (
	MaxUIPerAdmin = 4
	MaxUI         = 16
	// MaxBridgeSockets counts the bridge sockets of one instance, replaced ones that still close too.
	MaxBridgeSockets  = 4
	CommandsPerSecond = 20
	uiQueue           = 64
	// readLimit is above the message cap, so that an oversize message is dropped and not fatal.
	readLimit = 4 * bridgeproto.MaxMessageBytes
)

// writeTimeout bounds one write or ping; tests shorten it.
var writeTimeout = 10 * time.Second

// Config is what the broker needs of its host.
type Config struct {
	Store Store
	Relay Relay
	// Enrol adds the scale of a device.enroll reply.
	Enrol func(ctx context.Context, actor Actor, e Enrolment) error
	// Audit records a command; detail holds no secret.
	Audit   func(ctx context.Context, actor Actor, detail string)
	Timings Timings
}

// The refusals of a command; their texts are YOW's where it has one.
var (
	ErrDisconnected = errors.New("Local Python bridge is disconnected")
	ErrNoPanel      = errors.New("Reconnect the browser's bridge panel")
	ErrReused       = errors.New("Command ID was reused")
	ErrPendingFull  = errors.New("Too many pending commands")
	ErrRate         = errors.New("Too many commands; slow down")
	ErrTooMany      = errors.New("Too many open bridge panels")
)

type pending struct {
	fingerprint, replyTo, name string
	target                     string // the operation that operation.get asks about
}

type enrolWanted struct {
	actor           Actor
	label, timeZone string
}

// Broker routes between the bridge and the administrators' browsers.
type Broker struct {
	cfg      Config
	t        Timings
	instance string
	rate     *edge.Limiter

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	wake   chan struct{}

	pubMu sync.Mutex // one writer of relay rows at a time, so that their ids are in order

	mu       sync.Mutex
	helper   *helperConn
	helpers  int    // bridge sockets still open
	run      string // the bridge process that connected last
	uis      map[string]*uiConn
	snapshot json.RawMessage
	pending  map[string]pending
	enrols   map[string]enrolWanted // by operation id
	remote   time.Time              // until when another instance has panels
	cursor   int64                  // the last relay message for panels that was read
	synced   time.Time
	active   time.Time // the last message, for the pace of the poll
	closed   bool
}

// New returns a broker; Close ends it.
func New(cfg Config) *Broker {
	ctx, cancel := context.WithCancel(context.Background())
	b := &Broker{cfg: cfg, t: cfg.Timings.withDefaults(), instance: randomHex(8),
		rate: &edge.Limiter{Rate: CommandsPerSecond, Burst: CommandsPerSecond},
		ctx:  ctx, cancel: cancel, wake: make(chan struct{}, 1),
		uis: map[string]*uiConn{}, pending: map[string]pending{}, enrols: map[string]enrolWanted{}}
	b.wg.Add(1)
	go b.poll()
	return b
}

// Close closes every socket and stops the poll.
func (b *Broker) Close() {
	b.mu.Lock()
	b.closed = true
	if b.helper != nil {
		b.helper.close(websocket.StatusGoingAway, "Server stopping")
	}
	for _, u := range b.uis {
		u.close()
	}
	b.mu.Unlock()
	b.cancel()
	b.wg.Wait()
}

// touch notes a message, so that the poll is fast for a while.
func (b *Broker) touch() {
	b.mu.Lock()
	b.active = time.Now()
	b.mu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// ClientPrefix starts the ids of the panels of one administrator.
func clientPrefix(admin int64) string { return "u" + strconv.FormatInt(admin, 10) + "-" }

// Command takes a command of a panel to the bridge, on this instance or another.
//
// yow:mirror server/ts/bridge.ts#command
func (b *Broker) Command(ctx context.Context, actor Actor, c bridgeproto.Command) error {
	if !strings.HasPrefix(c.ReplyTo, clientPrefix(actor.AdminID)) {
		return ErrNoPanel
	}
	if !b.rate.Allow("bridge") {
		return ErrRate
	}
	b.mu.Lock()
	h := b.helper
	b.mu.Unlock()
	if h == nil {
		st, err := b.Status(ctx)
		if err != nil {
			return err
		}
		if !st.Connected {
			return ErrDisconnected
		}
	}
	// The record of the command comes before it is sent: nothing is done unrecorded.
	if detail, ok := auditDetail(c); ok {
		b.cfg.Audit(ctx, actor, detail)
	}
	defer b.touch()
	if h != nil {
		return b.dispatch(h, actor, c)
	}
	return b.publish(ctx, dirDown, relayRecord{Type: relayCommand, Actor: actor, Message: c.Encode()})
}

// auditDetail describes a command without its secrets. The transfer of bytes is not recorded one
// chunk at a time: the begin and the finish of it are.
func auditDetail(c bridgeproto.Command) (string, bool) {
	if c.Name == bridgeproto.CmdArtifactChunk || c.Name == bridgeproto.CmdArtifactRead {
		return "", false
	}
	var p map[string]any
	_ = json.Unmarshal(c.Parameters, &p) // validated
	out := "name=" + c.Name + " operation=" + c.OperationID
	for _, k := range []string{"model", "host", "transport", "ssid", "artifactId", "sha256", "confirmation", "label", "timeZone"} {
		if v, ok := p[k].(string); ok {
			out += " " + k + "=" + strconv.Quote(v)
		}
	}
	return out, true
}

// dispatch sends a command to the bridge of this instance.
func (b *Broker) dispatch(h *helperConn, actor Actor, c bridgeproto.Command) error {
	var p struct{ Label, TimeZone, OperationID string }
	_ = json.Unmarshal(c.Parameters, &p) // validated
	want := pending{fingerprint: c.Fingerprint(), replyTo: c.ReplyTo, name: c.Name, target: p.OperationID}
	b.mu.Lock()
	if old, ok := b.pending[c.ID]; ok && old.fingerprint != want.fingerprint {
		b.mu.Unlock()
		return ErrReused
	} else if !ok && len(b.pending) >= bridgeproto.MaxPendingCommands {
		b.mu.Unlock()
		return ErrPendingFull
	}
	b.pending[c.ID] = want
	if c.Name == bridgeproto.CmdEnroll {
		if len(b.enrols) >= bridgeproto.MaxPendingCommands {
			clear(b.enrols) // replies that never came
		}
		b.enrols[c.OperationID] = enrolWanted{actor: actor, label: p.Label, timeZone: p.TimeZone}
	}
	b.mu.Unlock()
	h.write(b.ctx, c.Encode())
	return nil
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
		h.write(b.ctx, bridgeproto.Pong())
		return true
	}
	b.touch()
	if snap, ok := e.Snapshot(); ok {
		b.mu.Lock()
		b.snapshot = snap
		b.mu.Unlock()
		b.announce()
	}
	if e.Kind == bridgeproto.KindHello || e.Kind == bridgeproto.KindSnapshot {
		return true
	}
	if op, ok := e.Operation(); ok {
		b.operation(op)
	}
	out, _ := e.Browser() // every other kind is relayed
	b.mu.Lock()
	route, known := b.pending[e.ID]
	operation := e.OperationID
	if known && route.name == bridgeproto.CmdOperationGet {
		operation = route.target // a reply that was lost may be asked for again
	}
	want, enrol := b.enrols[operation]
	b.mu.Unlock()
	to := e.ReplyTo
	if known {
		to = route.replyTo
	}
	if e.Final() {
		if enrol {
			out = b.enrol(e, operation, want, out)
		}
		b.mu.Lock()
		delete(b.pending, e.ID)
		b.mu.Unlock()
	}
	if to != "" {
		b.send(to, marshal(out))
	}
	return true
}

// enrol adds the scale of a reply to device.enroll. The panel gets the reply, or an error when the
// scale could not be added.
func (b *Broker) enrol(e bridgeproto.Event, operation string, want enrolWanted, out bridgeproto.BrowserEvent) bridgeproto.BrowserEvent {
	got, ok, err := e.Enrolment(time.Now())
	if !ok && (e.Kind == bridgeproto.KindResult || e.Name != bridgeproto.CmdEnroll) {
		return out // the reply to another command of the same operation
	}
	b.mu.Lock()
	delete(b.enrols, operation)
	b.mu.Unlock()
	if !ok {
		return out // the enrolment failed at the bridge
	}
	if err == nil {
		if got.TimeZone == "" {
			got.TimeZone = want.timeZone
		}
		err = b.cfg.Enrol(b.ctx, want.actor, Enrolment{Record: got.Record, Label: want.label, TimeZone: got.TimeZone})
	}
	if err != nil {
		log.Warn().Err(err).Msg("could not add the scale the bridge enrolled")
		out.Kind, out.Result = bridgeproto.KindError, nil
		out.Error = marshal(map[string]any{"code": "enrol_failed", "message": "The server could not add the scale.", "retryable": true})
	}
	return out
}

// operation keeps the state of a firmware update and tells every panel.
func (b *Broker) operation(op json.RawMessage) {
	b.mu.Lock()
	var snap map[string]json.RawMessage
	if json.Unmarshal(b.snapshot, &snap) == nil && snap != nil {
		snap["activeOperation"] = op
		b.snapshot = marshal(snap)
	}
	remote := time.Now().Before(b.remote)
	b.mu.Unlock()
	b.broadcast(marshal(bridgeproto.UIMessage{Kind: bridgeproto.UIOperation, Connected: true, Operation: op}), remote)
}

// connection describes the bridge to a panel.
func (b *Broker) connection(kind, client string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := bridgeproto.UIMessage{Kind: kind, ClientID: client}
	if b.helper != nil {
		m.Connected, m.HelperID, m.Snapshot = true, b.helper.id, b.snapshot
	}
	return marshal(m)
}

// announce tells every panel, on every instance, that the bridge or its snapshot changed.
func (b *Broker) announce() { b.broadcast(b.connection(bridgeproto.UIConnection, ""), true) }

func (b *Broker) broadcast(msg []byte, remote bool) {
	b.mu.Lock()
	for _, u := range b.uis {
		u.send(msg)
	}
	b.mu.Unlock()
	if remote {
		b.toPanels("", msg)
	}
}

// send gives a message to one panel, wherever it is.
func (b *Broker) send(client string, msg []byte) {
	b.mu.Lock()
	u := b.uis[client]
	if u != nil {
		u.send(msg)
	}
	b.mu.Unlock()
	if u == nil {
		b.toPanels(client, msg)
	}
}

func (b *Broker) toPanels(to string, msg []byte) {
	if err := b.publish(b.ctx, dirUp, relayRecord{To: to, Message: msg}); err != nil && b.ctx.Err() == nil {
		log.Warn().Err(err).Msg("could not relay a message of the bridge")
	}
}

// Revoke ends the pairing and closes the bridge's socket, wherever it is.
//
// yow:mirror server/ts/bridge.ts#revoke
func (b *Broker) Revoke(ctx context.Context, helperID string) error {
	if err := b.cfg.Store.RevokeBridge(ctx, helperID); err != nil {
		return err
	}
	b.revoked(helperID)
	err := b.publish(ctx, dirDown, relayRecord{Type: relayRevoke, Helper: helperID})
	b.touch()
	return err
}

// revoked closes the socket of a revoked pairing on this instance.
func (b *Broker) revoked(helperID string) {
	b.mu.Lock()
	h := b.helper
	if h != nil && h.id == helperID {
		b.helper, b.snapshot = nil, nil
		clear(b.pending)
		clear(b.enrols)
		h.close(bridgeproto.CloseRevoked, "Pairing revoked")
	}
	b.mu.Unlock()
	b.announce()
}

func marshal(v any) []byte {
	b, _ := json.Marshal(v) // strings, booleans and decoded JSON cannot fail
	return b
}
