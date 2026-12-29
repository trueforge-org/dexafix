package bridgeclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	bridgeagent "github.com/trueforge-org/dexafix/pkg/yow/bridge/agent"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// Timings are the waits of the socket. DefaultTimings are YOW's.
type Timings struct {
	Open       time.Duration // for the upgrade
	Heartbeat  time.Duration // between the pings of the contract
	Silence    time.Duration // without a message of the server before the socket is given up
	Ping       time.Duration // between the pings of the WebSocket
	PingWait   time.Duration // for their pongs
	Backoff    time.Duration // the first wait before connecting again; it doubles
	MaxBackoff time.Duration
	Healthy    time.Duration // a socket that lasted this long starts the waits anew
	Flush      time.Duration // for the last events to go out before stopping after a transfer
}

// DefaultTimings returns YOW's timings.
func DefaultTimings() Timings {
	return Timings{Open: 20 * time.Second, Heartbeat: bridgeproto.PingInterval, Silence: 35 * time.Second,
		Ping: 20 * time.Second, PingWait: 20 * time.Second, Backoff: time.Second, MaxBackoff: 30 * time.Second,
		Healthy: 30 * time.Second, Flush: time.Second}
}

// The reasons the bridge gives up: no reconnect can help.
var (
	ErrRevoked   = errors.New("Bridge pairing expired or was revoked (HTTP 401). Generate a new invitation on the server. Invitation expiry itself does not end an established pairing.")
	ErrForbidden = errors.New("Server or proxy refused the WebSocket (HTTP 403). Check its access rules; the pairing may still be valid.")
	ErrMismatch  = errors.New("Server rejected the bridge protocol. Update the server and bridge to matching releases, then restart with --resume. Reconnecting cannot resolve this mismatch.")
)

// Options make a Client.
type Options struct {
	// Agent configures the bridge itself; Logf and OnChange are added to the client's.
	Agent     bridgeagent.Config
	Pairing   Pairing
	UserAgent string
	HTTP      *http.Client // nil: the default client
	Timings   *Timings     // nil: DefaultTimings
	Logf      func(format string, args ...any)
	Changed   func() // called when State changed; it must not block
}

// State is what a program shows of the bridge. It holds no secret.
type State struct {
	Server    string
	HelperID  string
	ExpiresAt int64 // Unix seconds; 0: unknown
	Connected bool  // the socket to the server is up
	Flashing  bool  // a firmware transfer runs: do not quit
	Bridge    bridgeagent.Snapshot
	Log       []string // the newest last
}

const maxLog = 200

// Client is one paired bridge.
type Client struct {
	opts    Options
	timings Timings
	agent   *bridgeagent.Agent

	stop     chan struct{}
	stopOnce sync.Once

	mu        sync.Mutex
	connected bool
	log       []string
}

// New makes the bridge of a pairing.
func New(o Options) (*Client, error) {
	if _, err := serverURL(o.Pairing.Server); err != nil {
		return nil, err
	}
	c := &Client{opts: o, timings: DefaultTimings(), stop: make(chan struct{})}
	if o.Timings != nil {
		c.timings = *o.Timings
	}
	if c.opts.Changed == nil {
		c.opts.Changed = func() {}
	}
	config := o.Agent
	config.Logf, config.OnChange = c.logf, c.opts.Changed
	agent, err := bridgeagent.New(config)
	if err != nil {
		return nil, err
	}
	c.agent = agent
	return c, nil
}

func (c *Client) logf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	c.mu.Lock()
	if len(c.log) >= maxLog {
		c.log = c.log[1:]
	}
	c.log = append(c.log, line)
	c.mu.Unlock()
	if c.opts.Logf != nil {
		c.opts.Logf("%s", line)
	}
	c.opts.Changed()
}

// State returns what the bridge is doing.
func (c *Client) State() State {
	s := State{Server: c.opts.Pairing.Server, HelperID: c.opts.Pairing.HelperID, ExpiresAt: c.opts.Pairing.ExpiresAt,
		Flashing: c.agent.Flashing(), Bridge: c.agent.Snapshot()}
	c.mu.Lock()
	defer c.mu.Unlock()
	s.Connected, s.Log = c.connected, slices.Clone(c.log)
	return s
}

func (c *Client) setConnected(v bool) {
	c.mu.Lock()
	c.connected = v
	c.mu.Unlock()
	c.opts.Changed()
}

// Stop asks Run to end. It refuses, and returns false, while a firmware transfer runs.
//
// yow:mirror bridge/src/yow_bridge/__main__.py#run
func (c *Client) Stop() bool {
	if c.agent.Flashing() {
		c.logf("OTA is in progress. Keep this process running until it completes; it cannot safely be cancelled.")
		return false
	}
	c.stopOnce.Do(func() { close(c.stop) })
	return true
}

// Run serves the server until Stop, the end of ctx or a refusal that no reconnect can help (which it
// returns). A firmware transfer is always finished first. The scale is disconnected at the end.
//
// yow:mirror bridge/src/yow_bridge/__main__.py#run
func (c *Client) Run(ctx context.Context) error {
	serving, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		select {
		case <-serving.Done():
			return
		case <-ctx.Done():
			// Like a signal, but the end of ctx is not forgotten: stop once the transfer is over,
			// and give the server the chance to hear how it ended.
			if c.agent.Flashing() {
				c.agent.WaitFlash()
				c.flush()
			}
		case <-c.stop:
			// Stop succeeds only after a transfer ends, when its result and snapshot may still wait
			// for the writer. Send them before the socket closes.
			c.flush()
		}
		cancel()
	}()
	err := c.network(serving)
	cancel()
	<-watched
	// The loss of the credential must not end a transfer either.
	if c.agent.Flashing() {
		c.logf("Waiting for the active firmware transfer before exiting")
		c.agent.WaitFlash()
	}
	c.agent.Close()
	return err
}

// flush waits until the events that wait went out, for at most the flush time.
func (c *Client) flush() {
	for deadline := time.Now().Add(c.timings.Flush); c.agent.Unsent() > 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
}

// network connects, serves and connects again until ctx ends or the server gives up on us.
//
// yow:mirror bridge/src/yow_bridge/__main__.py#network
func (c *Client) network(ctx context.Context) error {
	origin, _ := serverURL(c.opts.Pairing.Server) // checked by New
	socket := *origin
	socket.Scheme = map[string]string{"https": "wss", "http": "ws"}[origin.Scheme]
	socket.Path = bridgeapi.PathSocket
	// One per process: an authenticated reconnect may replace its own half-open socket.
	run := bridgeproto.NewToken()[:32]
	backoff := c.timings.Backoff
	for ctx.Err() == nil {
		var connected time.Time
		ws, status, err := c.dial(ctx, socket.String(), run)
		switch {
		case err == nil:
			c.logf("Connected to %s", c.opts.Pairing.Server)
			connected = time.Now()
			c.setConnected(true)
			err = c.serve(ctx, ws)
			c.setConnected(false)
			if ctx.Err() != nil {
				return nil
			}
			switch code := websocket.CloseStatus(err); code {
			case bridgeproto.CloseProtocol, bridgeproto.CloseNotJSON:
				c.logf("%s", ErrMismatch)
				return ErrMismatch
			default:
				c.logf("Server connection interrupted (WebSocket %d); reconnecting, device operations continue locally", int(code))
			}
		case ctx.Err() != nil:
			return nil
		case status == http.StatusUnauthorized:
			c.logf("%s", ErrRevoked)
			return ErrRevoked
		case status == http.StatusForbidden:
			c.logf("%s", ErrForbidden)
			return ErrForbidden
		case status == http.StatusConflict:
			c.logf("Server still has another bridge socket (HTTP 409); retrying while its heartbeat expires. The saved pairing remains valid.")
		case status != 0:
			c.logf("Server connection failed (HTTP %d); retrying", status)
		default:
			c.logf("Server connection failed; retrying")
		}
		// An upgrade alone is not a healthy connection: keep backing off when the server accepts and
		// closes at once.
		if !connected.IsZero() && time.Since(connected) >= c.timings.Healthy {
			backoff = c.timings.Backoff
		}
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		backoff = min(c.timings.MaxBackoff, 2*backoff)
	}
	return nil
}

// dial upgrades; status is the HTTP status of a refusal, 0 without one.
func (c *Client) dial(ctx context.Context, address, run string) (*websocket.Conn, int, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timings.Open)
	defer cancel()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+c.opts.Pairing.Credential)
	header.Set(bridgeproto.HeaderRun, run)
	header.Set("User-Agent", c.opts.UserAgent)
	ws, res, err := websocket.Dial(ctx, address, &websocket.DialOptions{HTTPClient: httpClient(c.opts.HTTP), HTTPHeader: header})
	status := 0
	if res != nil {
		status = res.StatusCode
	}
	if err != nil {
		return nil, status, err
	}
	ws.SetReadLimit(bridgeproto.MaxMessageBytes)
	return ws, status, nil
}

var errNotMessage = errors.New("not a bridge message")

// serve runs one socket until it ends and returns why.
func (c *Client) serve(ctx context.Context, ws *websocket.Conn) error {
	// The socket outlives ctx only to be closed properly.
	socket, drop := context.WithCancel(context.WithoutCancel(ctx))
	var pumps sync.WaitGroup
	defer func() {
		drop()
		pumps.Wait()
		_ = ws.CloseNow()
	}()
	send := func(data []byte) error {
		wctx, cancel := context.WithTimeout(socket, c.timings.PingWait)
		defer cancel()
		return ws.Write(wctx, websocket.MessageText, data)
	}
	// Drop what is stale before the snapshot is taken: dropping after could lose an outcome.
	c.agent.Drain()
	snapshot, _ := json.Marshal(c.agent.Snapshot()) // strings, numbers and raw JSON
	// A write that fails ends the socket, which the reader below reports.
	_ = send(bridgeproto.BridgeMessage(bridgeproto.KindHello, nil, map[string]any{"snapshot": json.RawMessage(snapshot)}))
	var last struct {
		sync.Mutex
		received time.Time
	}
	last.received = time.Now()
	// The events of the bridge.
	pumps.Go(func() {
		for {
			event, err := c.agent.Next(socket)
			if err != nil || send(event) != nil {
				return // a failed write ends the socket, which the reader sees
			}
			c.agent.Sent()
		}
	})
	// The WebSocket's own pings can be answered by a proxy; the contract's show that the broker
	// still is there.
	pumps.Go(func() {
		beat, ping := time.NewTicker(c.timings.Heartbeat), time.NewTicker(c.timings.Ping)
		defer beat.Stop()
		defer ping.Stop()
		for {
			select {
			case <-socket.Done():
				return
			case <-ctx.Done():
				_ = ws.Close(websocket.StatusNormalClosure, "")
				return
			case <-ping.C:
				wait, cancel := context.WithTimeout(socket, c.timings.PingWait)
				err := ws.Ping(wait)
				cancel()
				if err != nil {
					_ = ws.CloseNow()
					return
				}
			case <-beat.C:
				last.Lock()
				silent := time.Since(last.received) > c.timings.Silence
				last.Unlock()
				if silent || send(bridgeproto.BridgeMessage(bridgeproto.KindPing, nil, nil)) != nil {
					_ = ws.CloseNow()
					return
				}
			}
		}
	})
	for {
		kind, data, err := ws.Read(socket)
		if err != nil {
			return err
		}
		if kind != websocket.MessageText {
			continue
		}
		var message map[string]json.RawMessage
		if json.Unmarshal(data, &message) != nil || message == nil {
			return errNotMessage
		}
		last.Lock()
		last.received = time.Now()
		last.Unlock()
		if strings.Trim(string(message["kind"]), `"`) != bridgeproto.KindPong {
			c.agent.Accept(ctx, message)
		}
	}
}
