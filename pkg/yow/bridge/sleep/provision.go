package sleep

import "context"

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
// secret, complete set-up and reboot. OnStep, which may be nil, is told of each finished step with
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
	if _, err := s.CompleteSetup(ctx); err != nil {
		report(StepCompleteSetup, err)
		return result, err
	}
	result.SetupComplete = true
	report(StepCompleteSetup, nil)
	reboot, err := s.Reboot(ctx)
	result.Reboot = reboot
	report(StepReboot, err)
	if err != nil {
		return result, err
	}
	return result, nil
}
