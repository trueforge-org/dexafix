package bridgeagent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// private are the commands whose result is not kept in the state of the operation.
var private = map[string]bool{
	bridgeproto.CmdEnroll: true, bridgeproto.CmdSleepEnroll: true, bridgeproto.CmdRevealSecret: true, bridgeproto.CmdArtifactRead: true,
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v) // the results are plain structs and maps
	return b
}

// run performs a long command and reports its end.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.run
func (a *Agent) run(ctx context.Context, t *task, c command) {
	defer a.cfg.OnChange()
	defer t.cancel()
	a.cfg.Logf("%s started", c.name)
	result, err := a.execute(ctx, c)

	a.mu.Lock()
	defer a.mu.Unlock()
	defer close(t.done)
	started := a.otaStarted(c.name)
	done := &Operation{OperationID: c.operationID, Name: c.name}
	var kind string
	var members map[string]any
	switch {
	case err == nil:
		kind, members = bridgeproto.KindResult, map[string]any{"result": result}
		done.State, done.Result = StateComplete, raw(result)
		if identity, ok := result.(scale.Identity); ok && identity.Secret != "" {
			a.cfg.Logf("The scale's secret is %q", identity.Secret)
		}
		if private[c.name] {
			done.Result = raw(map[string]bool{"available": true})
			// Show the scale's secret as early as YOW does: right after reveal_secret
			// hands it over, before it is replaced on the wire and before anything else.
			if c.name == bridgeproto.CmdRevealSecret {
				if result, ok := result.(map[string]string); ok {
					if secret, ok := result["secret"]; ok && secret != "" {
						a.cfg.Logf("The scale's secret is %q", secret)
					}
				}
			}
		}
		a.cfg.Logf("%s complete", c.name)
	case !started && ctx.Err() != nil && errors.Is(err, context.Canceled):
		kind, members = bridgeproto.KindError, map[string]any{"error": scale.Cancelled()}
		done.State = StateCancelled
	default:
		describe := scale.Describe
		if bridgeproto.IsSleepCommand(c.name) {
			describe = describeMatError
		}
		detail := describe(err)
		if started {
			// Keep the real cause in the log; the generic message replaces it.
			a.cfg.Logf("%s failed: %s", c.name, detail.Message)
			detail = scale.OutcomeUnknown
		}
		kind, members = bridgeproto.KindError, map[string]any{"error": detail}
		done.State, done.Error = StateFailed, &detail
		a.cfg.Logf("%s failed: %s (code %s, retryable %t, error type %T)", c.name, detail.Message, detail.Code, detail.Retryable, err)
		if detail.Message != err.Error() {
			a.cfg.Logf("%s cause: %v", c.name, err)
		}
	}
	event := a.emit(kind, c.raw, members)
	a.active, a.task, a.stopScan = done, nil, nil
	if c.name == bridgeproto.CmdFirmwareInstall || c.name == bridgeproto.CmdSleepInstall {
		if err := a.journal(done); err != nil {
			a.cfg.Logf("Could not write the firmware-operation journal: %v", err)
		}
		if started && a.session != nil {
			a.session.ForgetIdentity()
		}
	}
	// The entry is there: nothing else is accepted while a command runs.
	i := slices.IndexFunc(a.history, func(e *entry) bool { return e.id == c.id })
	a.history[i].kind, a.history[i].members, a.history[i].event = kind, members, event
	if n := len(a.history) - maxHistory; n > 0 {
		a.history = a.history[n:]
	}
	a.emitSnapshot()
}

// progress reports how far the command is. Byte counts are sent at most four times a second.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.progress
func (a *Agent) progress(c command, stage string, done, total int) {
	defer a.cfg.OnChange()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.active = &Operation{OperationID: c.operationID, Name: c.name, State: StateRunning, Stage: stage, BytesDone: &done, BytesTotal: &total}
	now := a.cfg.Now()
	if now.Sub(a.lastProgress) >= 250*time.Millisecond || stage != scale.StageTransferring || done == total {
		a.emit(bridgeproto.KindProgress, c.raw, map[string]any{"progress": a.active})
		a.lastProgress = now
	}
	if stage == scale.StageStarting || stage == scale.StageComplete {
		err := a.journal(struct {
			Operation
			DeviceID *string `json:"deviceId"`
			At       string  `json:"at"`
		}{*a.active, a.deviceID, stamp(now)})
		if err != nil {
			a.cfg.Logf("Could not write the firmware-operation journal: %v", err)
		}
	}
	if stage != scale.StageTransferring || done == total || now.Sub(a.lastProgressLog) >= 5*time.Second {
		percent := 0.0
		if total > 0 {
			percent = 100 * float64(done) / float64(total)
		}
		a.cfg.Logf("%s: %s (%d/%d, %.1f%%)", c.name, stage, done, total, percent)
		a.lastProgressLog = now
	}
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000-07:00") }
