package extrasbackend

import (
	"context"
	"errors"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// Network is a Wi-Fi network. Password is redacted by fmt; it must be sealed in storage.
type Network struct {
	SSID     string
	Password matextras.Password
}

// WifiPending is an offer waiting for the mat's signed YWFS report.
type WifiPending struct {
	Offer     Network
	Stamps    matextras.Stamps
	StartedAt time.Time
	ExpiresAt time.Time
}

// WifiOutcomeKind is the stored result of a Wi-Fi change.
type WifiOutcomeKind string

// The results stored in WifiState.Last.
const (
	WifiOutcomeMoved      WifiOutcomeKind = "moved"
	WifiOutcomeRolledBack WifiOutcomeKind = "rolled_back"
	WifiOutcomeUnknown    WifiOutcomeKind = "unknown"
)

// WifiOutcome is the last result of a Wi-Fi change.
type WifiOutcome struct {
	At       time.Time
	Kind     WifiOutcomeKind
	Status   matextras.WifiStatus
	JoinCode uint8
	DHCPCode uint8
	TS       uint32
}

// WifiState is the network the mat is known to use, a pending change and the last outcome. The
// mat's current credentials are set when a moved report confirms an offer.
type WifiState struct {
	LastStamp uint32
	Current   Network
	Pending   *WifiPending
	Last      *WifiOutcome
}

// WifiDecision is what a report or expiry decided about the pending Wi-Fi change.
type WifiDecision struct {
	Verdict  ChangeVerdict
	Reason   RejectReason
	Status   matextras.WifiStatus
	JoinCode uint8
	DHCPCode uint8
	TS       uint32
	Rollback bool
}

// WifiRepository stores the Wi-Fi change state of a device.
type WifiRepository interface {
	WifiState(ctx context.Context, deviceID int64) (WifiState, bool, error)
	SaveWifiState(ctx context.Context, deviceID int64, state WifiState) error
}

// WifiOfferRequest asks to queue a Wi-Fi network for a mat. AdminKey is derived with
// matlive.AdminKey from the mat's MAC and device secret. BedEmpty must come from a current bed
// state, not from unknown or stale data.
type WifiOfferRequest struct {
	Build    int
	Network  Network
	AdminKey matlive.Key
	BedEmpty bool
}

func settleExpiredWifi(st *WifiState, now time.Time) bool {
	if st.Pending == nil || now.Before(st.Pending.ExpiresAt) {
		return false
	}
	st.Last = &WifiOutcome{At: now, Kind: WifiOutcomeUnknown}
	st.Pending = nil
	return true
}

func rejectedWifi(reason RejectReason) WifiDecision {
	return WifiDecision{Verdict: ChangeRejected, Reason: reason}
}

// StartWifiOffer queues a network change. The build must have the admin key (115 or newer; 119 is
// recommended), the bed must be empty and no unexpired check-in command may wait, because the mat
// runs the change after the sync and drops it otherwise.
func (s *Service) StartWifiOffer(ctx context.Context, deviceID int64, req WifiOfferRequest) (WifiState, error) {
	if !matextras.AtLeast(req.Build, matextras.BuildAdminKey) {
		return WifiState{}, ErrUnsupportedBuild
	}
	if _, err := matextras.WifiOffer(req.AdminKey, 1, req.Network.SSID, req.Network.Password); err != nil {
		return WifiState{}, err
	}
	if !req.BedEmpty {
		return WifiState{}, ErrBedNotEmpty
	}
	now := s.now()
	commands, err := s.o.Repo.Commands(ctx, deviceID)
	if err != nil {
		return WifiState{}, err
	}
	for _, c := range commands {
		if validCommand(c.Kind) && now.Before(c.ExpiresAt) {
			return WifiState{}, ErrCommandWaiting
		}
	}
	st, found, err := s.o.Repo.WifiState(ctx, deviceID)
	if err != nil {
		return WifiState{}, err
	}
	if found && st.Pending != nil {
		if !settleExpiredWifi(&st, now) {
			return WifiState{}, ErrPending
		}
	}
	if !found {
		st = WifiState{}
	}
	st.Pending = &WifiPending{
		Offer: req.Network, Stamps: matextras.Stamps{Last: st.LastStamp}, StartedAt: now, ExpiresAt: now.Add(s.o.OfferTTL),
	}
	if err := s.o.Repo.SaveWifiState(ctx, deviceID, st); err != nil {
		return WifiState{}, err
	}
	return st, nil
}

// WifiHeader returns an X-Yow-Wifi value for a TLS reply while an offer is pending, or "" when
// there is none. Every call makes a new proof time and remembers it in Stamps, so a report with
// any delivered stamp is accepted. Without TLS no proof time is spent.
func (s *Service) WifiHeader(ctx context.Context, deviceID int64, adminKey matlive.Key, tls bool) (string, bool, error) {
	if !tls {
		return "", false, nil
	}
	now := s.now()
	st, found, err := s.o.Repo.WifiState(ctx, deviceID)
	if err != nil {
		return "", false, err
	}
	if !found {
		return "", false, nil
	}
	if settleExpiredWifi(&st, now) {
		if err := s.o.Repo.SaveWifiState(ctx, deviceID, st); err != nil {
			return "", false, err
		}
		return "", false, nil
	}
	if st.Pending == nil {
		return "", false, nil
	}
	stamps, ts, err := st.Pending.Stamps.Next(now.Unix())
	if err != nil {
		return "", false, err
	}
	offer, err := matextras.WifiOffer(adminKey, ts, st.Pending.Offer.SSID, st.Pending.Offer.Password)
	if err != nil {
		return "", false, err
	}
	st.Pending.Stamps = stamps
	st.LastStamp = ts
	if err := s.o.Repo.SaveWifiState(ctx, deviceID, st); err != nil {
		return "", false, err
	}
	return offer, true, nil
}

// SettleWifiOffer ends a pending offer that ran past OfferTTL without a report. Its result is
// unknown and the current network stays as it was; the second result is whether a change was
// settled.
func (s *Service) SettleWifiOffer(ctx context.Context, deviceID int64) (WifiDecision, bool, error) {
	now := s.now()
	st, found, err := s.o.Repo.WifiState(ctx, deviceID)
	if err != nil {
		return WifiDecision{}, false, err
	}
	if !found || !settleExpiredWifi(&st, now) {
		return WifiDecision{}, false, nil
	}
	if err := s.o.Repo.SaveWifiState(ctx, deviceID, st); err != nil {
		return WifiDecision{}, false, err
	}
	return WifiDecision{Verdict: ChangeUnknown, Reason: ReasonExpired, Rollback: true}, true, nil
}

// HandleWifiReport checks a signed YWFS report over TLS. Only a report whose proof time was
// delivered in an offer counts. A moved report confirms the new network; any other signed status
// rolls the pending change back while the old network stays current. Plain HTTP, unknown stamps and
// malformed or wrongly signed reports change nothing.
func (s *Service) HandleWifiReport(ctx context.Context, deviceID int64, adminKey matlive.Key, body []byte, tls bool) (WifiDecision, error) {
	if !tls {
		return rejectedWifi(ReasonNotTLS), nil
	}
	now := s.now()
	st, found, err := s.o.Repo.WifiState(ctx, deviceID)
	if err != nil {
		return WifiDecision{}, err
	}
	if !found || st.Pending == nil {
		return rejectedWifi(ReasonNoPending), nil
	}
	if settleExpiredWifi(&st, now) {
		if err := s.o.Repo.SaveWifiState(ctx, deviceID, st); err != nil {
			return WifiDecision{}, err
		}
		d := rejectedWifi(ReasonExpired)
		d.Rollback = true
		return d, nil
	}
	report, err := matextras.ParseWifiReport(body, adminKey)
	if err != nil {
		if errors.Is(err, matextras.ErrReportTag) {
			return rejectedWifi(ReasonBadSignature), nil
		}
		return rejectedWifi(ReasonBadReport), nil
	}
	if !st.Pending.Stamps.Answers(report.TS) {
		return rejectedWifi(ReasonUnknownStamp), nil
	}
	if report.Status == matextras.WifiMoved {
		st.Current = st.Pending.Offer
		st.Pending = nil
		st.Last = &WifiOutcome{At: now, Kind: WifiOutcomeMoved, Status: report.Status, JoinCode: report.JoinCode, DHCPCode: report.DHCPCode, TS: report.TS}
		if err := s.o.Repo.SaveWifiState(ctx, deviceID, st); err != nil {
			return WifiDecision{}, err
		}
		return WifiDecision{Verdict: ChangeConfirmed, Status: report.Status, JoinCode: report.JoinCode, DHCPCode: report.DHCPCode, TS: report.TS}, nil
	}
	st.Pending = nil
	st.Last = &WifiOutcome{At: now, Kind: WifiOutcomeRolledBack, Status: report.Status, JoinCode: report.JoinCode, DHCPCode: report.DHCPCode, TS: report.TS}
	if err := s.o.Repo.SaveWifiState(ctx, deviceID, st); err != nil {
		return WifiDecision{}, err
	}
	return WifiDecision{Verdict: ChangeRolledBack, Status: report.Status, JoinCode: report.JoinCode, DHCPCode: report.DHCPCode, TS: report.TS, Rollback: true}, nil
}
