package sleep

import (
	"cmp"
	"context"
	"errors"
)

// The steps Provision reports.
const (
	StepServer        = "server"
	StepWifi          = "wifi"
	StepAccountSecret = "account_secret"
	StepCompleteSetup = "complete_setup"
	StepReboot        = "reboot"
)

// ProvisionRequest is what Provision writes to a factory-reset mat. Password and AccountSecret are
// sensitive; they are never returned in a result, error or log.
type ProvisionRequest struct {
	ServerHost      string
	ServerTransport string
	SSID            string
	Password        string
	UserID          uint32
	AccountSecret   string
}

// ProvisionResult is what the finished steps returned. The password is not kept in it.
type ProvisionResult struct {
	Server           ServerWrite  `json:"server"`
	Wifi             WifiJoin     `json:"wifi"`
	WifiSaved        bool         `json:"wifiSaved"`
	AccountSecretSet bool         `json:"accountSecretSet"`
	SetupComplete    bool         `json:"setupComplete"`
	Reboot           RebootResult `json:"reboot"`
}

// Provision runs the safe order: owner server, Wi-Fi, and only when Wi-Fi was saved, account
// secret, complete set-up, request a reboot and close the link. OnStep is told of each finished step with
// its error (nil on success); a failed Wi-Fi join stops before anything that would leave factory
// mode, so the mat can be tried again.
func (s *Session) Provision(ctx context.Context, req ProvisionRequest, onStep func(step string, err error)) (ProvisionResult, error) {
	var result ProvisionResult
	if _, err := s.current(); err != nil {
		return result, err
	}
	// A bad key is found before anything is written.
	if err := checkAccount(req.UserID, req.AccountSecret); err != nil {
		return result, err
	}
	report := func(step string, err error) {
		if onStep != nil {
			onStep(step, err)
		}
	}
	server, err := s.SetServer(ctx, req.ServerHost, req.ServerTransport)
	result.Server = server
	report(StepServer, err)
	if err != nil {
		return result, err
	}
	join, err := s.SetWifi(ctx, req.SSID, req.Password)
	result.Wifi = join
	result.WifiSaved = join.Saved
	report(StepWifi, err)
	if err != nil {
		return result, err
	}
	if err := s.SetAccountSecret(ctx, req.UserID, req.AccountSecret); err != nil {
		report(StepAccountSecret, err)
		return result, err
	}
	result.AccountSecretSet = true
	report(StepAccountSecret, nil)
	result.Reboot, err = s.FinishSetup(ctx, func() {
		result.SetupComplete = true
		report(StepCompleteSetup, nil)
	})
	if result.SetupComplete {
		report(StepReboot, err)
	} else {
		report(StepCompleteSetup, err)
	}
	return result, err
}

// FinishSetup requires the setup acknowledgment, then tries a restart and closes the link.
// onAcknowledged, if set, runs after the acknowledgment and before the restart attempt.
func (s *Session) FinishSetup(ctx context.Context, onAcknowledged func()) (RebootResult, error) {
	if _, err := s.CompleteSetup(ctx); err != nil {
		return RebootResult{}, err
	}
	if onAcknowledged != nil {
		onAcknowledged()
	}
	result, err := s.reboot(ctx)
	if err != nil {
		return result, err
	}

	var goodbyeErr error
	matDisconnected := result.Disconnected || s.linkIsDown()
	if !matDisconnected {
		// Setup only finishes when the link closes. A WPP goodbye is best effort, but
		// the transport still has to close and an explicit refusal must be reported.
		goodbyeErr = s.Disconnect(ctx)
	}
	alreadyDown := s.linkIsDown()
	closeErr := s.Close()
	result.Disconnected = alreadyDown || closeErr == nil
	switch {
	case !result.Disconnected:
		return result, cmp.Or(ctx.Err(), closeErr)
	case matDisconnected:
		s.logf("Sleep mat setup link closed before the bridge requested a disconnect")
	default:
		s.logf("Sleep mat setup link closed by the bridge")
	}
	if IsProtocol(goodbyeErr) || errors.Is(goodbyeErr, context.Canceled) {
		return result, cmp.Or(ctx.Err(), goodbyeErr)
	}
	return result, ctx.Err()
}
