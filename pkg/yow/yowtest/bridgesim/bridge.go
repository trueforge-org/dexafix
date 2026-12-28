// Package bridgesim simulates a bridge program on DexaFix's bridge door and the scale it talks to
// over Bluetooth, for tests: it pairs with a server, opens the bridge socket and answers the whole
// command set with a simulated device, and it can inject faults (design sections 22 and 23).
//
// The package is test support. It is independent of the code under test on purpose: it does not
// import pkg/yow/bridge/proto or pkg/shared/bridgeapi, and it writes its messages on its own, from
// the yow.bridge contract and the bridge's own behaviour. The simulated device is a scalesim.Scale,
// so the scale can log in with the secret, server and firmware the bridge set up. Production code
// must not import it (pkg/yow/boundary_test.go).
package bridgesim

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
)

// maxMessage is the biggest message the bridge reads.
const maxMessage = 65536

// The bridge door on the server and the type of an invitation for it. They are the simulator's
// own, so that it stays independent of the packages the server uses.
const (
	pathExchange   = "/api/v1/bridge/exchange"
	pathSocket     = "/api/v1/bridge/socket"
	invitationType = "dexafix"
)

// Invitation is what the server's administrator page shows.
type Invitation struct {
	Version int    `json:"version"`
	Type    string `json:"type"`
	Server  string `json:"server"`
	Token   string `json:"token"`
}

// StatusError is a refusal of the exchange or of the socket upgrade.
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("bridgesim: the server answered %d %s", e.Code, e.Message)
}

// FaultKind is what goes wrong when a command arrives.
type FaultKind int

// The faults. Oversize, Malformed and UnknownKind send a bad message and then handle the command as
// usual.
const (
	Drop          FaultKind = iota // the socket is closed without a word
	Silent                         // nothing more is sent on this socket, pings included
	Fail                           // an error event that is not retryable
	FailRetryable                  // an error event that is retryable
	Oversize                       // a message over 64 KiB
	Malformed                      // a message that is not JSON
	UnknownKind                    // a message of a kind no server knows
	Slow                           // the operation waits until Release is closed, or it is cancelled
)

// Fault is one injected fault.
type Fault struct {
	Kind    FaultKind
	Release <-chan struct{} // Slow only
}

// Bridge is one simulated bridge process with its device.
type Bridge struct {
	Scale *scalesim.Scale
	// HTTP is used for the exchange and the socket (default http.DefaultClient).
	HTTP *http.Client
	// PingInterval is how often a served socket pings (default 10 s; negative: never).
	PingInterval time.Duration
	// Wait waits between reconnects of Run (default a timer of one second).
	Wait func(context.Context) error
	// Logf, when set, is told what happens. It never gets a secret or a password.
	Logf func(format string, args ...any)

	// RunID stays the same over reconnects. AttemptID, when set, is used for the next exchange.
	RunID, AttemptID string
	// The pairing: set by Pair.
	Server, Credential, HelperID string
	ExpiresAt                    int64

	mu     sync.Mutex
	dev    device
	faults map[string][]Fault
	socket *Socket
	pongs  int
}

// New returns a bridge with the scale in range, on its stock firmware. Installing firmware brings it
// to the version scale.Firmware has now.
func New(scale *scalesim.Scale) *Bridge {
	return &Bridge{Scale: scale, RunID: randomHex(16), dev: newDevice(scale), faults: map[string][]Fault{}}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // cannot fail
	return hex.EncodeToString(b)
}

func (b *Bridge) log(format string, args ...any) {
	if b.Logf != nil {
		b.Logf(format, args...)
	}
}

func (b *Bridge) client() *http.Client {
	if b.HTTP != nil {
		return b.HTTP
	}
	return http.DefaultClient
}

// Inject queues a fault for the next command of that name.
func (b *Bridge) Inject(command string, f Fault) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.faults[command] = append(b.faults[command], f)
}

// Pongs counts the pongs received.
func (b *Bridge) Pongs() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pongs
}

// serverURL checks the server of an invitation as the bridge does: an origin, https unless it is on
// this computer.
func serverURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("bridgesim: the server must be an origin, without credentials or a path")
	}
	loopback := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback) {
		return nil, errors.New("bridgesim: the server must use https, or http on loopback")
	}
	u.Path = ""
	return u, nil
}

// Pair exchanges the invitation (the JSON the server shows) for a credential.
func (b *Bridge) Pair(ctx context.Context, invitation []byte) error {
	var in Invitation
	if json.Unmarshal(invitation, &in) != nil || in.Version != 1 || in.Token == "" || in.Type != invitationType {
		return errors.New("bridgesim: invalid pairing invitation")
	}
	u, err := serverURL(in.Server)
	if err != nil {
		return err
	}
	attempt := b.AttemptID
	if attempt == "" {
		attempt = randomHex(16)
	}
	body, _ := json.Marshal(map[string]string{"token": in.Token, "attemptId": attempt})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String()+pathExchange, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := b.client().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if err != nil {
		return err
	}
	var out struct {
		Credential, HelperID, Error string
		ExpiresAt                   int64
	}
	_ = json.Unmarshal(data, &out)
	if resp.StatusCode != http.StatusOK {
		return &StatusError{resp.StatusCode, out.Error}
	}
	if out.Credential == "" {
		return errors.New("bridgesim: the server did not return a bridge credential")
	}
	b.Server, b.Credential, b.HelperID, b.ExpiresAt = u.String(), out.Credential, out.HelperID, out.ExpiresAt
	return nil
}

// Socket is one open bridge socket.
type Socket struct {
	b      *Bridge
	conn   *websocket.Conn
	silent bool // guarded by b.mu
}

// Dial opens the socket and sends hello. A refused upgrade is a *StatusError (401: the credential is
// expired or revoked; 409: another run is connected).
func (b *Bridge) Dial(ctx context.Context) (*Socket, error) {
	u, err := serverURL(b.Server)
	if err != nil {
		return nil, err
	}
	u.Path = pathSocket
	conn, resp, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPClient: b.client(), HTTPHeader: http.Header{
		"Authorization": {"Bearer " + b.Credential}, "X-Yow-Bridge-Run": {b.RunID},
	}})
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			return nil, &StatusError{Code: resp.StatusCode}
		}
		return nil, err
	}
	conn.SetReadLimit(maxMessage)
	s := &Socket{b: b, conn: conn}
	b.mu.Lock()
	b.socket = s
	hello := envelope("hello")
	hello["snapshot"] = b.dev.snapshot()
	b.mu.Unlock()
	s.send(hello)
	return s, nil
}

func envelope(kind string) map[string]any {
	return map[string]any{"protocol": "yow.bridge", "version": 1, "kind": kind}
}

func (s *Socket) send(v any) {
	data, _ := json.Marshal(v)
	s.write(data)
}

// write sends one text message; a socket that is gone or silent takes nothing.
func (s *Socket) write(data []byte) {
	s.b.mu.Lock()
	silent := s.silent
	s.b.mu.Unlock()
	if !silent {
		_ = s.conn.Write(context.Background(), websocket.MessageText, data)
	}
}

// Ping sends one application ping.
func (s *Socket) Ping() { s.send(envelope("ping")) }

// Close ends the socket. Operations go on: they belong to the bridge.
func (s *Socket) Close() { _ = s.conn.CloseNow() }

// Serve pings and answers commands until the socket or ctx ends; it returns why.
func (s *Socket) Serve(ctx context.Context) error {
	defer s.Close()
	interval := s.b.PingInterval
	if interval == 0 {
		interval = 10 * time.Second
	}
	done := make(chan struct{})
	defer close(done)
	if interval > 0 {
		go func() {
			t := time.NewTicker(interval)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					s.Ping()
				}
			}
		}()
	}
	for {
		_, data, err := s.conn.Read(ctx)
		if err != nil {
			return err
		}
		var c command
		if err := json.Unmarshal(data, &c); err != nil {
			return fmt.Errorf("bridgesim: the server sent a message that is not JSON: %w", err)
		}
		if c.Kind == "pong" {
			s.b.mu.Lock()
			s.b.pongs++
			s.b.mu.Unlock()
			continue
		}
		s.accept(c)
	}
}

// Run dials and serves, reconnecting as the bridge does, until ctx ends, the pairing is refused
// (401, 403) or the server rejects the protocol.
func (b *Bridge) Run(ctx context.Context) error {
	wait := b.Wait
	if wait == nil {
		wait = func(ctx context.Context) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
				return nil
			}
		}
	}
	for {
		s, err := b.Dial(ctx)
		if err == nil {
			b.log("connected to %s", b.Server)
			err = s.Serve(ctx)
			switch websocket.CloseStatus(err) {
			case websocket.StatusProtocolError, websocket.StatusUnsupportedData:
				return err
			}
		}
		var status *StatusError
		if errors.As(err, &status) && (status.Code == http.StatusUnauthorized || status.Code == http.StatusForbidden) {
			return err
		}
		b.log("connection interrupted: %v", err)
		if werr := wait(ctx); werr != nil {
			return werr
		}
	}
}
