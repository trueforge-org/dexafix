package bridgeagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

var (
	errUnknownOperation = errors.New("Unknown operation")
	errUnknownActive    = errors.New("Unknown active operation")
	errCannotCancel     = errors.New("CANNOT_CANCEL_AT_STAGE: OTA has already started")
	errScanConnected    = errors.New("Disconnect the current scale before scanning")
	errDuration         = errors.New("Scan duration must be 1–60 seconds")
	errModel            = errors.New("Unsupported model")
	errSelectFirst      = errors.New("Disconnect first, then select a device from this scan")
	errConfirmImport    = errors.New("Confirm device import first")
	errNoFirmware       = errors.New("This bridge does not build firmware: the DexaFix server provides it")
	errFirmwareModel    = errors.New("Unknown firmware model")
)

// immediate runs a command that does not wait for the one that runs. a.mu is not held.
func (a *Agent) immediate(c command) (func(), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var result any
	var after func()
	switch c.name {
	case bridgeproto.CmdDescribe:
		result = a.snapshot()
	case bridgeproto.CmdOperationGet:
		id, ok := text(c.params["operationId"])
		i := slices.IndexFunc(a.history, func(e *entry) bool { return ok && e.operationID == id })
		if i < 0 {
			return nil, errUnknownOperation
		}
		result = json.RawMessage(a.history[i].event)
	default: // operation.cancel and device.scan.stop
		if a.flashing() {
			return nil, errCannotCancel
		}
		if c.name == bridgeproto.CmdScanStop || c.name == bridgeproto.CmdSleepScanStop {
			if a.stopScan != nil {
				after = a.stopScan
			}
		} else if a.task != nil {
			if id, ok := text(c.params["operationId"]); !ok || id != a.active.OperationID {
				return nil, errUnknownActive
			}
			after = a.task.cancel
		}
		result = map[string]bool{"stopped": true}
	}
	a.emit(bridgeproto.KindResult, c.raw, map[string]any{"result": result})
	// Stopping follows the answer, so that the end of the stopped command comes after it.
	return after, nil
}

// param is a text parameter the command cannot do without.
func (c command) param(name string) (string, error) {
	v, ok := text(c.params[name])
	if !ok {
		return "", fmt.Errorf("'%s'", name)
	}
	return v, nil
}

// integer is a parameter that must be a whole number; missing is the value of an absent one.
func (c command) integer(name string, missing int64) (int64, bool) {
	v, has := c.params[name]
	if !has {
		return missing, true
	}
	var n int64
	ok := string(v) != "null" && json.Unmarshal(v, &n) == nil
	return n, ok
}

func (a *Agent) scale() *scale.Session {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.session
}

// execute performs a long command.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.execute
func (a *Agent) execute(ctx context.Context, c command) (any, error) {
	if bridgeproto.IsSleepCommand(c.name) {
		return a.executeMat(ctx, c)
	}
	switch c.name {
	case bridgeproto.CmdScanStart:
		return a.scan(c, false)
	case bridgeproto.CmdConnect:
		return a.connect(ctx, c)
	case bridgeproto.CmdDisconnect:
		return a.disconnect()
	case bridgeproto.CmdProbe:
		return a.scale().Probe(ctx)
	case bridgeproto.CmdCompleteSetup:
		return a.scale().CompleteSetup(ctx)
	case bridgeproto.CmdRevealSecret:
		secret, err := a.scale().Secret()
		return map[string]string{"secret": secret}, err
	case bridgeproto.CmdEnroll:
		return a.enroll(ctx, c)
	case bridgeproto.CmdReadConfiguration:
		return a.readConfiguration(ctx)
	case bridgeproto.CmdSetServer:
		host, err := c.param("host")
		if err != nil {
			return nil, err
		}
		transport, err := c.param("transport")
		if err != nil {
			return nil, err
		}
		return a.scale().SetServer(ctx, host, transport)
	case bridgeproto.CmdConnectWifi:
		ssid, err := c.param("ssid")
		if err != nil {
			return nil, err
		}
		password, err := c.param("password")
		if err != nil {
			return nil, err
		}
		return a.scale().ConnectWifi(ctx, ssid, password)
	case bridgeproto.CmdSetTime:
		var fields [4]int64
		for i, name := range []string{"utcSeconds", "goff", "dst", "ngoff"} {
			n, ok := c.integer(name, -1<<40)
			if !ok {
				n = -1 << 40 // refused by the session as an invalid clock field
			}
			fields[i] = n
		}
		return a.scale().SetTime(ctx, fields[0], fields[1], fields[2], fields[3])
	case bridgeproto.CmdFirmwareGenerate:
		if model, _ := text(c.params["model"]); !slices.Contains(scale.Models(), model) {
			return nil, errFirmwareModel
		}
		return nil, errNoFirmware
	case bridgeproto.CmdArtifactBegin:
		return a.begin(c)
	case bridgeproto.CmdArtifactChunk:
		return a.chunk(c)
	case bridgeproto.CmdArtifactFinish:
		return a.finish(c)
	case bridgeproto.CmdArtifactDiscard:
		return a.discard(c)
	default: // firmware.inspect, artifact.read, firmware.install
		return a.useArtifact(ctx, c)
	}
}

func (a *Agent) scan(c command, forMat bool) (any, error) {
	a.mu.Lock()
	ctx, stop, connected := a.scanCtx, a.stopScan, a.connected
	a.mu.Unlock()
	if connected {
		return nil, errScanConnected
	}
	duration, ok := c.integer("durationSeconds", 15)
	if !ok || duration < 1 || duration > 60 {
		return nil, errDuration
	}
	model, _ := text(c.params["model"])
	if forMat {
		model = bridgeproto.SleepModel
	}
	a.mu.Lock()
	a.candidates, a.sleepScan = nil, forMat
	a.backend = a.cfg.Backend(model)
	backend := a.backend
	a.mu.Unlock()
	timed, cancel := context.WithTimeout(ctx, time.Duration(duration)*time.Second)
	defer cancel()
	defer stop()
	err := backend.Scan(timed, func(found scale.Candidate) {
		if forMat {
			// A name or a service is only a hint: the probe decides.
			if !scale.SleepCandidate(found.Name, found.AdvertisedServices) {
				return
			}
			found.ModelCandidate = bridgeproto.SleepModel
		}
		defer a.cfg.OnChange()
		a.mu.Lock()
		defer a.mu.Unlock()
		if i := slices.IndexFunc(a.candidates, func(x scale.Candidate) bool { return x.DeviceID == found.DeviceID }); i >= 0 {
			a.candidates[i] = found
		} else if len(a.candidates) < maxCandidates {
			a.candidates = append(a.candidates, found)
		} else {
			weakest := 0
			for j, x := range a.candidates {
				if signal(x) < signal(a.candidates[weakest]) {
					weakest = j
				}
			}
			if signal(found) <= signal(a.candidates[weakest]) {
				return
			}
			a.candidates[weakest] = found
		}
		a.emit(bridgeproto.KindCandidate, c.raw, map[string]any{"candidate": found})
	})
	if err != nil {
		return nil, err
	}
	// A backend may report all it has and return: the scan still lasts until it is stopped.
	<-timed.Done()
	a.mu.Lock()
	defer a.mu.Unlock()
	// opCtx ends when the operation was cancelled, not when only its scan was stopped.
	return map[string]any{"candidates": append([]scale.Candidate{}, a.candidates...), "stopped": true}, a.opCtx.Err()
}

// signal is the strength of a candidate; one without is the weakest.
func signal(c scale.Candidate) int {
	if c.RSSI == nil {
		return math.MinInt
	}
	return *c.RSSI
}

func (a *Agent) connect(ctx context.Context, c command) (any, error) {
	a.mu.Lock()
	candidate, found := a.candidate(c)
	if a.connected || !found {
		a.mu.Unlock()
		return nil, errSelectFirst
	}
	if a.sleepScan {
		a.mu.Unlock()
		return nil, errSleepScan
	}
	a.deviceID = &candidate.DeviceID
	backend, old, oldMat := a.backend, a.session, a.mat
	a.mu.Unlock()
	closeOld(old, oldMat) // a link that was lost
	// The session is there before the link is: callbacks can arrive while it connects.
	session, err := scale.New(candidate.ModelCandidate, scale.Options{Timings: a.cfg.ScaleTimings, Now: a.cfg.Now, Logf: a.cfg.Logf})
	if err != nil {
		return nil, errModel
	}
	closed := make(chan struct{})
	a.mu.Lock()
	a.session, a.mat, a.closed = session, nil, closed
	a.mu.Unlock()
	lost := a.lost(closed, func() bool { return a.session == session }, session.Disconnected)
	transport, err := backend.Connect(ctx, candidate.DeviceID, session.Receive, lost)
	if err != nil {
		return nil, err
	}
	session.Attach(transport)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.connected = true
	a.generation++
	return map[string]any{"deviceId": candidate.DeviceID, "connectionGeneration": a.generation, "state": "identification_required"}, nil
}

// lost is the callback of a link: current says, with a.mu held, whether its session is still the
// agent's, and gone ends the session.
func (a *Agent) lost(closed chan struct{}, current func() bool, gone func()) func() {
	once := new(sync.Once)
	return func() {
		defer a.cfg.OnChange()
		a.mu.Lock()
		if current() {
			a.connected = false
			a.emitSnapshot()
		}
		a.mu.Unlock()
		gone()
		once.Do(func() { close(closed) })
	}
}

func (a *Agent) disconnect() (any, error) {
	a.mu.Lock()
	session, closed := a.session, a.closed
	a.mu.Unlock()
	if err := session.Close(); err != nil {
		return nil, err
	}
	return a.disconnected(closed), nil
}

func (a *Agent) enroll(ctx context.Context, c command) (any, error) {
	if string(c.params["approved"]) != "true" {
		return nil, errConfirmImport
	}
	record, err := a.scale().Export()
	if err != nil {
		return nil, err
	}
	configuration, err := a.readConfiguration(ctx)
	if err != nil {
		return nil, err
	}
	if wifi, ok := configuration["wifi"].(scale.Wifi); ok {
		record.WifiSSID = wifi.SSID
	}
	if server, ok := configuration["server"].(scale.Server); ok {
		record.OwnerHost = server.Host
		if server.Transport != "" {
			record.OwnerTransport = &server.Transport
		}
	}
	return map[string]any{"device": record, "configuration": configuration, "timeZone": c.params["timeZone"]}, nil
}

// readConfiguration reads what the scale stores. A scale without a server may refuse to say: each
// of the two is recorded on its own.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.read_configuration
func (a *Agent) readConfiguration(ctx context.Context) (map[string]any, error) {
	session := a.scale()
	out := map[string]any{"observedAt": stamp(a.cfg.Now())}
	for _, item := range []struct {
		key  string
		read func() (any, error)
	}{
		{"server", func() (any, error) { return session.ReadServer(ctx) }},
		{"wifi", func() (any, error) { return session.ReadWifi(ctx) }},
	} {
		value, err := item.read()
		switch {
		case err == nil:
			out[item.key] = value
		case scale.IsProtocol(err):
			out[item.key] = unavailable(err.Error())
		case scale.IsTimeout(err):
			out[item.key] = unavailable("") // Python's TimeoutError has no text
		default:
			return nil, err
		}
	}
	return out, nil
}

func unavailable(why string) map[string]any {
	return map[string]any{"supported": true, "available": false, "error": why}
}
