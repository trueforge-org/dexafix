package bridgesim

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
)

type command struct {
	Protocol             string         `json:"protocol"`
	Version              int            `json:"version"`
	Kind                 string         `json:"kind"`
	ID                   string         `json:"id"`
	OperationID          string         `json:"operationId"`
	Name                 string         `json:"name"`
	Parameters           map[string]any `json:"parameters"`
	DeviceID             *string        `json:"deviceId"`
	ConnectionGeneration *int           `json:"connectionGeneration"`
	ReplyTo              string         `json:"replyTo"`
}

// Commands are the names the simulator answers: every command of the yow.bridge contract.
var Commands = []string{
	"artifact.begin", "artifact.chunk", "artifact.discard", "artifact.finish", "artifact.read", "bridge.describe",
	"device.complete_setup", "device.connect", "device.connect_wifi", "device.disconnect", "device.enroll", "device.probe",
	"device.read_configuration", "device.reveal_secret", "device.scan.start", "device.scan.stop", "device.set_server",
	"device.set_time", "firmware.generate", "firmware.inspect", "firmware.install", "operation.cancel", "operation.get",
}

var idRE = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

// event builds an event of a command with one member.
func event(kind string, c command, member string, value any) map[string]any {
	e := envelope(kind)
	e["id"], e["operationId"], e["name"] = c.ID, c.OperationID, c.Name
	if c.DeviceID != nil {
		e["deviceId"] = *c.DeviceID
	}
	if c.ConnectionGeneration != nil {
		e["connectionGeneration"] = *c.ConnectionGeneration
	}
	if c.ReplyTo != "" {
		e["replyTo"] = c.ReplyTo
	}
	e[member] = value
	return e
}

type opError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

func failure(message string) opError { return opError{"OPERATION_FAILED", message, false} }

// emit sends an event on the current socket, whichever it is by now.
func (b *Bridge) emit(e map[string]any) {
	b.mu.Lock()
	s := b.socket
	b.dev.sequence++
	e["sequence"] = b.dev.sequence
	b.mu.Unlock()
	s.send(e)
}

func (b *Bridge) reject(c command, message string) {
	b.emit(event("error", c, "error", failure(message)))
}

func (b *Bridge) fault(name string) (Fault, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	q := b.faults[name]
	if len(q) == 0 {
		return Fault{}, false
	}
	b.faults[name] = q[1:]
	return q[0], true
}

// operation is the one operation that may run at a time.
type operation struct {
	c            command
	cancel, done func()
	stop         chan struct{} // closed to end a scan
	finished     chan struct{}
}

// knows reports whether the bridge has a command: the sleep commands only with a mat.
func (b *Bridge) knows(name string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return contains(Commands, name) || b.dev.mat != nil && contains(SleepCommands, name)
}

// accept handles one command as Application.accept of application.py does.
func (s *Socket) accept(c command) {
	b := s.b
	var release <-chan struct{}
	if f, ok := b.fault(c.Name); ok {
		switch f.Kind {
		case Drop:
			s.Close()
			return
		case Silent:
			b.mu.Lock()
			s.silent = true
			b.mu.Unlock()
			return
		case Fail:
			b.reject(c, "injected failure")
			return
		case FailRetryable:
			b.emit(event("error", c, "error", opError{"TIMEOUT", "Scale response timed out; reconnect and probe before retrying", true}))
			return
		case Oversize:
			s.send(event("progress", c, "progress", map[string]any{"stage": strings.Repeat("x", maxMessage)}))
		case Malformed:
			s.write([]byte(`{"protocol":`))
		case UnknownKind:
			s.send(envelope("gossip"))
		case Slow:
			release = f.Release
		}
	}
	switch {
	case c.Protocol != "yow.bridge" || c.Version != 1 || c.Kind != "command":
		b.reject(c, "Unsupported bridge protocol")
		return
	case !b.knows(c.Name) || c.Parameters == nil:
		b.reject(c, "Unknown command or invalid parameters")
		return
	case !idRE.MatchString(c.ID) || !idRE.MatchString(c.OperationID):
		b.reject(c, "Invalid id")
		return
	}
	b.log("command %s", c.Name)
	encoded, _ := json.Marshal(c)
	fingerprint := sha256.Sum256(encoded)
	b.mu.Lock()
	prior, seen := b.dev.history[c.ID]
	b.mu.Unlock()
	if seen {
		if prior.fingerprint != string(fingerprint[:]) {
			b.reject(c, "Command ID was reused with different parameters")
			return
		}
		b.emit(cloneEvent(prior.event))
		return
	}
	switch c.Name {
	case "bridge.describe", "operation.get", "operation.cancel", "device.scan.stop", "sleep.scan.stop":
		b.mu.Lock()
		result, err := b.dev.instant(c)
		b.mu.Unlock()
		if err != nil {
			b.reject(c, err.Error())
			return
		}
		b.emit(event("result", c, "result", result))
		return
	}
	b.mu.Lock()
	running := b.dev.running
	scans := map[string]string{"device.connect": "device.scan.start", "sleep.connect": "sleep.scan.start"}
	connect := running != nil && running.c.Name == scans[c.Name] && c.DeviceID != nil && b.dev.candidate(*c.DeviceID) != nil
	b.mu.Unlock()
	if connect {
		// Discovery owns the radio: stop it and wait before connecting.
		running.done()
		<-running.finished
	}
	b.mu.Lock()
	if b.dev.running != nil {
		b.mu.Unlock()
		b.reject(c, "DEVICE_BUSY: another operation is in progress")
		return
	}
	if err := b.dev.freshFor(c); err != nil {
		b.mu.Unlock()
		b.reject(c, err.Error())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	op := &operation{c: c, cancel: cancel, stop: make(chan struct{}), finished: make(chan struct{})}
	op.done = sync.OnceFunc(func() { close(op.stop) })
	b.dev.running = op
	b.dev.active = map[string]any{"operationId": c.OperationID, "name": c.Name, "state": "running", "stage": "accepted"}
	accepted := event("accepted", c, "progress", b.dev.active)
	b.dev.history[c.ID] = outcome{string(fingerprint[:]), accepted}
	b.mu.Unlock()
	b.emit(cloneEvent(accepted))
	if release == nil {
		b.run(ctx, op, nil, string(fingerprint[:]))
		return
	}
	go b.run(ctx, op, release, string(fingerprint[:]))
}

// run executes an operation and reports how it ended.
func (b *Bridge) run(ctx context.Context, op *operation, release <-chan struct{}, fingerprint string) {
	defer close(op.finished)
	defer op.cancel()
	result, err := b.execute(ctx, op, release)
	b.mu.Lock()
	c := op.c
	b.dev.active = map[string]any{"operationId": c.OperationID, "name": c.Name}
	var last map[string]any
	switch {
	case errors.Is(err, context.Canceled):
		b.dev.active["state"] = "cancelled"
		last = event("error", c, "error", opError{"CANCELLED", "Operation cancelled before OTA START", true})
	case err != nil:
		b.dev.active["state"], b.dev.active["error"] = "failed", failure(err.Error())
		last = event("error", c, "error", failure(err.Error()))
	default:
		b.dev.active["state"] = "complete"
		if c.Name == "device.enroll" || c.Name == "sleep.enroll" || c.Name == "device.reveal_secret" || c.Name == "artifact.read" {
			b.dev.active["result"] = map[string]any{"available": true}
		} else {
			b.dev.active["result"] = result
		}
		last = event("result", c, "result", result)
	}
	b.dev.history[c.ID] = outcome{fingerprint, last}
	b.dev.running = nil
	snapshot := envelope("snapshot")
	snapshot["snapshot"] = b.dev.snapshot()
	b.mu.Unlock()
	b.emit(cloneEvent(last))
	b.emit(snapshot)
}

func cloneEvent(e map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range e {
		out[k] = v
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// hold waits for a Slow fault: until released, stopped (a scan) or cancelled.
func hold(ctx context.Context, release <-chan struct{}, stop <-chan struct{}) error {
	if release == nil {
		return nil
	}
	select {
	case <-release:
	case <-stop:
	case <-ctx.Done():
	}
	return ctx.Err()
}

func (b *Bridge) execute(ctx context.Context, op *operation, release <-chan struct{}) (any, error) {
	c := op.c
	switch c.Name {
	case "device.scan.start", "sleep.scan.start":
		b.mu.Lock()
		scan := b.dev.scan
		if c.Name == "sleep.scan.start" {
			scan = b.dev.matScan
		}
		found, err := scan(c.Parameters)
		b.mu.Unlock()
		if err != nil {
			return nil, err
		}
		for _, candidate := range found {
			b.emit(event("candidate", c, "candidate", candidate))
		}
		if err := hold(ctx, release, op.stop); err != nil {
			return nil, err
		}
		return map[string]any{"candidates": found, "stopped": true}, nil
	case "firmware.install":
		return b.install(ctx, op, release)
	}
	if err := hold(ctx, release, nil); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now
	if b.Scale.Clock != nil {
		now = b.Scale.Clock
	}
	return b.dev.execute(c, b.Scale, now())
}

func (b *Bridge) progress(c command, stage string, done, total int) {
	b.mu.Lock()
	b.dev.active = map[string]any{"operationId": c.OperationID, "name": c.Name, "state": "running", "stage": stage, "bytesDone": done, "bytesTotal": total}
	e := event("progress", c, "progress", b.dev.active)
	b.mu.Unlock()
	b.emit(e)
}

func (b *Bridge) install(ctx context.Context, op *operation, release <-chan struct{}) (any, error) {
	c := op.c
	b.mu.Lock()
	size, err := b.dev.checkInstall(c.Parameters)
	b.dev.otaStarted = err == nil
	b.mu.Unlock()
	if err != nil {
		return nil, err
	}
	b.progress(c, "starting", 0, size)
	// A transfer that started cannot be cancelled (operation.cancel refuses).
	_ = hold(ctx, release, nil)
	for i := 0; i <= 10; i++ {
		b.progress(c, "transferring", size*i/10, size)
	}
	b.progress(c, "transfer_complete", size, size)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dev.installed(b.Scale)
	return map[string]any{"transferred": true, "simulated": true, "runningFirmwareConfirmed": false,
		"nextAction": "Reconnect and Probe & Complete Connection"}, nil
}
