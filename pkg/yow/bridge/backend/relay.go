package bridgebackend

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	bridgerecord "github.com/trueforge-org/dexafix/pkg/yow/bridge/record"
)

// Relay is the message table that joins the instances. Payloads are sealed by the store.
type Relay interface {
	AppendRelayMessage(ctx context.Context, channel, direction, payload string) (int64, error)
	ReadRelayMessages(ctx context.Context, channel, direction string, afterID int64, limit int) ([]models.RelayMessage, error)
	DeleteRelayMessage(ctx context.Context, id int64) error
	DeleteRelayMessages(ctx context.Context, channel, direction string, upToID int64) (int64, error)
	LastRelayMessageID(ctx context.Context, channel, direction string) (int64, error)
}

const (
	channelPrefix = "yow-bridge:"
	dirDown       = "down" // to the instance that has the bridge
	dirUp         = "up"   // to the instances that have panels
	relayBatch    = 64
	// relayCap is how many rows of one channel and direction are kept; older ones are trimmed.
	relayCap = 256
)

// relayChannel is the channel of one bridge.
func relayChannel(helperID string) string { return channelPrefix + helperID }

// The types of a message to the instance of the bridge.
const (
	relayCommand  = "command"
	relaySync     = "sync" // an instance has panels
	relayRevoke   = "revoke"
	relayTakeover = "takeover" // the bridge connected to another instance
)

type relayRecord struct {
	Origin  string          `json:"origin"`
	Type    string          `json:"type,omitempty"`
	To      string          `json:"to,omitempty"` // a panel; empty for all
	Helper  string          `json:"helper,omitempty"`
	Actor   Actor           `json:"actor,omitempty"`
	Message json.RawMessage `json:"message,omitempty"`
}

func (b *Broker) publish(ctx context.Context, helperID, direction string, r relayRecord) error {
	_, err := b.publishID(ctx, helperID, direction, r)
	return err
}

// publishID adds a row and trims those of the channel and direction that fell too far behind. Ids
// are shared by all channels, so it counts the rows it wrote; maintenance removes old rows too.
func (b *Broker) publishID(ctx context.Context, helperID, direction string, r relayRecord) (int64, error) {
	r.Origin = b.instance
	channel := relayChannel(helperID)
	b.pubMu.Lock()
	defer b.pubMu.Unlock()
	id, err := b.cfg.Relay.AppendRelayMessage(ctx, channel, direction, string(marshal(r)))
	if err != nil {
		return id, err
	}
	key := channel + " " + direction
	ids := append(b.sent[key], id)
	if over := len(ids) - relayCap; over > 0 {
		if _, err := b.cfg.Relay.DeleteRelayMessages(ctx, channel, direction, ids[over-1]); err != nil {
			log.Debug().Err(err).Msg("could not trim the relay")
		}
		ids = ids[over:]
	}
	b.sent[key] = ids
	return id, nil
}

// expireRelayed removes a relayed command that nobody took: it may hold a Wi-Fi password, and a
// late one must not run.
func (b *Broker) expireRelayed(id int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		select {
		case <-time.After(b.t.Stale):
		case <-b.ctx.Done(): // a server that stops leaves nothing behind
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(b.ctx), writeTimeout)
		defer cancel()
		if err := b.cfg.Relay.DeleteRelayMessage(ctx, id); err != nil {
			log.Warn().Err(err).Msg("could not remove a relay message")
		}
	}()
}

// dropCommands discards what waits for a bridge.
func (b *Broker) dropCommands(ctx context.Context, helperID string) error {
	last, err := b.cfg.Relay.LastRelayMessageID(ctx, relayChannel(helperID), dirDown)
	if err != nil {
		return err
	}
	_, err = b.cfg.Relay.DeleteRelayMessages(ctx, relayChannel(helperID), dirDown, last)
	return err
}

// period is how long a line waits between polls: fast just after a message, slow when idle.
func (b *Broker) period(l *line) time.Duration {
	switch quiet := time.Since(l.active); {
	case quiet < b.t.FastFor:
		return b.t.Fast
	case quiet < b.t.MediumFor:
		return b.t.Medium
	}
	return b.t.Idle
}

// polledLines are the lines this instance reads the relay for: those with a bridge socket, and that
// of every holder with a panel. The caller holds mu.
func (b *Broker) polledLines() []*line {
	var out []*line
	panels := map[holder]bool{}
	for _, u := range b.uis {
		panels[u.holder] = true
	}
	for who := range panels {
		if l := b.lineOf(who); l != nil && l.helper == nil {
			out = append(out, l)
		}
	}
	for _, l := range b.lines {
		if l.helper != nil {
			out = append(out, l)
		}
	}
	return out
}

// next is how long to wait for the next poll that is due.
func (b *Broker) next() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	wait := time.Hour // nothing to poll for; a socket wakes it
	for _, l := range b.polledLines() {
		wait = min(wait, max(0, b.period(l)-time.Since(l.polled)))
	}
	return wait
}

// poll reads the relay of each line while this instance has a socket of it.
func (b *Broker) poll() {
	defer b.wg.Done()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-b.wake:
			// A wake sets the pace; a line is not polled at once more often than its pace.
			timer.Reset(b.next())
			continue
		case <-timer.C:
		}
		type job struct {
			h   *helperConn
			who holder
		}
		var due []job
		b.mu.Lock()
		for _, l := range b.polledLines() {
			if time.Since(l.polled) >= b.period(l) {
				l.polled = time.Now()
				due = append(due, job{l.helper, l.holder})
			}
		}
		b.mu.Unlock()
		for _, j := range due {
			if j.h != nil {
				b.readDown(j.h)
			} else {
				b.readUp(j.who)
			}
		}
		timer.Reset(b.next())
	}
}

// records decodes what was read; a message that is not ours is skipped.
func (b *Broker) records(helperID, direction string, after int64) ([]models.RelayMessage, []relayRecord) {
	msgs, err := b.cfg.Relay.ReadRelayMessages(b.ctx, relayChannel(helperID), direction, after, relayBatch)
	if err != nil {
		if b.ctx.Err() == nil {
			log.Warn().Err(err).Msg("could not read the relay")
		}
		return nil, nil
	}
	out := make([]relayRecord, len(msgs))
	for i, m := range msgs {
		if err := json.Unmarshal([]byte(m.Payload), &out[i]); err != nil {
			log.Warn().Err(err).Msg("dropped a relay message")
			out[i] = relayRecord{}
		}
	}
	return msgs, out
}

// readDown takes what other instances have for the bridge of this one. A message is deleted before
// it is acted on: it is delivered at most once, and a password does not stay behind.
func (b *Broker) readDown(h *helperConn) {
	l := h.line
	msgs, records := b.records(l.id, dirDown, 0)
	for i, r := range records {
		if r.Origin == b.instance {
			continue // our own takeover notice, for the others
		}
		if err := b.cfg.Relay.DeleteRelayMessage(b.ctx, msgs[i].ID); err != nil {
			log.Warn().Err(err).Msg("could not remove a relay message")
			return
		}
		switch r.Type {
		case relayCommand:
			b.heard(l) // it came from a panel there
			c, err := bridgeproto.ParseCommand(r.Message)
			if (bridgeproto.IsSleepCommand(c.Name) || r.Actor.ChangeID != 0) && r.Helper != h.run {
				err = ErrDisconnected
			}
			if err == nil {
				err = b.dispatch(h, r.Actor, c)
			}
			if err != nil {
				log.Warn().Err(err).Msg("dropped a relayed command")
				b.send(l, c.ReplyTo, refused(c, err))
			}
			b.touch(l.holder)
		case relaySync:
			b.heard(l)
			b.toPanels(l.id, "", b.connection(l.holder, bridgeproto.UIConnection, ""))
			b.touch(l.holder)
		case relayRevoke:
			b.revoked(l.id)
		case relayTakeover:
			b.takenOver(h)
			return // what follows is for the instance that has the bridge now
		}
	}
}

// takenOver closes a socket whose bridge connected to another instance. It stops standing for the
// bridge at once, not only when its close handshake is over: commands go to the other instance.
func (b *Broker) takenOver(h *helperConn) {
	b.mu.Lock()
	defer b.mu.Unlock()
	h.replaced.Store(true)
	h.close(bridgeproto.CloseReplaced, "Replaced by reconnect")
	if l := h.line; l.helper == h {
		l.helper, l.snapshot = nil, nil
	}
}

// refused is the error event of a relayed command the bridge's instance could not send.
func refused(c bridgeproto.Command, err error) []byte {
	return marshal(bridgeproto.BrowserEvent{Protocol: bridgeproto.Protocol, Version: bridgeproto.Version, Kind: bridgeproto.KindError,
		ID: c.ID, OperationID: c.OperationID, Name: c.Name,
		Error: marshal(map[string]any{"code": "refused", "message": err.Error(), "retryable": false})})
}

// readUp gives the holder's panels of this instance what the instance of the bridge sent, and tells it
// from time to time that there are panels here.
func (b *Broker) readUp(who holder) {
	// Which bridge is the holder's: one may have been paired since the panel opened.
	br, err := b.cfg.Store.BridgeOfUser(b.ctx, who.user, who.household, time.Now())
	if err != nil && !errors.Is(err, bridgerecord.ErrNotFound) && b.ctx.Err() == nil {
		log.Warn().Err(err).Msg("could not look up the bridge of a panel")
	}
	b.mu.Lock()
	var l *line
	if err == nil {
		l = b.lineFor(br)
	} else {
		l = b.lineOf(who) // a revoked one still has its last words to say
	}
	if l == nil || l.helper != nil || l.id == "" {
		b.mu.Unlock()
		return
	}
	l.polled = time.Now()
	after, sync := l.cursor, time.Since(l.synced) >= b.t.Sync
	if sync {
		l.synced = time.Now()
	}
	b.mu.Unlock()
	if sync {
		if err := b.publish(b.ctx, l.id, dirDown, relayRecord{Type: relaySync}); err != nil && b.ctx.Err() == nil {
			log.Warn().Err(err).Msg("could not write to the relay")
		}
	}
	msgs, records := b.records(l.id, dirUp, after)
	for i, r := range records {
		b.mu.Lock()
		l.cursor = msgs[i].ID
		// The bridge moved to another instance, which does not know of the panels here yet.
		if r.Origin != "" && r.Origin != b.instance && r.Origin != l.origin {
			l.origin, l.synced = r.Origin, time.Time{}
		}
		targets := []*uiConn{}
		for id, u := range b.uis {
			if u.holder == l.holder && (r.To == "" || r.To == id) {
				targets = append(targets, u)
			}
		}
		b.mu.Unlock()
		if r.Origin == b.instance || len(r.Message) == 0 || len(targets) == 0 {
			continue
		}
		for _, u := range targets {
			u.send(r.Message)
		}
		if r.To != "" { // for one panel only, which may hold what must not stay
			if err := b.cfg.Relay.DeleteRelayMessage(b.ctx, msgs[i].ID); err != nil {
				log.Warn().Err(err).Msg("could not remove a relay message")
			}
		}
		b.touch(l.holder)
	}
}
