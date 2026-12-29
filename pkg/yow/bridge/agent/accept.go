package bridgeagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// The messages of YOW's bridge.
var (
	errProtocol      = errors.New("Unsupported bridge protocol")
	errCommand       = errors.New("Unknown command or invalid parameters")
	errReused        = errors.New("Command ID was reused with different parameters")
	errSelect        = errors.New("Select a device found by this scan")
	errStillScanning = errors.New("Scan is still stopping; try Connect again shortly")
	errBusy          = errors.New("DEVICE_BUSY: another operation is in progress")
	errStale         = errors.New("STALE_CONNECTION: reconnect and probe before continuing")
)

// command is a command as it came, with the members that decide what happens to it.
type command struct {
	raw                   map[string]json.RawMessage // every member, repeated in its events
	id, operationID, name string
	params                map[string]json.RawMessage
}

func text(raw json.RawMessage) (string, bool) {
	var s string
	ok := bytes.HasPrefix(raw, []byte(`"`)) && json.Unmarshal(raw, &s) == nil
	return s, ok
}

func number(raw json.RawMessage) (float64, bool) {
	var n float64
	ok := string(raw) != "null" && json.Unmarshal(raw, &n) == nil
	return n, ok
}

func object(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	ok := json.Unmarshal(raw, &m) == nil && m != nil
	return m, ok
}

// check is what YOW's bridge checks of an envelope. It does not check the parameters against the
// contract's schema: the server does.
func check(raw map[string]json.RawMessage) (command, error) {
	c := command{raw: raw}
	protocol, _ := text(raw["protocol"])
	version, _ := number(raw["version"])
	kind, _ := text(raw["kind"])
	if protocol != bridgeproto.Protocol || version != bridgeproto.Version || kind != bridgeproto.KindCommand {
		return c, errProtocol
	}
	var isObject bool
	c.name, _ = text(raw["name"])
	c.params, isObject = object(raw["parameters"])
	if !bridgeproto.IsCommand(c.name) || !isObject {
		return c, errCommand
	}
	// The sleep commands are ours: their schema is checked here too.
	if bridgeproto.IsSleepCommand(c.name) && bridgeproto.ValidateParameters(c.name, raw["parameters"]) != nil {
		return c, errCommand
	}
	for _, key := range []string{"id", "operationId"} {
		v, ok := text(raw[key])
		if !ok || !bridgeproto.ValidID(v) {
			return c, errors.New("Invalid " + key)
		}
		if key == "id" {
			c.id = v
		} else {
			c.operationID = v
		}
	}
	return c, nil
}

// fingerprint identifies the whole command, whatever the order of its members.
func fingerprint(raw map[string]json.RawMessage) string {
	data, _ := json.Marshal(raw) // raw messages that were just decoded
	var v any
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	_ = d.Decode(&v)
	canonical, _ := json.Marshal(v) // sorted members
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// Accept takes one command. Every answer, a refusal too, is an event.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.accept
func (a *Agent) Accept(ctx context.Context, raw map[string]json.RawMessage) {
	a.accepting.Lock()
	defer a.accepting.Unlock()
	defer a.cfg.OnChange()
	after, err := a.accept(ctx, raw)
	if err != nil {
		a.cfg.Logf("A command of the server was refused: %v", err)
		a.mu.Lock()
		a.emit(bridgeproto.KindError, raw, map[string]any{"error": scale.Describe(err)})
		a.mu.Unlock()
	}
	if after != nil {
		after()
	}
}

// accept returns what is to be done after the answer is out.
func (a *Agent) accept(ctx context.Context, raw map[string]json.RawMessage) (func(), error) {
	c, err := check(raw)
	if err != nil {
		return nil, err
	}
	print := fingerprint(raw)
	a.mu.Lock()
	if i := slices.IndexFunc(a.history, func(e *entry) bool { return e.id == c.id }); i >= 0 {
		defer a.mu.Unlock()
		prior := a.history[i]
		if prior.fingerprint != print {
			return nil, errReused
		}
		a.emit(prior.kind, raw, prior.members)
		return nil, nil
	}
	a.mu.Unlock()
	switch c.name {
	case bridgeproto.CmdDescribe, bridgeproto.CmdOperationGet, bridgeproto.CmdOperationCancel, bridgeproto.CmdScanStop,
		bridgeproto.CmdSleepScanStop:
		return a.immediate(c)
	}
	if err := a.stopScanFor(ctx, c); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.task != nil {
		return nil, errBusy
	}
	if err := a.usable(c); err != nil {
		return nil, err
	}
	a.active = &Operation{OperationID: c.operationID, Name: c.name, State: StateRunning, Stage: "accepted"}
	members := map[string]any{"progress": a.active}
	event := a.emit(bridgeproto.KindAccepted, raw, members)
	a.history = append(a.history, &entry{id: c.id, fingerprint: print, operationID: c.operationID,
		kind: bridgeproto.KindAccepted, members: members, event: event})
	// The command runs on when the connection that brought it ends.
	opCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	if _, scan := scanOf[c.name]; scan {
		a.scanCtx, a.stopScan = context.WithCancel(opCtx)
	}
	t := &task{cancel: cancel, done: make(chan struct{})}
	a.task, a.opCtx = t, opCtx
	return func() { go a.run(opCtx, t, c) }, nil
}

// scanOf are the scan commands, by the command that connects to what they find.
var (
	scanFor = map[string]string{bridgeproto.CmdConnect: bridgeproto.CmdScanStart, bridgeproto.CmdSleepConnect: bridgeproto.CmdSleepScanStart}
	scanOf  = map[string]bool{bridgeproto.CmdScanStart: true, bridgeproto.CmdSleepScanStart: true}
)

// usable refuses a command for the other kind of device, or for a connection that is gone. a.mu is
// held.
func (a *Agent) usable(c command) error {
	var needsLink bool
	switch {
	case bridgeproto.IsSleepCommand(c.name):
		needsLink = c.name != bridgeproto.CmdSleepScanStart && c.name != bridgeproto.CmdSleepConnect &&
			c.name != bridgeproto.CmdSleepArtifactBegin
		if needsLink && a.connected && a.mat == nil {
			return errNotMat
		}
	case strings.HasPrefix(c.name, "device.") || c.name == bridgeproto.CmdFirmwareInstall:
		needsLink = c.name != bridgeproto.CmdScanStart && c.name != bridgeproto.CmdConnect
		if needsLink && a.connected && a.mat != nil {
			return errIsMat
		}
	}
	if needsLink && !a.current(c) {
		return errStale
	}
	return nil
}

// current reports whether the command is for the scale that is connected now. a.mu is held.
func (a *Agent) current(c command) bool {
	id, ok := text(c.raw["deviceId"])
	generation, isNumber := number(c.raw["connectionGeneration"])
	return a.connected && ok && a.deviceID != nil && id == *a.deviceID && isNumber && generation == float64(a.generation)
}

// stopScanFor ends a running scan for a connect to a device it found: the radio is the scan's until
// its backend has stopped.
func (a *Agent) stopScanFor(ctx context.Context, c command) error {
	a.mu.Lock()
	t := a.task
	scan, connects := scanFor[c.name]
	if !connects || t == nil || a.active.Name != scan {
		a.mu.Unlock()
		return nil
	}
	_, found := a.candidate(c)
	if a.connected || !found {
		a.mu.Unlock()
		return errSelect
	}
	a.stopScan()
	a.mu.Unlock()
	select {
	case <-t.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(a.cfg.ScanStopWait):
		return errStillScanning
	}
}

// candidate is the device of the scan that the command names. a.mu is held.
func (a *Agent) candidate(c command) (scale.Candidate, bool) {
	id, ok := text(c.raw["deviceId"])
	i := slices.IndexFunc(a.candidates, func(x scale.Candidate) bool { return ok && x.DeviceID == id })
	if i < 0 {
		return scale.Candidate{}, false
	}
	return a.candidates[i], true
}
