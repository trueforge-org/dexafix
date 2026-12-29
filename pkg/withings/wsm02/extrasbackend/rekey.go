package extrasbackend

import (
	"context"
	"errors"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// KeyPending is a key rotation waiting for the mat's signed YRKS report. The old key stays
// Current until KeyApplied is accepted.
type KeyPending struct {
	NewKey    matextras.BluetoothKey
	Stamps    matextras.Stamps
	StartedAt time.Time
	ExpiresAt time.Time
}

// KeyOutcomeKind is the stored result of a key rotation.
type KeyOutcomeKind string

// The results stored in KeyState.Last.
const (
	KeyOutcomeApplied  KeyOutcomeKind = "applied"
	KeyOutcomeRejected KeyOutcomeKind = "rejected"
	KeyOutcomeUnknown  KeyOutcomeKind = "unknown"
)

// KeyOutcome is the last result of a key rotation.
type KeyOutcome struct {
	At       time.Time
	Kind     KeyOutcomeKind
	Status   matextras.KeyStatus
	TS       uint32
	Terminal bool
}

// KeyState is the Bluetooth key the mat uses (Current; zero when not known), a pending rotation
// and the last outcome. Current and NewKey are redacted by fmt and must be sealed in storage.
type KeyState struct {
	LastStamp uint32
	Current   matextras.BluetoothKey
	Pending   *KeyPending
	Last      *KeyOutcome
}

// KeyDecision is what a signed key report or an expiry decided.
type KeyDecision struct {
	Accepted bool
	Reason   RejectReason
	Status   matextras.KeyStatus
	TS       uint32
	// Retry says that the old key stays current and another offer with the same new key can help.
	Retry bool
	// Terminal says that offering the same key again cannot help.
	Terminal bool
}

// KeyRepository stores the Bluetooth key rotation state of a device.
type KeyRepository interface {
	KeyState(ctx context.Context, deviceID int64) (KeyState, bool, error)
	SaveKeyState(ctx context.Context, deviceID int64, state KeyState) error
}

// consumeStamp removes a proof time from the remembered sent stamps, so a replay of the same
// report is not answered twice.
func consumeStamp(s matextras.Stamps, ts uint32) (matextras.Stamps, bool) {
	for i, v := range s.Sent {
		if v == ts {
			sent := make([]uint32, 0, len(s.Sent)-1)
			sent = append(sent, s.Sent[:i]...)
			sent = append(sent, s.Sent[i+1:]...)
			s.Sent = sent
			return s, true
		}
	}
	return s, false
}

func settleExpiredKey(st *KeyState, now time.Time) bool {
	if st.Pending == nil || now.Before(st.Pending.ExpiresAt) {
		return false
	}
	st.Last = &KeyOutcome{At: now, Kind: KeyOutcomeUnknown}
	st.Pending = nil
	return true
}

func rejectedKey(reason RejectReason) KeyDecision {
	return KeyDecision{Reason: reason}
}

// StartKeyRotation queues a new Bluetooth key. A build below 114 does not take the key change.
// The old key is not replaced until a signed KeyApplied report over TLS answers an offer.
func (s *Service) StartKeyRotation(ctx context.Context, deviceID int64, build int, newKey matextras.BluetoothKey) (KeyState, error) {
	if !matextras.AtLeast(build, matextras.BuildKeyChange) {
		return KeyState{}, ErrUnsupportedBuild
	}
	if newKey == (matextras.BluetoothKey{}) {
		return KeyState{}, matextras.ErrBluetoothKey
	}
	now := s.now()
	st, found, err := s.o.Repo.KeyState(ctx, deviceID)
	if err != nil {
		return KeyState{}, err
	}
	if found && st.Pending != nil && !settleExpiredKey(&st, now) {
		return KeyState{}, ErrPending
	}
	if !found {
		st = KeyState{}
	}
	st.Pending = &KeyPending{NewKey: newKey, Stamps: matextras.Stamps{Last: st.LastStamp}, StartedAt: now, ExpiresAt: now.Add(s.o.OfferTTL)}
	if err := s.o.Repo.SaveKeyState(ctx, deviceID, st); err != nil {
		return KeyState{}, err
	}
	return st, nil
}

// KeyHeader returns an X-Yow-Kl value for a TLS reply while a rotation is pending. proofKey is
// matextras.ProofKey(build, mac, secret): the live key below build 115 and the admin key from 115.
// Every call makes a new proof time and remembers it in Stamps. Without TLS no stamp is spent.
func (s *Service) KeyHeader(ctx context.Context, deviceID int64, proofKey matlive.Key, tls bool) (string, bool, error) {
	if !tls {
		return "", false, nil
	}
	now := s.now()
	st, found, err := s.o.Repo.KeyState(ctx, deviceID)
	if err != nil {
		return "", false, err
	}
	if !found {
		return "", false, nil
	}
	if settleExpiredKey(&st, now) {
		if err := s.o.Repo.SaveKeyState(ctx, deviceID, st); err != nil {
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
	offer, err := matextras.KeyOffer(proofKey, ts, st.Pending.NewKey)
	if err != nil {
		return "", false, err
	}
	st.Pending.Stamps = stamps
	st.LastStamp = ts
	if err := s.o.Repo.SaveKeyState(ctx, deviceID, st); err != nil {
		return "", false, err
	}
	return offer, true, nil
}

// SettleKeyRotation ends a pending rotation that ran past OfferTTL without a report. Its result is
// unknown and the old key stays current; the second result is whether a change was settled.
func (s *Service) SettleKeyRotation(ctx context.Context, deviceID int64) (KeyDecision, bool, error) {
	now := s.now()
	st, found, err := s.o.Repo.KeyState(ctx, deviceID)
	if err != nil {
		return KeyDecision{}, false, err
	}
	if !found || !settleExpiredKey(&st, now) {
		return KeyDecision{}, false, nil
	}
	if err := s.o.Repo.SaveKeyState(ctx, deviceID, st); err != nil {
		return KeyDecision{}, false, err
	}
	return KeyDecision{Reason: ReasonExpired}, true, nil
}

// HandleKeyReport checks a signed YRKS report over TLS. The signing keys come from the build
// (matextras.KeyReportKeys). A report whose stamp was not sent or was already answered is
// rejected without changing state. Only status 1 on such a report rotates the stored key; any
// other status keeps the old key. Statuses 2 to 5 leave the rotation pending so a new offer with a
// new stamp can retry; terminal and unknown statuses clear it.
func (s *Service) HandleKeyReport(ctx context.Context, deviceID int64, build int, mac, secret string, body []byte, tls bool) (KeyDecision, error) {
	if !tls {
		return rejectedKey(ReasonNotTLS), nil
	}
	now := s.now()
	st, found, err := s.o.Repo.KeyState(ctx, deviceID)
	if err != nil {
		return KeyDecision{}, err
	}
	if !found || st.Pending == nil {
		return rejectedKey(ReasonNoPending), nil
	}
	if settleExpiredKey(&st, now) {
		if err := s.o.Repo.SaveKeyState(ctx, deviceID, st); err != nil {
			return KeyDecision{}, err
		}
		return rejectedKey(ReasonExpired), nil
	}
	keys, err := matextras.KeyReportKeys(build, mac, secret)
	if err != nil {
		return KeyDecision{}, err
	}
	report, err := matextras.ParseKeyReport(body, keys...)
	if err != nil {
		if errors.Is(err, matextras.ErrReportTag) {
			return rejectedKey(ReasonBadSignature), nil
		}
		return rejectedKey(ReasonBadReport), nil
	}
	stamps, ok := consumeStamp(st.Pending.Stamps, report.TS)
	if !ok {
		return rejectedKey(ReasonUnknownStamp), nil
	}
	st.Pending.Stamps = stamps
	if report.Status == matextras.KeyApplied {
		st.Current = st.Pending.NewKey
		st.Pending = nil
		st.Last = &KeyOutcome{At: now, Kind: KeyOutcomeApplied, Status: report.Status, TS: report.TS}
		if err := s.o.Repo.SaveKeyState(ctx, deviceID, st); err != nil {
			return KeyDecision{}, err
		}
		return KeyDecision{Accepted: true, Status: report.Status, TS: report.TS}, nil
	}
	known := report.Status >= matextras.KeyProofRejected && report.Status <= matextras.KeyNoUser
	terminal := !known || report.Status.Terminal()
	if terminal {
		st.Pending = nil
	}
	st.Last = &KeyOutcome{At: now, Kind: KeyOutcomeRejected, Status: report.Status, TS: report.TS, Terminal: terminal}
	if err := s.o.Repo.SaveKeyState(ctx, deviceID, st); err != nil {
		return KeyDecision{}, err
	}
	return KeyDecision{
		Status: report.Status, TS: report.TS, Retry: !terminal, Terminal: terminal,
	}, nil
}
