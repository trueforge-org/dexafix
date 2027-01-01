package bridgeagent

import (
	"context"
	"errors"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
)

// The log of what a Sleep mat holds, at every step of the set-up and after its restart. Nothing
// here changes the mat, and no failure here fails a command. The account key is never logged.

// The waits of the log. Together with the set-up commands they stay far below the three minutes a
// page waits for a command.
const (
	matReadWait      = 10 * time.Second // for one read of the stored settings
	matRestartWait   = time.Minute      // for the whole check after the restart
	matRestartPause  = 5 * time.Second  // before each attempt: the mat needs a while to start
	matGoodbyeWait   = 2 * time.Second
	stageAfterReboot = "after restart"
)

func (a *Agent) stepFailed(step string, err error) {
	detail := describeMatError(err)
	a.cfg.Logf("%s: step failed: %s (code %s)", step, detail.Message, detail.Code)
}

// logStored logs the stored settings and returns them.
func (a *Agent) logStored(ctx context.Context, m *mat, stage string) sleep.Stored {
	ctx, cancel := context.WithTimeout(ctx, matReadWait)
	defer cancel()
	stored := m.ReadStored(ctx)
	for _, line := range stored.Lines(stage) {
		a.cfg.Logf("%s", line)
	}
	return stored
}

// checkAfterRestart reconnects to the mat with a session of its own, which leaves the agent's
// connection and snapshots alone, and logs whether the settings persisted.
func (a *Agent) checkAfterRestart(ctx context.Context, backend scale.Backend, device string, written *mat) {
	ctx, cancel := context.WithTimeout(ctx, a.cfg.MatRestartWait)
	defer cancel()
	a.cfg.Logf("Reconnecting to the Sleep mat to check what it kept after the restart (at most %s)", a.cfg.MatRestartWait)
	last := error(nil)
	for {
		select {
		case <-ctx.Done():
			a.cfg.Logf("Could not reconnect to the Sleep mat after the restart: what it kept is NOT verified (last error: %v)", last)
			return
		case <-time.After(a.cfg.MatRestartPause):
		}
		if last = a.readAfterRestart(ctx, backend, device, written); last == nil {
			return
		}
		a.cfg.Logf("The Sleep mat is not ready yet: %v", last)
	}
}

// readAfterRestart is one attempt. A nil error ends the check.
func (a *Agent) readAfterRestart(ctx context.Context, backend scale.Backend, device string, written *mat) error {
	m := &mat{Session: sleep.New(sleep.Options{Timings: a.cfg.MatTimings, Now: a.cfg.Now, Logf: a.cfg.Logf})}
	transport, err := backend.Connect(ctx, device, m.Receive, m.Disconnected)
	if err != nil {
		return err
	}
	m.Attach(transport)
	defer func() {
		goodbye, cancel := context.WithTimeout(context.WithoutCancel(ctx), matGoodbyeWait)
		defer cancel()
		_ = m.Disconnect(goodbye) // best effort
		if err := m.Close(); err != nil {
			a.cfg.Logf("Closing the link after the check failed: %v", err)
		}
	}()
	var asked bool
	if written.changing {
		_, _, err = m.ProbeChange(ctx, written.challengeMAC, written.key)
		asked = true
	} else {
		_, asked, err = m.ProbeSignIn(ctx, written.key)
	}
	switch {
	case errors.Is(err, sleep.ErrSignInRefused):
		a.cfg.Logf("After restart: the mat asked for a sign-in and REFUSED the account key: it holds another one")
		return nil
	case errors.Is(err, sleep.ErrSignInMismatch):
		a.cfg.Logf("After restart: %v", err)
		return nil
	case err != nil:
		return err
	case asked:
		a.cfg.Logf("After restart: the mat asked for a sign-in and accepted the account key")
	default:
		a.cfg.Logf("After restart: the mat answered without asking for a sign-in: the account key was NOT stored")
	}
	a.cfg.Logf("The account key and user number cannot be read back from the mat")
	stored := a.logStored(ctx, m, stageAfterReboot)
	if !written.changing || written.server {
		a.persisted("server", written.host, stored.ServerErr, stored.Server.Host)
	}
	if !written.changing || written.wifi {
		a.persisted("Wi-Fi network", written.ssid, stored.SSIDErr, &stored.SSID)
	}
	return nil
}

// persisted compares one value read after the restart with what was written.
func (a *Agent) persisted(name, written string, failed error, read *string) {
	switch {
	case failed != nil:
		a.cfg.Logf("After restart: the %s could not be checked", name)
	case read == nil || *read == "":
		a.cfg.Logf("After restart: the %s is not set: it did NOT persist", name)
	case *read != written:
		a.cfg.Logf("After restart: the %s differs from what was written: it did NOT persist", name)
	default:
		a.cfg.Logf("After restart: the %s persisted", name)
	}
}
