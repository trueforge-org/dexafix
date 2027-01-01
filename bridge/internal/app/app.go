// Package app is what the bridge program does, without its window: it pairs with a DexaFix server
// from a pasted invitation, resumes and forgets a stored pairing, runs the bridge and says what a
// window shows of it. It draws nothing, so it is tested as it is.
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	bridgeagent "github.com/trueforge-org/dexafix/pkg/yow/bridge/agent"
	bridgeclient "github.com/trueforge-org/dexafix/pkg/yow/bridge/client"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
)

// Options make an App. StateDir and Backend are required.
type Options struct {
	StateDir string // where the pairing and the journal are kept
	Version  string // the program's, sent to the server
	Backend  func(model string) scale.Backend
	Backends []string // the Bluetooth this system has, for the server

	HTTP    *http.Client          // nil: the default client
	Timings *bridgeclient.Timings // nil: the client's defaults
	Print   func(line string)     // where log lines also go; may be nil
	// KeepAwake keeps the computer awake during a firmware update; it may be nil.
	KeepAwake func() (release func(), err error)
	// Changed is called when View changed. It may be nil. It can be called with the bridge's locks
	// held: it must neither block nor call a method of the App.
	Changed func()
	Now     func() time.Time // nil: time.Now

	// inspect replaces the check of a firmware image in tests, which have no vendor image.
	inspect func(image []byte, model string) (patch.Report, error)
}

// App is the running program. It is safe for concurrent use.
type App struct {
	o Options

	// life is held while a client is started or stopped, so that only one ever runs. It is taken
	// before mu and never by what the client calls back.
	life sync.Mutex

	mu      sync.Mutex
	client  *bridgeclient.Client
	done    chan struct{} // closed when client's Run returned
	pairing bool          // an invitation is being exchanged
	closing bool
	notice  string
	log     []string
}

const maxLog = 2000

// New makes an App. Nothing happens before Start or Pair.
func New(o Options) *App {
	if o.Changed == nil {
		o.Changed = func() {}
	}
	if o.Print == nil {
		o.Print = func(string) {}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &App{o: o}
}

func (a *App) userAgent() string { return "DexaFix-bridge/" + a.o.Version }

// Logf keeps a line of the Bluetooth layer for the window, as logf does.
func (a *App) Logf(format string, args ...any) { a.logf(format, args...) }

// logf keeps a line for the window. It is never given a secret.
func (a *App) logf(format string, args ...any) {
	line := a.o.Now().Format("15:04:05") + " " + clean(fmt.Sprintf(format, args...), 1000)
	a.mu.Lock()
	if len(a.log) >= maxLog {
		a.log = a.log[1:]
	}
	a.log = append(a.log, line)
	a.mu.Unlock()
	a.o.Print(line)
	a.o.Changed()
}

func (a *App) say(notice string) {
	a.mu.Lock()
	a.notice = notice
	a.mu.Unlock()
	a.o.Changed()
}

// fail shows an error and keeps it in the log.
func (a *App) fail(err error) {
	a.logf("Error: %v (%T)", err, err)
	a.say(clean(err.Error(), 400))
}

// Start resumes a stored pairing, if there is one.
func (a *App) Start() {
	a.life.Lock()
	defer a.life.Unlock()
	a.logf("DexaFix bridge %s on %s/%s, Bluetooth: %s, verbose log", a.o.Version, runtime.GOOS, runtime.GOARCH, strings.Join(a.o.Backends, ", "))
	a.start()
}

// start is Start with life held.
func (a *App) start() {
	pairing, err := bridgeclient.Load(a.o.StateDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return
	case err != nil:
		a.fail(err)
		return
	}
	a.logf("Resuming the stored pairing with %s", pairing.Server)
	if err := a.connect(pairing); err != nil {
		a.fail(err)
	}
}

// Pair trades a pasted invitation for a pairing, stores it and connects. It returns at once.
func (a *App) Pair(text string) {
	a.mu.Lock()
	if a.pairing || a.client != nil || a.closing {
		a.mu.Unlock()
		return
	}
	a.pairing, a.notice = true, ""
	a.mu.Unlock()
	a.o.Changed()
	go func() {
		err := a.exchange(text)
		a.mu.Lock()
		a.pairing = false
		a.mu.Unlock()
		if err != nil {
			a.fail(err)
		}
		a.o.Changed()
	}()
}

func (a *App) exchange(text string) error {
	invitation, err := bridgeclient.ParseInvitation([]byte(text))
	if err != nil {
		return err
	}
	pairing, err := bridgeclient.Exchange(context.Background(), a.o.HTTP, invitation, a.userAgent())
	if err != nil {
		return err
	}
	// Show the secret as early as possible, right after the exchange hands it over.
	a.logf("Paired with %s, credential %q", pairing.Server, pairing.Credential)
	if err := bridgeclient.Save(a.o.StateDir, pairing); err != nil {
		return fmt.Errorf("Could not store the pairing: %w", err)
	}
	a.life.Lock()
	defer a.life.Unlock()
	return a.connect(pairing)
}

var errRunning = errors.New("The bridge already runs")

// connect runs the bridge of a pairing until it is stopped or refused. It refuses while there is a
// client. life is held.
func (a *App) connect(pairing bridgeclient.Pairing) error {
	a.mu.Lock()
	running := a.client != nil
	a.mu.Unlock()
	if running {
		return errRunning
	}
	client, err := bridgeclient.New(bridgeclient.Options{
		Agent:   bridgeagent.Config{StateDir: a.o.StateDir, Backend: a.o.Backend, Version: a.o.Version, Backends: a.o.Backends, Inspect: a.o.inspect, KeepAwake: a.o.KeepAwake},
		Pairing: pairing, UserAgent: a.userAgent(), HTTP: a.o.HTTP, Timings: a.o.Timings,
		Logf: a.logf, Changed: a.o.Changed,
	})
	if err != nil {
		return err
	}
	done := make(chan struct{})
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return nil
	}
	a.client, a.done = client, done
	go func() {
		defer close(done)
		if err := client.Run(context.Background()); err != nil {
			a.say(err.Error())
		}
		a.o.Changed()
	}()
	return nil
}

// stop ends the running bridge and waits for it, which disconnects the scale. It returns false,
// and stops nothing, during a firmware update. life is held.
func (a *App) stop() bool {
	a.mu.Lock()
	client, done := a.client, a.done
	a.mu.Unlock()
	if client == nil {
		return true
	}
	if !client.Stop() {
		return false
	}
	<-done
	a.mu.Lock()
	a.client, a.done = nil, nil
	a.mu.Unlock()
	return true
}

// The messages for what is refused during a firmware update.
const (
	closeRefused  = "The window stays open: a firmware update is running and cannot be cancelled. Closing now could leave the scale unusable."
	forgetRefused = "Not now: a firmware update is running and cannot be cancelled. Wait until it is finished."
	forgotten     = "The pairing was removed from this computer, but the server still accepts it. " +
		"Also choose End the pairing on the scale's set-up page in DexaFix."
)

// Forget stops the bridge and removes the stored pairing. It waits for the bridge to stop.
func (a *App) Forget() {
	a.life.Lock()
	defer a.life.Unlock()
	if !a.stop() {
		a.say(forgetRefused)
		return
	}
	if err := bridgeclient.Forget(a.o.StateDir); err != nil {
		a.fail(fmt.Errorf("Could not remove the stored pairing: %w", err))
		return
	}
	a.logf("The pairing was removed from this computer")
	a.say(forgotten)
}

// Reconnect starts the stored pairing again after the server refused it.
func (a *App) Reconnect() {
	a.life.Lock()
	defer a.life.Unlock()
	if a.stop() {
		a.say("")
		a.start()
	}
}

// Close asks whether the window may close. During a firmware update it may not, and View says why.
func (a *App) Close() bool {
	if a.flashing() {
		a.say(closeRefused)
		return false
	}
	return true
}

// Shutdown ends the program's work: it waits for a firmware update that started meanwhile, and
// disconnects the scale.
func (a *App) Shutdown() {
	a.mu.Lock()
	a.closing = true
	a.mu.Unlock()
	stop := func() bool {
		a.life.Lock()
		defer a.life.Unlock()
		return a.stop()
	}
	for !stop() {
		time.Sleep(100 * time.Millisecond)
	}
}

func (a *App) flashing() bool {
	a.mu.Lock()
	client := a.client
	a.mu.Unlock()
	return client != nil && client.State().Flashing
}

// Phase is what the window is for at the moment.
type Phase int

// The phases.
const (
	PhaseInvite  Phase = iota // not paired: an invitation is asked for
	PhasePairing              // the invitation is being exchanged
	PhasePaired               // the bridge runs, or stopped after a refusal
)

// View is all a window shows. Every text is plain text without control characters.
type View struct {
	Phase      Phase
	Server     string
	Connection string // the link to the server
	Stopped    bool   // the server refused: the bridge does not try again by itself
	Scale      string
	Operation  string  // what runs or ran last, "" without one
	Progress   float32 // 0 to 1; negative: no bar
	Flashing   bool
	Notice     string // an error or a refusal
	Log        []string
}

// operations are the commands of the server in plain words.
var operations = map[string]string{
	"device.scan.start":         "Searching for scales",
	"device.connect":            "Connecting to the scale",
	"device.disconnect":         "Disconnecting the scale",
	"device.probe":              "Identifying the scale",
	"device.complete_setup":     "Completing the set-up",
	"device.reveal_secret":      "Reading the scale's secret",
	"device.enroll":             "Reading the enrolment record",
	"device.read_configuration": "Reading the scale's settings",
	"device.set_server":         "Setting the scale's server address",
	"device.connect_wifi":       "Connecting the scale to Wi-Fi",
	"device.set_time":           "Setting the scale's clock",
	"firmware.generate":         "Preparing firmware",
	"firmware.inspect":          "Checking the firmware",
	"firmware.install":          "Updating the firmware",
	"artifact.begin":            "Receiving firmware from the server",
	"artifact.chunk":            "Receiving firmware from the server",
	"artifact.finish":           "Receiving firmware from the server",
	"artifact.discard":          "Removing a received firmware",
	"artifact.read":             "Sending a file to the server",
	"sleep.scan.start":          "Searching for Sleep mats",
	"sleep.connect":             "Connecting to the Sleep mat",
	"sleep.disconnect":          "Disconnecting the Sleep mat",
	"sleep.probe":               "Identifying the Sleep mat",
	"sleep.artifact.begin":      "Receiving firmware from the server",
	"sleep.install":             "Updating the Sleep mat's firmware",
	"sleep.wifi.scan":           "Searching for Wi-Fi networks",
	"sleep.wifi.join":           "Connecting the Sleep mat to Wi-Fi",
	"sleep.set_server":          "Setting the Sleep mat's server address",
	"sleep.change.probe":        "Identifying the registered Sleep mat",
	"sleep.sign_in":             "Signing in to the Sleep mat",
	"sleep.set_account":         "Setting the Sleep mat's account",
	"sleep.complete":            "Completing the set-up",
	"sleep.enroll":              "Reading the enrolment record",
}

// View returns what the bridge is doing.
func (a *App) View() View {
	a.mu.Lock()
	client, done := a.client, a.done
	v := View{Phase: PhaseInvite, Progress: -1, Notice: a.notice, Log: slices.Clone(a.log)}
	if a.pairing {
		v.Phase = PhasePairing
	}
	a.mu.Unlock()
	if client == nil {
		return v
	}
	s := client.State()
	v.Phase, v.Server, v.Flashing = PhasePaired, clean(s.Server, 200), s.Flashing
	select {
	case <-done:
		v.Stopped, v.Connection = true, "Stopped"
	default:
		v.Connection = "Connecting to the server…"
		if s.Connected {
			v.Connection = "Connected to the server"
		}
	}
	v.Scale = scaleText(s.Bridge)
	if op := s.Bridge.ActiveOperation; op != nil {
		v.Operation, v.Progress = operationText(*op)
	}
	return v
}

func scaleText(s bridgeagent.Snapshot) string {
	if s.State != "connected" {
		switch n := len(s.Candidates); n {
		case 0:
			return "No scale connected"
		case 1:
			return "No scale connected (1 found)"
		default:
			return fmt.Sprintf("No scale connected (%d found)", n)
		}
	}
	if s.Mat != nil {
		return fmt.Sprintf("Connected: Sleep mat (WSM02), firmware %d", s.Mat.FirmwareVersion)
	}
	if s.Device == nil {
		return "Scale connected, not identified yet"
	}
	return clean(fmt.Sprintf("Connected: %s (%s), firmware %d, secret %s", s.Device.Name, s.Device.Model, s.Device.FirmwareVersion, s.Device.Secret), 200)
}

func operationText(op bridgeagent.Operation) (string, float32) {
	name, ok := operations[op.Name]
	if !ok {
		name = clean(op.Name, 60)
	}
	switch op.State {
	case bridgeagent.StateComplete:
		return name + ": done", -1
	case bridgeagent.StateCancelled:
		return name + ": cancelled", -1
	case bridgeagent.StateFailed:
		if op.Error != nil {
			return clean(name+": failed. "+op.Error.Message, 300), -1
		}
		return name + ": failed", -1
	}
	if op.BytesDone == nil || op.BytesTotal == nil || *op.BytesTotal <= 0 {
		return name + "…", -1
	}
	part := float32(*op.BytesDone) / float32(*op.BytesTotal)
	part = min(1, max(0, part))
	return fmt.Sprintf("%s… %d%%", name, int(100*part)), part
}

// clean makes text from a scale or a server fit to show: one line, at most n characters, without
// control or direction-changing characters.
func clean(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n]) + "…"
	}
	return s
}
