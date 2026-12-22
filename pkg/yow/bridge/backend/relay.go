package bridgebackend

import (
	"context"
	"encoding/json"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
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
	relayChannel = "yow-bridge"
	dirDown      = "down" // to the instance that has the bridge
	dirUp        = "up"   // to the instances that have panels
	relayBatch   = 64
	// relayCap is how far back the rows of one direction are kept; older ones are trimmed.
	relayCap = 256
)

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

func (b *Broker) publish(ctx context.Context, direction string, r relayRecord) error {
	_, err := b.publishID(ctx, direction, r)
	return err
}

// publishID adds a row and trims those of the direction that fell too far behind.
func (b *Broker) publishID(ctx context.Context, direction string, r relayRecord) (int64, error) {
	r.Origin = b.instance
	b.pubMu.Lock()
	defer b.pubMu.Unlock()
	id, err := b.cfg.Relay.AppendRelayMessage(ctx, relayChannel, direction, string(marshal(r)))
	if err == nil && id > relayCap {
		if _, err := b.cfg.Relay.DeleteRelayMessages(ctx, relayChannel, direction, id-relayCap); err != nil {
			log.Debug().Err(err).Msg("could not trim the relay")
		}
	}
	return id, err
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

// dropCommands discards what waits for the bridge.
func (b *Broker) dropCommands(ctx context.Context) error {
	last, err := b.cfg.Relay.LastRelayMessageID(ctx, relayChannel, dirDown)
	if err != nil {
		return err
	}
	_, err = b.cfg.Relay.DeleteRelayMessages(ctx, relayChannel, dirDown, last)
	return err
}

// pace is how long to wait after a poll: fast just after a message, slow when idle.
func (b *Broker) pace() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch quiet := time.Since(b.active); {
	case b.helper == nil && len(b.uis) == 0:
		return time.Hour // nothing to poll for; a socket wakes it
	case quiet < b.t.FastFor:
		return b.t.Fast
	case quiet < b.t.MediumFor:
		return b.t.Medium
	}
	return b.t.Idle
}

// poll reads the relay while this instance has a socket.
func (b *Broker) poll() {
	defer b.wg.Done()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	var last time.Time
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-b.wake:
			// A wake sets the pace; it does not poll at once more often than the fast pace.
			timer.Reset(max(0, min(b.pace(), b.t.Fast)-time.Since(last)))
			continue
		case <-timer.C:
		}
		last = time.Now()
		b.mu.Lock()
		h, panels := b.helper, len(b.uis) > 0
		b.mu.Unlock()
		switch {
		case h != nil:
			b.readDown(h)
		case panels:
			b.readUp()
		}
		timer.Reset(b.pace())
	}
}

// records decodes what was read; a message that is not ours is skipped.
func (b *Broker) records(direction string, after int64) ([]models.RelayMessage, []relayRecord) {
	msgs, err := b.cfg.Relay.ReadRelayMessages(b.ctx, relayChannel, direction, after, relayBatch)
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
	msgs, records := b.records(dirDown, 0)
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
			b.heard() // it came from a panel there
			c, err := bridgeproto.ParseCommand(r.Message)
			if err == nil {
				err = b.dispatch(h, r.Actor, c)
			}
			if err != nil {
				log.Warn().Err(err).Msg("dropped a relayed command")
				b.send(c.ReplyTo, refused(c, err))
			}
			b.touch()
		case relaySync:
			b.heard()
			b.toPanels("", b.connection(bridgeproto.UIConnection, ""))
			b.touch()
		case relayRevoke:
			b.revoked(r.Helper)
		case relayTakeover:
			h.replaced.Store(true)
			h.close(bridgeproto.CloseReplaced, "Replaced by reconnect")
		}
	}
}

// refused is the error event of a relayed command the bridge's instance could not send.
func refused(c bridgeproto.Command, err error) []byte {
	return marshal(bridgeproto.BrowserEvent{Protocol: bridgeproto.Protocol, Version: bridgeproto.Version, Kind: bridgeproto.KindError,
		ID: c.ID, OperationID: c.OperationID, Name: c.Name,
		Error: marshal(map[string]any{"code": "refused", "message": err.Error(), "retryable": false})})
}

// readUp gives the panels of this instance what the instance of the bridge sent, and tells it from
// time to time that there are panels here.
func (b *Broker) readUp() {
	b.mu.Lock()
	after, sync := b.cursor, time.Since(b.synced) >= b.t.Sync
	if sync {
		b.synced = time.Now()
	}
	b.mu.Unlock()
	if sync {
		if err := b.publish(b.ctx, dirDown, relayRecord{Type: relaySync}); err != nil && b.ctx.Err() == nil {
			log.Warn().Err(err).Msg("could not write to the relay")
		}
	}
	msgs, records := b.records(dirUp, after)
	for i, r := range records {
		b.mu.Lock()
		b.cursor = msgs[i].ID
		// The bridge moved to another instance, which does not know of the panels here yet.
		if r.Origin != "" && r.Origin != b.instance && r.Origin != b.origin {
			b.origin, b.synced = r.Origin, time.Time{}
		}
		targets := []*uiConn{}
		for id, u := range b.uis {
			if r.To == "" || r.To == id {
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
		b.touch()
	}
}
