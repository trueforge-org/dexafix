package bridgebackend

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// SleepEnrolment is a validated Sleep mat record from a sleep.enroll reply. The household is
// that of the bridge's pairing, never what the bridge or the browser says.
type SleepEnrolment struct {
	Record          bridgeproto.SleepRecord
	Label, TimeZone string
	HouseholdID     int64
}

// SleepAccount is the mat's account number and 32-character secret for the server-only
// sleep.set_account. It never reaches a browser or a log.
type SleepAccount struct {
	UserID uint32
	Secret string
}

// sleepWanted is the browser's sleep.enroll kept while the bridge works on it.
type sleepWanted struct {
	actor           Actor
	label, timeZone string
	deviceID        *string
	generation      *int64
	at              time.Time
}

// sleepFlow is the server's sequence after a validated sleep.enroll reply: store the pending mat
// and its secrets, send the account credentials with a server-only command, verify completion, and
// then answer the browser. The server command's ids start with serverPrefix, so none of its events
// reach a panel.
type sleepFlow struct {
	b         *Broker
	h         *helperConn
	l         *line
	actor     Actor
	record    bridgeproto.SleepRecord
	label     string
	timeZone  string
	household int64
	replyTo   string
	out       bridgeproto.BrowserEvent
	ctx       context.Context
	cancel    context.CancelFunc
	replies   chan bridgeproto.Event
	waiting   string
}

func sleepEnrolFailure(out bridgeproto.BrowserEvent, message string, retryable bool) bridgeproto.BrowserEvent {
	out.Kind, out.Result, out.Progress = bridgeproto.KindError, nil, nil
	out.Error = marshal(map[string]any{"code": "enrol_failed", "message": message, "retryable": retryable})
	return out
}

func sleepEnrolError(out bridgeproto.BrowserEvent, err error, generic string) bridgeproto.BrowserEvent {
	var refused Refusal
	if errors.As(err, &refused) {
		return sleepEnrolFailure(out, string(refused), false)
	}
	return sleepEnrolFailure(out, generic, true)
}

// startSleepEnrol begins the server-only sequence for a validated sleep.enroll reply. The caller
// has already removed the browser's pending command.
func (b *Broker) startSleepEnrol(h *helperConn, l *line, sw sleepWanted, got bridgeproto.SleepEnrolment, out bridgeproto.BrowserEvent, replyTo string) error {
	if b.cfg.SleepEnrol == nil || b.cfg.SleepAccount == nil || b.cfg.SleepComplete == nil {
		return errors.New("Sleep mat enrolment is not configured")
	}
	zone := got.TimeZone
	if zone == "" {
		zone = sw.timeZone
	}
	b.mu.Lock()
	if b.closed || l.helper != h || l.sleepFlow != nil {
		b.mu.Unlock()
		return ErrDisconnected
	}
	ctx, cancel := context.WithTimeout(h.ctx, b.t.Transfer)
	f := &sleepFlow{b: b, h: h, l: l, actor: sw.actor, record: got.Record, label: sw.label, timeZone: zone,
		household: l.household, replyTo: replyTo, out: out, ctx: ctx, cancel: cancel, replies: make(chan bridgeproto.Event, 1)}
	l.sleepFlow = f
	b.wg.Add(1)
	b.mu.Unlock()
	go b.runSleepEnrol(f, sw)
	return nil
}

func (b *Broker) runSleepEnrol(f *sleepFlow, sw sleepWanted) {
	defer b.wg.Done()
	out := f.execute(sw)
	b.mu.Lock()
	if f.l.sleepFlow == f {
		f.l.sleepFlow = nil
		f.waiting = ""
	}
	b.mu.Unlock()
	f.cancel()
	if f.replyTo != "" {
		b.send(f.l, f.replyTo, marshal(out))
	}
}

func (f *sleepFlow) execute(sw sleepWanted) bridgeproto.BrowserEvent {
	b, ctx := f.b, f.ctx
	if ctx.Err() != nil {
		return sleepEnrolFailure(f.out, "The bridge was disconnected while the Sleep mat was added.", true)
	}
	allowed, err := b.allowed(ctx, f.l.user, f.l.household)
	if err != nil {
		log.Warn().Err(err).Msg("could not check who may add the Sleep mat")
		return sleepEnrolFailure(f.out, "The server could not add the Sleep mat.", true)
	}
	if !allowed {
		return sleepEnrolFailure(f.out, errNotAllowed.Error(), false)
	}
	if err := b.cfg.SleepEnrol(ctx, f.actor, SleepEnrolment{Record: f.record, Label: f.label, TimeZone: f.timeZone, HouseholdID: f.household}); err != nil {
		log.Warn().Err(err).Msg("could not add the Sleep mat the bridge enrolled")
		return sleepEnrolError(f.out, err, "The server could not add the Sleep mat.")
	}
	acct, err := b.cfg.SleepAccount(ctx, f.actor, f.record.MAC)
	if err != nil {
		log.Warn().Err(err).Msg("could not read the Sleep mat's account credentials")
		return sleepEnrolError(f.out, err, "The server could not add the Sleep mat.")
	}
	if acct.UserID == 0 || acct.Secret == "" {
		log.Warn().Msg("the Sleep mat's account credentials are incomplete")
		return sleepEnrolFailure(f.out, "The server could not add the Sleep mat.", true)
	}
	e, err := b.sleepSetAccount(f, sw, acct)
	if err != nil {
		if ctx.Err() != nil {
			return sleepEnrolFailure(f.out, "The bridge was disconnected while the Sleep mat was added.", true)
		}
		log.Warn().Err(err).Msg("could not set the Sleep mat's account secret")
		return sleepEnrolFailure(f.out, "The Sleep mat did not accept its account credentials.", true)
	}
	var got struct {
		AccountSecretSet bool `json:"accountSecretSet"`
	}
	if json.Unmarshal(e.RawResult(), &got) != nil || !got.AccountSecretSet {
		log.Warn().Msg("the Sleep mat did not confirm its account secret")
		return sleepEnrolFailure(f.out, "The Sleep mat did not accept its account credentials.", true)
	}
	if err := b.cfg.SleepComplete(ctx, f.actor, f.record.MAC); err != nil {
		log.Warn().Err(err).Msg("could not verify the Sleep mat's enrolment")
		return sleepEnrolError(f.out, err, "The server could not store the Sleep mat's secrets.")
	}
	b.mu.Lock()
	if b.lines[f.l.id] == f.l {
		f.l.sleepMAC = f.record.MAC
	}
	b.mu.Unlock()
	return f.out
}

// sleepSetAccount sends the server-only sleep.set_account command carrying the account secret. The
// bridge may still be ending the enrolment operation; a busy refusal is asked again a few times.
func (b *Broker) sleepSetAccount(f *sleepFlow, sw sleepWanted, acct SleepAccount) (bridgeproto.Event, error) {
	return b.sleepAsk(f, sw, bridgeproto.CmdSleepSetAccount, marshal(map[string]any{"userId": acct.UserID, "secret": acct.Secret}))
}

func (b *Broker) sleepAsk(f *sleepFlow, sw sleepWanted, name string, params json.RawMessage) (bridgeproto.Event, error) {
	var none bridgeproto.Event
	for attempt := 1; ; attempt++ {
		if err := f.ctx.Err(); err != nil {
			return none, err
		}
		id := serverPrefix + randomHex(16)
		c := bridgeproto.Command{ID: id, OperationID: id, Name: name, Parameters: params, ReplyTo: id,
			DeviceID: sw.deviceID, ConnectionGeneration: sw.generation}
		b.mu.Lock()
		if b.closed || f.l.helper != f.h || f.l.sleepFlow != f || f.l.transfer != nil {
			b.mu.Unlock()
			return none, ErrDisconnected
		}
		linked := sleepLinked(f.l.snapshot, sw.deviceID, sw.generation)
		if name == bridgeproto.CmdSleepSignIn {
			linked = sleepLink(f.l.snapshot, bridgeproto.Command{Name: bridgeproto.CmdSleepChangeProbe, DeviceID: sw.deviceID, ConnectionGeneration: sw.generation})
		}
		if !linked {
			b.mu.Unlock()
			return none, ErrDisconnected
		}
		f.waiting = id
		if err := f.h.write(c.Encode()); err != nil {
			f.waiting = ""
			b.mu.Unlock()
			return none, err
		}
		b.mu.Unlock()
		var e bridgeproto.Event
		select {
		case <-f.ctx.Done():
			return none, f.ctx.Err()
		case e = <-f.replies:
		}
		if name == bridgeproto.CmdSleepSignIn && (e.Name != name || e.OperationID != id || !sameLink(sw.deviceID, sw.generation, e.DeviceID, e.ConnectionGeneration)) {
			return none, ErrDisconnected
		}
		if e.Kind == bridgeproto.KindResult {
			return e, nil
		}
		out, _ := e.Browser()
		var failure struct{ Code, Message string }
		_ = json.Unmarshal(out.Error, &failure)
		if attempt >= busyRetries || !strings.Contains(failure.Code+" "+failure.Message, busyMarker) {
			return none, errors.New("the bridge refused the account secret")
		}
		select {
		case <-f.ctx.Done():
			return none, f.ctx.Err()
		case <-time.After(b.t.Busy):
		}
	}
}

type sleepSnapshot struct {
	Sleep                bridgeproto.SleepCapability `json:"sleep"`
	State, DeviceID      string
	ConnectionGeneration int64
	Mat                  *struct {
		Model string `json:"model"`
		MAC   string `json:"mac"`
	} `json:"mat"`
}

func sleepLinked(raw json.RawMessage, deviceID *string, generation *int64) bool {
	var s sleepSnapshot
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil || s.Sleep.Version != bridgeproto.SleepVersion || s.State != "connected" ||
		deviceID == nil || *deviceID == "" || generation == nil || *deviceID != s.DeviceID || *generation != s.ConnectionGeneration ||
		s.Mat == nil || s.Mat.Model != bridgeproto.SleepModel {
		return false
	}
	return true
}

func sleepMAC(s string) string {
	out := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), ":", ""))
	if len(out) != 12 {
		return ""
	}
	for i := 0; i < len(out); i++ {
		if (out[i] < '0' || out[i] > '9') && (out[i] < 'A' || out[i] > 'F') {
			return ""
		}
	}
	return out
}

// sleepMACFor is the MAC of the mat this connection enrolled, or the probed one when it has not
// enrolled through this connection.
func (b *Broker) sleepMACFor(h *helperConn) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	l := h.line
	if l == nil || l.helper != h {
		return ""
	}
	if l.sleepMAC != "" {
		return l.sleepMAC
	}
	if l.sleepProbed != "" {
		return l.sleepProbed
	}
	var s sleepSnapshot
	if json.Unmarshal(l.snapshot, &s) == nil && s.Mat != nil {
		return sleepMAC(s.Mat.MAC)
	}
	return ""
}
