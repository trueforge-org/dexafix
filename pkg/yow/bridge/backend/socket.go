package bridgebackend

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/yow/store"
)

type helperConn struct {
	ws         *websocket.Conn
	id, run    string
	credential string
	nonce      string // of this socket
	lease      *time.Timer
	period     time.Duration
	until      time.Time     // the run lease as this socket last set it; the reading goroutine's
	in         *edge.Limiter // of the messages it sends
	replaced   atomic.Bool   // another socket of the same run took over: the lease stays
	gone       atomic.Bool
	closed     chan struct{} // closed when the close frame is out
	wg         *sync.WaitGroup
}

// close closes the socket with a code, without waiting for the other side.
func (h *helperConn) close(code websocket.StatusCode, reason string) {
	if h.gone.Swap(true) {
		return
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		defer close(h.closed)
		_ = h.ws.Close(code, reason)
	}()
}

// alive renews the lease of the socket; false once it is closing.
func (h *helperConn) alive() bool {
	if h.gone.Load() {
		return false
	}
	h.lease.Reset(h.period)
	return true
}

func (h *helperConn) write(ctx context.Context, msg []byte) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if err := h.ws.Write(ctx, websocket.MessageText, msg); err != nil {
		log.Debug().Err(err).Msg("could not write to the bridge")
	}
}

// clearDeadlines lifts the server's timeouts from a connection that is about to be upgraded: the
// ping lease watches it instead.
func clearDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{}) // a writer without deadlines has none to clear
	_ = rc.SetWriteDeadline(time.Time{})
}

// ServeBridge runs the socket of an authorised bridge until it ends. Before the upgrade it answers
// 409 for a second run of a live bridge.
//
// yow:mirror server/ts/bridge.ts#prepareHelper
func (b *Broker) ServeBridge(w http.ResponseWriter, r *http.Request, br yowstore.Bridge, credential, run string) {
	b.mu.Lock()
	full := b.helpers >= MaxBridgeSockets || b.closed
	if !full {
		b.helpers++
	}
	b.mu.Unlock()
	if full {
		http.Error(w, "Too many bridge connections", http.StatusServiceUnavailable)
		return
	}
	defer func() {
		b.mu.Lock()
		b.helpers--
		b.mu.Unlock()
	}()
	now := time.Now()
	switch err := b.cfg.Store.AcquireRun(r.Context(), br.HelperID, run, now, now.Add(b.t.Lease)); {
	case errors.Is(err, yowstore.ErrLeaseHeld):
		http.Error(w, bridgeproto.MsgBridgeConnected, http.StatusConflict)
		return
	case errors.Is(err, yowstore.ErrNotFound):
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	case err != nil:
		log.Error().Err(err).Msg("could not take the run lease of the bridge")
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	clearDeadlines(w)
	ws, err := websocket.Accept(w, r, nil)
	if err != nil { // Accept answered
		_, _ = b.cfg.Store.ReleaseRun(context.WithoutCancel(r.Context()), br.HelperID, run, now.Add(b.t.Lease))
		return
	}
	ws.SetReadLimit(readLimit)
	h := &helperConn{ws: ws, id: br.HelperID, run: run, credential: credential, nonce: randomHex(8), period: b.t.Lease, wg: &b.wg,
		closed: make(chan struct{}), until: now.Add(b.t.Lease), in: &edge.Limiter{Rate: EventsPerSecond, Burst: EventBurst}}
	defer func() {
		if h.gone.Swap(true) {
			<-h.closed // let a close with its code finish
		}
		_ = ws.CloseNow()
	}()
	h.lease = time.AfterFunc(b.t.Lease, func() { h.close(bridgeproto.CloseReplaced, "Bridge heartbeat expired") })
	defer h.lease.Stop()

	// What waited for an earlier connection is not sent to this one.
	if err := b.dropCommands(b.ctx); err != nil {
		log.Warn().Err(err).Msg("could not drop the waiting commands of the bridge")
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	if old := b.helper; old != nil {
		old.replaced.Store(true)
		old.close(bridgeproto.CloseReplaced, "Replaced by reconnect")
	}
	if b.run != h.run { // another bridge process knows nothing of what was asked before
		clear(b.pending)
		clear(b.enrols)
		b.run = h.run
	}
	b.helper, b.snapshot = h, nil
	b.mu.Unlock()
	if err := b.publish(b.ctx, dirDown, relayRecord{Type: relayTakeover, Helper: h.nonce}); err != nil {
		log.Warn().Err(err).Msg("could not tell the other instances of the new connection")
	}
	b.touch()
	b.announce(true)
	defer b.detach(h)

	for {
		_, data, err := ws.Read(b.ctx)
		if err == nil && !h.in.Allow("in") {
			h.close(websocket.StatusTryAgainLater, "Too many messages")
			return
		}
		if err != nil || !b.handle(h, data) {
			return
		}
	}
}

func (b *Broker) detach(h *helperConn) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(b.ctx), writeTimeout)
	defer cancel()
	b.mu.Lock()
	current := b.helper == h
	if current {
		b.helper, b.snapshot = nil, nil
	}
	b.mu.Unlock()
	if h.replaced.Load() {
		return
	}
	// The same run may hold the lease again by now, through another instance: that one is left alone.
	released, err := b.cfg.Store.ReleaseRun(ctx, h.id, h.run, h.until)
	if err != nil {
		log.Warn().Err(err).Msg("could not release the run lease of the bridge")
	}
	if released {
		if err := b.dropCommands(ctx); err != nil {
			log.Warn().Err(err).Msg("could not drop the waiting commands of the bridge")
		}
	}
	if current && b.ctx.Err() == nil {
		b.announce(released || err != nil)
	}
}

// renew extends the run lease on a ping and ends a socket whose pairing is over. A database that
// cannot say ends it too.
func (b *Broker) renew(h *helperConn) bool {
	if b.cfg.Enabled != nil && !b.cfg.Enabled() {
		h.close(websocket.StatusGoingAway, "YOW scales are turned off")
		return false
	}
	now := time.Now()
	err := b.cfg.Store.AcquireRun(b.ctx, h.id, h.run, now, now.Add(b.t.Lease))
	if err == nil {
		h.until = now.Add(b.t.Lease)
	}
	// The pairing is read after the lease: one that was revoked in between looks like a held lease.
	if err == nil || errors.Is(err, yowstore.ErrLeaseHeld) {
		if _, gone := b.cfg.Store.BridgeByCredential(b.ctx, bridgeproto.Hash(h.credential), now); gone != nil {
			err = gone
		}
	}
	switch {
	case err == nil:
		return true
	case errors.Is(err, yowstore.ErrNotFound):
		h.close(bridgeproto.CloseRevoked, "Pairing revoked")
	default:
		log.Warn().Err(err).Msg("could not renew the run lease of the bridge")
		h.close(bridgeproto.CloseReplaced, "Bridge heartbeat expired")
	}
	return false
}

// ---- the administrators' panels ----

type uiConn struct {
	admin int64
	out   chan []byte
	done  chan struct{}
	once  sync.Once
}

func (u *uiConn) close() { u.once.Do(func() { close(u.done) }) }

// send queues a message; a panel that does not read is dropped.
func (u *uiConn) send(msg []byte) {
	select {
	case u.out <- msg:
	default:
		u.close()
	}
}

// ServeUI runs the socket of an administrator's panel until it ends. The caller checked who asks
// and the Origin; allowed is asked again from time to time, and ends the socket when false.
func (b *Broker) ServeUI(w http.ResponseWriter, r *http.Request, admin int64, allowed func(context.Context) bool) {
	id := clientPrefix(admin) + randomHex(16)
	u := &uiConn{admin: admin, out: make(chan []byte, uiQueue), done: make(chan struct{})}
	// Where a first panel starts reading the relay, taken before the panel is known to the poll.
	last, err := b.cfg.Relay.LastRelayMessageID(r.Context(), relayChannel, dirUp)
	if err != nil {
		log.Error().Err(err).Msg("could not read the relay")
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	b.mu.Lock()
	mine := 0
	for _, o := range b.uis {
		if o.admin == admin {
			mine++
		}
	}
	if mine >= MaxUIPerAdmin || len(b.uis) >= MaxUI || b.closed {
		b.mu.Unlock()
		http.Error(w, ErrTooMany.Error(), http.StatusTooManyRequests)
		return
	}
	if len(b.uis) == 0 {
		b.cursor, b.synced = last, time.Time{}
	}
	b.uis[id] = u // the place is taken before the upgrade
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.uis, id)
		b.mu.Unlock()
	}()
	clearDeadlines(w)
	// The Origin was checked by the caller, against the address the visitor used.
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ctx := ws.CloseRead(b.ctx) // a panel sends nothing
	write := func(msg []byte) bool {
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		defer cancel()
		return ws.Write(wctx, websocket.MessageText, msg) == nil
	}
	ready := b.connection(bridgeproto.UIReady, id)
	if st, err := b.Status(ctx); err == nil && st.Connected {
		b.mu.Lock()
		local := b.helper != nil
		b.mu.Unlock()
		if !local { // the snapshot follows from the instance that has the bridge
			ready = marshal(bridgeproto.UIMessage{Kind: bridgeproto.UIReady, ClientID: id, Connected: true, HelperID: st.HelperID})
		}
	}
	if !write(ready) {
		return
	}
	b.touch()
	recheck, ping := time.NewTicker(b.t.Recheck), time.NewTicker(b.t.UIPing)
	defer recheck.Stop()
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-u.done:
			_ = ws.Close(websocket.StatusGoingAway, "Closed by the server")
			return
		case msg := <-u.out:
			if !write(msg) {
				return
			}
		case <-recheck.C:
			if !allowed(ctx) {
				_ = ws.Close(websocket.StatusPolicyViolation, "Sign in again")
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := ws.Ping(pctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
