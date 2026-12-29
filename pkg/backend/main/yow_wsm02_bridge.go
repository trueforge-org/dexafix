package mainbackend

import (
	"context"

	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
)

// The bridge's sleep enrolment callbacks (yow_bridge_mount.go), over the helpers of
// yow_wsm02_enroll.go. Both secrets remain in the main store; only the server's own sleep.set_account
// carries the account secret to the bridge.

func (s *Backend) yowBridgeSleepEnrol(ctx context.Context, a bridgebackend.Actor, e bridgebackend.SleepEnrolment) error {
	if a.Household != e.HouseholdID {
		return yowSleepNotOwnerMsg
	}
	_, err := s.yowSleepEnrol(ctx, a, e.Record, e.Label, e.TimeZone)
	return err
}

func (s *Backend) yowBridgeSleepAccount(ctx context.Context, a bridgebackend.Actor, mac string) (bridgebackend.SleepAccount, error) {
	acct, err := s.yowSleepAccount(ctx, a, mac)
	if err != nil {
		return bridgebackend.SleepAccount{}, err
	}
	return bridgebackend.SleepAccount{UserID: acct.UserID, Secret: acct.Secret}, nil
}

func (s *Backend) yowBridgeSleepComplete(ctx context.Context, a bridgebackend.Actor, mac string) error {
	return s.yowSleepComplete(ctx, a, mac)
}
