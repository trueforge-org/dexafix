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
	bridgerecord "github.com/trueforge-org/dexafix/pkg/yow/bridge/record"
)

type helperConn struct {
	ws         *websocket.Conn
	out        chan []byte // what waits to be written, by one writer
	line       *line       // of its bridge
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
	// ctx ends when the socket is served no more: a transfer to it ends then.
	ctx context.Context
	wg  *sync.WaitGroup
}

// close closes the socket with a code, without waiting for the other side. A nil socket is closed.
func (h *helperConn) close(code websocket.StatusCode, reason string) {
	if h == nil || h.gone.Swap(true) {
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

// write queues a message for the bridge. It never waits: a full queue is ErrSlowBridge, a socket
// that is closing ErrDisconnected.
func (h *helperConn) write(msg []byte) error {
	if h.gone.Load() {
		return ErrDisconnected
	}
	select {
	case h.out <- msg:
		return nil
	default:
		return ErrSlowBridge
	}
}

// writeQueued writes what is queued until ctx ends or a write fails, which also ends the socket.
func (h *helperConn) writeQueued(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-h.out:
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := h.ws.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				log.Debug().Err(err).Msg("could not write to the bridge")
				return
			}
		}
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
func (b *Broker) ServeBridge(w http.ResponseWriter, r *http.Request, br bridgerecord.Bridge, credential, run string, admitted func()) {
	limit := b.limit(r.Context(), br.UserID, MaxBridgeSockets, ReservedBridgeSockets)
	who := holder{br.UserID, br.HouseholdID}
	b.mu.Lock()
	mine := 0 // over all the person's households
	for other, n := range b.sockets {
		if other.user == who.user {
			mine += n
		}
	}
	full := b.helpers >= limit || b.sockets[who] >= MaxBridgeSocketsPerPairing || mine >= MaxBridgeSocketsPerUser || b.closed
	if !full {
		b.helpers++
		b.sockets[who]++
	}
	b.mu.Unlock()
	if full {
		http.Error(w, "Too many bridge connections", http.StatusServiceUnavailable)
		return
	}
	defer func() {
		b.mu.Lock()
		b.helpers--
		if b.sockets[who]--; b.sockets[who] == 0 {
			delete(b.sockets, who)
		}
		b.mu.Unlock()
	}()
	switch ok, err := b.allowed(r.Context(), br.UserID, br.HouseholdID); {
	case err != nil:
		log.Error().Err(err).Msg("could not check who may have the bridge")
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	case !ok:
		if err := b.Revoke(r.Context(), br.HelperID); err != nil {
			log.Warn().Err(err).Msg("could not revoke the bridge")
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	now := time.Now()
	switch err := b.cfg.Store.AcquireRun(r.Context(), br.HelperID, run, now, now.Add(b.t.Lease)); {
	case errors.Is(err, bridgerecord.ErrLeaseHeld):
		http.Error(w, bridgeproto.MsgBridgeConnected, http.StatusConflict)
		return
	case errors.Is(err, bridgerecord.ErrNotFound):
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	case err != nil:
		log.Error().Err(err).Msg("could not take the run lease of the bridge")
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	clearDeadlines(w)
	admitted() // the socket stays open: the caller keeps no place in a load budget for it
	ws, err := websocket.Accept(w, r, nil)
	if err != nil { // Accept answered
		_, _ = b.cfg.Store.ReleaseRun(context.WithoutCancel(r.Context()), br.HelperID, run, now.Add(b.t.Lease))
		return
	}
	ws.SetReadLimit(readLimit)
	h := &helperConn{ws: ws, out: make(chan []byte, outQueue), id: br.HelperID, run: run, credential: credential, nonce: randomHex(8), period: b.t.Lease, wg: &b.wg,
		closed: make(chan struct{}), until: now.Add(b.t.Lease), in: &edge.Limiter{Rate: EventsPerSecond, Burst: EventBurst}}
	// The writer ends after the socket is closed, so that it does not cut a close frame short.
	wctx, stopWriting := context.WithCancel(b.ctx)
	written := make(chan struct{})
	go func() {
		defer close(written)
		h.writeQueued(wctx)
	}()
	defer func() {
		stopWriting()
		<-written
	}()
	served, end := context.WithCancel(b.ctx)
	defer end()
	h.ctx = served
	defer func() {
		if h.gone.Swap(true) {
			<-h.closed // let a close with its code finish
		}
		_ = ws.CloseNow()
	}()
	h.lease = time.AfterFunc(b.t.Lease, func() { h.close(bridgeproto.CloseReplaced, "Bridge heartbeat expired") })
	defer h.lease.Stop()

	// What waited for an earlier connection is not sent to this one.
	if err := b.dropCommands(b.ctx, br.HelperID); err != nil {
		log.Warn().Err(err).Msg("could not drop the waiting commands of the bridge")
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	l := b.lineFor(br)
	for key, other := range b.lines {
		if other != l && other.holder == l.holder { // a socket of an earlier pairing, which was not live
			other.helper.close(bridgeproto.CloseRevoked, "Pairing revoked")
			delete(b.lines, key)
		}
	}
	if old := l.helper; old != nil {
		old.replaced.Store(true)
		old.close(bridgeproto.CloseReplaced, "Replaced by reconnect")
	}
	if l.run != h.run { // another bridge process knows nothing of what was asked before
		clear(l.pending)
		clear(l.enrols)
		l.run = h.run
	}
	clear(l.sleeps)
	l.sleepMAC, l.sleepProbed, l.change = "", "", nil
	if f := l.sleepFlow; f != nil {
		l.sleepFlow = nil
		f.cancel()
	}
	h.line = l
	l.helper, l.snapshot = h, nil
	if l.transfer != nil { // to the earlier socket: that ends it, and the new one starts free
		l.transfer.cancel()
		l.transfer = nil
	}
	b.mu.Unlock()
	if err := b.publish(b.ctx, l.id, dirDown, relayRecord{Type: relayTakeover, Helper: h.nonce}); err != nil {
		log.Warn().Err(err).Msg("could not tell the other instances of the new connection")
	}
	defer b.detach(h)
	// The pairing or the right to it may have ended since it was checked, before a revocation could
	// find this socket: here, or through a relay message the drop above removed. So it is asked again
	// now that the socket is known, and after the takeover notice, so that an earlier socket elsewhere
	// is closed whatever happens to this one.
	if !b.renew(h) {
		return
	}
	b.touch(l.holder)
	b.announce(l, true)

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
	l := h.line
	current := l.helper == h
	if current {
		l.helper, l.snapshot = nil, nil
		if f := l.sleepFlow; f != nil {
			l.sleepFlow = nil
			f.cancel()
		}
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
		if err := b.dropCommands(ctx, h.id); err != nil {
			log.Warn().Err(err).Msg("could not drop the waiting commands of the bridge")
		}
	}
	if current && b.ctx.Err() == nil {
		b.announce(l, released || err != nil)
	}
}

// renew extends the run lease on a ping and ends a socket whose pairing is over. A database that
// cannot say ends it too.
func (b *Broker) renew(h *helperConn) bool {
	now := time.Now()
	err := b.cfg.Store.AcquireRun(b.ctx, h.id, h.run, now, now.Add(b.t.Lease))
	if err == nil {
		h.until = now.Add(b.t.Lease)
	}
	// The pairing is read after the lease: one that was revoked in between looks like a held lease.
	if err == nil || errors.Is(err, bridgerecord.ErrLeaseHeld) {
		if _, gone := b.cfg.Store.BridgeByCredential(b.ctx, bridgeproto.Hash(h.credential), now); gone != nil {
			err = gone
		}
	}
	allowed := true
	if err == nil {
		allowed, err = b.allowed(b.ctx, h.line.user, h.line.household)
	}
	switch {
	case err == nil && allowed:
		return true
	case err == nil:
		if err := b.Revoke(b.ctx, h.id); err != nil {
			log.Warn().Err(err).Msg("could not revoke the bridge")
			h.close(bridgeproto.CloseRevoked, "Pairing revoked")
		}
	case errors.Is(err, bridgerecord.ErrNotFound):
		h.close(bridgeproto.CloseRevoked, "Pairing revoked")
	default:
		log.Warn().Err(err).Msg("could not renew the run lease of the bridge")
		h.close(bridgeproto.CloseReplaced, "Bridge heartbeat expired")
	}
	return false
}

// ---- the users' panels ----

type uiConn struct {
	holder
	out  chan []byte
	done chan struct{}
	once sync.Once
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

// ServeUI runs the socket of a user's panel for the bridge of a household (0: none) until it ends.
// The caller checked who asks, that they may for this household, and the Origin; allowed is asked
// again from time to time, and ends the socket when false.
func (b *Broker) ServeUI(w http.ResponseWriter, r *http.Request, user, household int64, allowed func(context.Context) bool) {
	who := holder{user, household}
	id := clientPrefix(who) + randomHex(16)
	u := &uiConn{holder: who, out: make(chan []byte, uiQueue), done: make(chan struct{})}
	unavailable := func(err error) {
		log.Error().Err(err).Msg("could not read the relay")
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
	}
	br, err := b.cfg.Store.BridgeOfUser(r.Context(), user, household, time.Now())
	paired := err == nil
	if err != nil && !errors.Is(err, bridgerecord.ErrNotFound) {
		unavailable(err)
		return
	}
	// Where a first panel starts reading the relay, taken before the panel is known to the poll.
	var last int64
	if paired {
		if last, err = b.cfg.Relay.LastRelayMessageID(r.Context(), relayChannel(br.HelperID), dirUp); err != nil {
			unavailable(err)
			return
		}
	}
	limit := b.limit(r.Context(), user, MaxUI, ReservedUI)
	b.mu.Lock()
	mine, same := 0, 0 // panels of the person, and of this pairing
	for _, o := range b.uis {
		if o.user == user {
			mine++
		}
		if o.holder == who {
			same++
		}
	}
	if same >= MaxUIPerPairing || mine >= MaxUIPerUser || len(b.uis) >= limit || b.closed {
		b.mu.Unlock()
		http.Error(w, ErrTooMany.Error(), http.StatusTooManyRequests)
		return
	}
	switch {
	case paired:
		if l := b.lineFor(br); same == 0 {
			l.cursor, l.synced = last, time.Time{}
		}
	case b.lineOf(who) == nil:
		b.lines[noBridge(who)] = newLine("", who)
	}
	b.uis[id] = u // the place is taken before the upgrade
	b.mu.Unlock()
	defer b.leave(id, who)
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
	ready := b.connection(who, bridgeproto.UIReady, id)
	if st, err := b.Status(ctx, user, household); err == nil && st.Connected {
		if b.localHelper(who) == nil { // the snapshot follows from the instance that has the bridge
			ready = marshal(bridgeproto.UIMessage{Kind: bridgeproto.UIReady, ClientID: id, Connected: true, HelperID: st.HelperID})
		}
	}
	if !write(ready) {
		return
	}
	b.touch(who)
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
			b.checkRights(ctx, who)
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

// leave removes a panel, and the line of a holder who has neither a panel nor a bridge any more.
func (b *Broker) leave(id string, who holder) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.uis, id)
	for _, u := range b.uis {
		if u.holder == who {
			return
		}
	}
	delete(b.lines, noBridge(who))
}
