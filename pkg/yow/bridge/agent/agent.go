// Package bridgeagent is the Go translation of YourOwnWeigh's bridge application
// (bridge/src/yow_bridge/application.py): the commands of the bridge contract on one scale, one
// operation at a time, with its events, on top of pkg/yow/bridge/scale. It opens no socket; a client
// gives it commands with Accept and takes its events with Next.
//
// It differs from YOW on purpose: it never builds firmware (the server does, and sends the image
// with artifact.begin, artifact.chunk and artifact.finish), and it also sets up a Withings Sleep mat
// with commands of its own (sleep.go), on top of pkg/yow/bridge/sleep.
package bridgeagent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
)

// ContractVersion is the version of YOW's bridge that is translated here, the default helperVersion.
const ContractVersion = "0.6.0"

// The limits of YOW's bridge.
const (
	maxQueue     = 256
	maxHistory   = 200
	maxArtifacts = 4
)

// maxCandidates bounds the scales a scan keeps, the strongest signals: the list is sent to the
// server, which reads a message of limited size, and anyone near can advertise as a scale. YOW has
// no bound.
const maxCandidates = 50

// Config makes an Agent. StateDir and Backend are required.
type Config struct {
	// StateDir holds the journal of the last firmware transfer.
	StateDir string
	// Backend returns the backend for a new scan of a model (YOW's key).
	Backend func(model string) scale.Backend

	Version      string   // helperVersion; "": ContractVersion
	OS           string   // the os of the snapshot; "": this system, named as Python does
	Backends     []string // nil: what YOW names for this system
	ScaleTimings *scale.Timings
	MatTimings   *sleep.Timings
	// The check of a Sleep mat after its set-up restarted it: how long it may take, and the pause
	// before each attempt to reconnect. 0: one minute and 5 s.
	MatRestartWait, MatRestartPause time.Duration

	Logf     func(format string, args ...any) // nil: silent; never given a secret
	OnChange func()                           // called after events were added; may be nil

	Now          func() time.Time // nil: time.Now
	ScanStopWait time.Duration    // for a scan to end when connect arrives; 0: 5 s
	CloseWait    time.Duration    // for the callback of a disconnect; 0: 1 s
	// Inspect checks a firmware image for a model; nil: patch.Inspect (YOW's recipes).
	Inspect func(image []byte, model string) (patch.Report, error)
	// KeepAwake, which may be nil, keeps the computer from sleeping or shutting down while a firmware
	// image is transferred; release is called afterwards. An error is logged and the transfer goes on.
	KeepAwake func() (release func(), err error)
}

// Operation is the state of a long command, the "progress" of an event.
type Operation struct {
	OperationID string           `json:"operationId"`
	Name        string           `json:"name"`
	State       string           `json:"state"`
	Stage       string           `json:"stage,omitempty"`
	BytesDone   *int             `json:"bytesDone,omitempty"`
	BytesTotal  *int             `json:"bytesTotal,omitempty"`
	Result      json.RawMessage  `json:"result,omitempty"`
	Error       *scale.ErrorInfo `json:"error,omitempty"`
}

// The states of an Operation.
const (
	StateRunning   = "running"
	StateComplete  = "complete"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
)

// Snapshot is what the bridge says about itself. It holds no secret.
type Snapshot struct {
	HelperVersion        string            `json:"helperVersion"`
	OS                   string            `json:"os"`
	Simulated            bool              `json:"simulated"`
	Models               []string          `json:"models"`
	Backends             []string          `json:"backends"`
	DeviceID             *string           `json:"deviceId"`
	ConnectionGeneration int64             `json:"connectionGeneration"`
	State                string            `json:"state"`
	Device               *scale.Identity   `json:"device"`
	Candidates           []scale.Candidate `json:"candidates"`
	ActiveOperation      *Operation        `json:"activeOperation"`
	Artifacts            []Artifact        `json:"artifacts"`
	// Sleep says that the bridge has the sleep commands; Mat is the probed Sleep mat.
	Sleep bridgeproto.SleepCapability `json:"sleep"`
	Mat   *sleep.Identity             `json:"mat"`
}

type task struct {
	cancel context.CancelFunc
	done   chan struct{}
}

type entry struct {
	id, fingerprint, operationID, kind string
	members                            map[string]any // result, error or progress
	event                              []byte
}

// Agent runs the commands of one bridge. It is safe for concurrent use.
type Agent struct {
	cfg Config

	accepting sync.Mutex // one command at a time

	mu       sync.Mutex
	sequence int64
	queue    [][]byte
	taken    int // events taken with Next and not yet reported Sent
	ready    chan struct{}

	backend    scale.Backend
	session    *scale.Session // of a scale; nil with a mat
	mat        *mat           // nil with a scale
	sleepScan  bool           // the candidates are those of a sleep scan
	deviceID   *string
	generation int64
	connected  bool
	candidates []scale.Candidate
	stopScan   context.CancelFunc
	scanCtx    context.Context
	opCtx      context.Context // of the running operation
	closed     chan struct{}   // closed when the link of session is lost

	task    *task // the running one, or nil
	active  *Operation
	history []*entry // in the order of their commands

	artifacts []stored
	upload    *upload

	lastProgress, lastProgressLog time.Time
}

// New makes an Agent and warns when the last firmware transfer did not finish.
func New(cfg Config) (*Agent, error) {
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return nil, err
	}
	if cfg.Version == "" {
		cfg.Version = ContractVersion
	}
	if cfg.OS == "" {
		cfg.OS = systemName(runtime.GOOS)
	}
	if cfg.Backends == nil {
		cfg.Backends = systemBackends(cfg.OS)
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	if cfg.OnChange == nil {
		cfg.OnChange = func() {}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.ScanStopWait == 0 {
		cfg.ScanStopWait = 5 * time.Second
	}
	if cfg.CloseWait == 0 {
		cfg.CloseWait = time.Second
	}
	if cfg.MatRestartWait == 0 {
		cfg.MatRestartWait = matRestartWait
	}
	if cfg.MatRestartPause == 0 {
		cfg.MatRestartPause = matRestartPause
	}
	if cfg.Inspect == nil {
		cfg.Inspect = patch.Inspect
	}
	a := &Agent{cfg: cfg, ready: make(chan struct{}, 1)}
	a.checkJournal()
	return a, nil
}

func systemName(goos string) string {
	switch goos {
	case "linux":
		return "Linux"
	case "darwin":
		return "Darwin"
	case "windows":
		return "Windows"
	}
	return goos
}

// yow:mirror bridge/src/yow_bridge/application.py#Application.snapshot
func systemBackends(os string) []string {
	switch os {
	case "Darwin":
		return []string{"CoreBluetooth", "IOBluetooth"}
	case "Linux":
		return []string{"BlueZ GATT", "BlueZ RFCOMM"}
	}
	return []string{}
}

func (a *Agent) journalPath() string { return filepath.Join(a.cfg.StateDir, "last-ota.json") }

// yow:mirror bridge/src/yow_bridge/application.py#Application.__init__
func (a *Agent) checkJournal() {
	data, err := os.ReadFile(a.journalPath())
	if os.IsNotExist(err) {
		return
	}
	var record struct {
		State string `json:"state"`
	}
	if err != nil || json.Unmarshal(data, &record) != nil {
		a.cfg.Logf("Could not read the previous firmware-operation journal")
		return
	}
	if slices.Contains([]string{"prepared", StateRunning, StateFailed}, record.State) {
		a.cfg.Logf("The previous firmware operation did not finish with a confirmed transfer. " +
			"Reconnect and probe the scale before another update; no transfer will be resumed.")
	}
}

// journal records the state of a firmware transfer.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.journal
func (a *Agent) journal(record any) error {
	data, _ := json.MarshalIndent(record, "", "  ") // strings, numbers and raw JSON
	return WriteFile(a.journalPath(), data)
}

// emit adds an event and returns it. a.mu is held.
func (a *Agent) emit(kind string, command map[string]json.RawMessage, members map[string]any) []byte {
	a.sequence++
	all := map[string]any{"sequence": a.sequence}
	for k, v := range members {
		all[k] = v
	}
	event := bridgeproto.BridgeMessage(kind, command, all)
	// Old status updates are expendable; outcomes can be asked again with operation.get.
	if len(a.queue) >= maxQueue {
		a.queue = a.queue[1:]
	}
	a.queue = append(a.queue, event)
	select {
	case a.ready <- struct{}{}:
	default:
	}
	return event
}

// Next takes the oldest event, waiting until there is one or ctx ends.
func (a *Agent) Next(ctx context.Context) ([]byte, error) {
	for {
		a.mu.Lock()
		if len(a.queue) > 0 {
			event := a.queue[0]
			a.queue = a.queue[1:]
			a.taken++
			a.mu.Unlock()
			return event, nil
		}
		a.mu.Unlock()
		select {
		case <-a.ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Sent reports that an event taken with Next went out.
func (a *Agent) Sent() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.taken--
}

// Unsent is how many events wait to be taken or to be reported Sent.
func (a *Agent) Unsent() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.queue) + a.taken
}

// Drain drops the events that wait, as before the snapshot of a new connection.
func (a *Agent) Drain() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.queue, a.taken = nil, 0
}

// Snapshot describes the bridge and its scale.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.snapshot
func (a *Agent) Snapshot() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.snapshot()
}

func (a *Agent) snapshot() Snapshot {
	s := Snapshot{
		HelperVersion: a.cfg.Version, OS: a.cfg.OS, Models: scale.Models(), Backends: a.cfg.Backends,
		DeviceID: a.deviceID, ConnectionGeneration: a.generation, State: "disconnected",
		Candidates: append([]scale.Candidate{}, a.candidates...), ActiveOperation: a.active, Artifacts: []Artifact{},
		Sleep: bridgeproto.SleepCapability{Version: bridgeproto.SleepVersion, Change: true},
	}
	if a.connected {
		s.State = "connected"
		if a.session != nil {
			if id, err := a.session.Identity(); err == nil {
				s.Device = &id
			}
		}
		if a.mat != nil {
			if id, err := a.mat.Identity(); err == nil {
				s.Mat = &id
			}
		}
	}
	for _, x := range a.artifacts {
		s.Artifacts = append(s.Artifacts, x.meta)
	}
	return s
}

func (a *Agent) emitSnapshot() {
	a.emit(bridgeproto.KindSnapshot, nil, map[string]any{"snapshot": a.snapshot()})
}

// flashing reports a firmware transfer whose START may have been sent. a.mu is held.
func (a *Agent) flashing() bool {
	return a.task != nil && a.otaStarted(a.active.Name)
}

// otaStarted reports an install command whose START may have been sent. a.mu is held.
func (a *Agent) otaStarted(name string) bool {
	switch name {
	case bridgeproto.CmdFirmwareInstall:
		return a.session != nil && a.session.OTAStarted()
	case bridgeproto.CmdSleepInstall:
		return a.mat != nil && a.mat.OTAStarted()
	}
	return false
}

// Flashing reports a firmware transfer that must not be interrupted: the program may not stop.
func (a *Agent) Flashing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.flashing()
}

// WaitFlash returns when no such transfer runs.
func (a *Agent) WaitFlash() {
	a.mu.Lock()
	for a.flashing() {
		done := a.task.done
		a.mu.Unlock()
		<-done
		a.mu.Lock()
	}
	a.mu.Unlock()
}

// Close ends the running operation (a firmware transfer whose START was sent is waited for) and
// disconnects the scale.
//
// yow:mirror bridge/src/yow_bridge/__main__.py#run
func (a *Agent) Close() {
	a.mu.Lock()
	t := a.task
	a.mu.Unlock()
	if t != nil {
		t.cancel()
		<-t.done
	}
	a.mu.Lock()
	session, m := a.session, a.mat
	a.mu.Unlock()
	closeOld(session, m)
}

// closeOld closes the link of a session, whichever there is.
func closeOld(session *scale.Session, m *mat) {
	if session != nil {
		_ = session.Close()
	}
	if m != nil {
		_ = m.Close()
	}
}
