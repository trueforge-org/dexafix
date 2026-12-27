// Package core is DexaFix's bridge for the phone app: what the desktop program dexafix-bridge does,
// without a window, in types that gomobile can bind (ios/scripts/build-core.sh). It is a facade over
// pkg/yow/bridge: the client pairs with the server and keeps the socket, the agent runs the server's
// commands and flashes, and ble.Central drives Bluetooth LE through the Radio the app implements.
//
// The exported API keeps to what gomobile binds: strings, booleans, integers, []byte, errors,
// interfaces and pointers to structs.
//
// The pairing holds the bridge's credential. The client package stores it in the state directory,
// readable by its owner only; the app must protect that directory as well: a data protection class
// that a locked phone keeps closed (but that allows a transfer that runs to finish, so
// completeUntilFirstUserAuthentication), and excluded from backups.
package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	bridgeagent "github.com/trueforge-org/dexafix/pkg/yow/bridge/agent"
	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
	bridgeclient "github.com/trueforge-org/dexafix/pkg/yow/bridge/client"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// What the server is told about this program.
const (
	systemName = "iOS"
	bluetooth  = "CoreBluetooth"
)

var (
	errFlashing    = errors.New("A firmware update is running and cannot be cancelled. Wait until it is finished: stopping now could leave the scale unusable.")
	errNotPaired   = errors.New("This phone is not paired: open the scale set-up page from the app")
	errNotOurs     = errors.New("This invitation is not for the DexaFix app: make one from the app's scale set-up")
	errNoStateDir  = errors.New("A state directory is required")
	errNoInterface = errors.New("A radio and a listener are required")
)

const classicMessage = "This scale needs Bluetooth Classic, which an iPhone cannot use. Set it up with the DexaFix bridge program on a computer."

// classic is the backend of the models an iPhone cannot reach.
type classic struct{}

func (classic) Scan(context.Context, func(scale.Candidate)) error {
	return &scale.Error{Kind: scale.ValueError, Message: classicMessage}
}

func (classic) Connect(context.Context, string, func([]byte), func()) (scale.Transport, error) {
	return nil, &scale.Error{Kind: scale.ValueError, Message: classicMessage}
}

// Bridge is the phone's bridge. There is one per state directory. Its methods may be called from any
// thread; Pair, Start, Stop and Forget wait for the network or for the scale, so not from the main
// one.
type Bridge struct {
	stateDir, version string
	radio             Radio
	out               *outbox

	// Set by tests only, before the bridge runs.
	timings      *bridgeclient.Timings
	bleTimings   bridgeble.Timings
	scaleTimings *scale.Timings
	inspect      func(image []byte, model string) (patch.Report, error)
	http         *http.Client

	// life is held while a client is started or stopped, so that only one ever runs. It is taken
	// before mu and never by what the client calls back.
	life sync.Mutex

	mu      sync.Mutex
	client  *bridgeclient.Client
	done    chan struct{} // closed when client's Run returned
	stored  *bridgeclient.Pairing
	pairing bool
	notice  string
}

// NewBridge makes the bridge whose pairing is kept in stateDir. version is the app's. It connects to
// nothing: call Start to resume a stored pairing.
func NewBridge(stateDir, version string, radio Radio, listener Listener) (*Bridge, error) {
	if stateDir == "" {
		return nil, errNoStateDir
	}
	if radio == nil || listener == nil {
		return nil, errNoInterface
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("Could not make the state directory: %w", err)
	}
	b := &Bridge{stateDir: stateDir, version: version, radio: radio, bleTimings: bridgeble.DefaultTimings()}
	b.out = &outbox{listener: listener, state: b.StateJSON, interval: 100 * time.Millisecond}
	switch p, err := bridgeclient.Load(stateDir); {
	case err == nil:
		b.stored = &p
	case !errors.Is(err, fs.ErrNotExist):
		b.notice = clean(err.Error())
	}
	return b, nil
}

func (b *Bridge) userAgent() string { return "DexaFix-iOS/" + b.version }

func (b *Bridge) logf(format string, args ...any) { b.out.log(clean(fmt.Sprintf(format, args...))) }

// say keeps an error for the state.
func (b *Bridge) say(notice string) {
	b.mu.Lock()
	b.notice = clean(notice)
	b.mu.Unlock()
	b.out.changed()
}

// recovered makes an error of a panic, so that it does not end the app.
func recovered(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("The bridge failed: %v", p)
	}
}

func (b *Bridge) setPairing(v bool) {
	b.mu.Lock()
	b.pairing = v
	if v {
		b.notice = ""
	}
	b.mu.Unlock()
	b.out.changed()
}

// Pair trades the invitation of the set-up page for a pairing, stores it and connects. verifier is
// the one whose challenge the app opened that page with. A pairing that is running is stopped first
// (refused during a firmware update) and resumed when the exchange fails.
func (b *Bridge) Pair(invitationJSON, verifier string) (err error) {
	defer recovered(&err)
	invitation, err := bridgeclient.ParseInvitation([]byte(invitationJSON))
	if err != nil {
		return err
	}
	if invitation.Type != bridgeapi.InvitationType {
		return errNotOurs
	}
	if b.Flashing() {
		return errFlashing
	}
	b.life.Lock()
	defer b.life.Unlock()
	b.mu.Lock()
	running := b.client != nil
	b.mu.Unlock()
	if !b.stop() {
		return errFlashing
	}
	b.setPairing(true)
	defer b.setPairing(false)
	// The server refuses to replace a bridge that is connected, so this comes after stopping ours.
	pairing, err := bridgeclient.Exchange(context.Background(), b.http, invitation, b.userAgent(), bridgeclient.WithVerifier(verifier))
	if err == nil {
		if err = bridgeclient.Save(b.stateDir, pairing); err != nil {
			err = fmt.Errorf("Could not store the pairing: %w", err)
		}
	}
	if err != nil {
		if running {
			if rerr := b.start(); rerr != nil {
				b.logf("Could not resume the earlier pairing: %v", rerr)
			}
		}
		b.say(err.Error())
		return err
	}
	b.mu.Lock()
	b.stored = &pairing
	b.mu.Unlock()
	b.logf("Paired with %s", pairing.Server)
	return b.connect(pairing)
}

// Start connects with the stored pairing. It does nothing when the bridge runs; after the server
// refused the bridge it tries again.
func (b *Bridge) Start() (err error) {
	defer recovered(&err)
	b.life.Lock()
	defer b.life.Unlock()
	return b.start()
}

// start is Start with life held.
func (b *Bridge) start() error {
	b.mu.Lock()
	client, done := b.client, b.done
	b.mu.Unlock()
	if client != nil {
		select {
		case <-done: // refused earlier: start over
		default:
			return nil
		}
	}
	pairing, err := bridgeclient.Load(b.stateDir)
	if errors.Is(err, fs.ErrNotExist) {
		return errNotPaired
	}
	if err != nil {
		b.say(err.Error())
		return err
	}
	b.mu.Lock()
	b.notice = ""
	b.mu.Unlock()
	b.logf("Resuming the stored pairing with %s", pairing.Server)
	return b.connect(pairing)
}

// connect runs the bridge of a pairing until it is stopped or refused. life is held.
func (b *Bridge) connect(pairing bridgeclient.Pairing) error {
	client, err := bridgeclient.New(bridgeclient.Options{
		Agent: bridgeagent.Config{StateDir: b.stateDir, Backend: b.backend, Version: b.version, OS: systemName,
			Backends: []string{bluetooth}, ScaleTimings: b.scaleTimings, Inspect: b.inspect, KeepAwake: b.keepAwake},
		Pairing: pairing, UserAgent: b.userAgent(), HTTP: b.http, Timings: b.timings,
		Logf: func(format string, args ...any) { b.logf(format, args...) }, Changed: b.out.changed,
	})
	if err != nil {
		b.say(err.Error())
		return err
	}
	done := make(chan struct{})
	b.mu.Lock()
	b.client, b.done = client, done
	b.mu.Unlock()
	go func() {
		err := client.Run(context.Background())
		close(done)
		if err != nil {
			b.say(err.Error())
		}
		b.out.changed()
	}()
	b.out.changed()
	return nil
}

func (b *Bridge) backend(model string) scale.Backend {
	if p, ok := yowprofile.Lookup(model); ok && p.Classic() {
		return classic{}
	}
	// ble bounds each call; the adapter gives up on a Connect first, to cancel it.
	timings := b.bleTimings
	timings.Connect += timings.Short
	return &bridgeble.Central{Radio: radio{r: b.radio, timings: b.bleTimings}, Timings: &timings, Logf: b.logf}
}

func (b *Bridge) keepAwake() (func(), error) {
	b.out.awake(true)
	return func() { b.out.awake(false) }, nil
}

// stop ends the running bridge and waits for it, which disconnects the scale. It returns false,
// and stops nothing, during a firmware update. life is held.
func (b *Bridge) stop() bool {
	b.mu.Lock()
	client, done := b.client, b.done
	b.mu.Unlock()
	if client == nil {
		return true
	}
	if !client.Stop() {
		return false
	}
	<-done
	b.mu.Lock()
	b.client, b.done = nil, nil
	b.mu.Unlock()
	b.out.changed()
	return true
}

// Stop disconnects from the server and the scale and keeps the pairing. It is refused during a
// firmware update.
func (b *Bridge) Stop() (err error) {
	defer recovered(&err)
	if b.Flashing() {
		return errFlashing
	}
	b.life.Lock()
	defer b.life.Unlock()
	if !b.stop() {
		return errFlashing
	}
	return nil
}

// Forget stops the bridge and removes the stored pairing from the phone. The server still accepts it
// until the person ends it on the set-up page or it expires.
func (b *Bridge) Forget() (err error) {
	defer recovered(&err)
	if b.Flashing() {
		return errFlashing
	}
	b.life.Lock()
	defer b.life.Unlock()
	if !b.stop() {
		return errFlashing
	}
	if err := bridgeclient.Forget(b.stateDir); err != nil {
		err = fmt.Errorf("Could not remove the stored pairing: %w", err)
		b.say(err.Error())
		return err
	}
	b.mu.Lock()
	b.stored, b.notice = nil, ""
	b.mu.Unlock()
	b.logf("The pairing was removed from this phone")
	b.out.changed()
	return nil
}

// Flashing reports a firmware transfer that must not be interrupted.
func (b *Bridge) Flashing() bool {
	b.mu.Lock()
	client := b.client
	b.mu.Unlock()
	return client != nil && client.State().Flashing
}

// clean makes text from a scale or a server fit to show: one line, at most 400 characters, without
// control or direction-changing characters.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 400 {
		s = string(r[:400]) + "…"
	}
	return s
}
