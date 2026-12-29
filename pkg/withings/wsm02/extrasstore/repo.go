// Package extrasstore adapts the SQL WSM02 extras store (matstore.Extras) to the repository
// interfaces that extrasbackend decides over. It performs no policy of its own: conversions keep
// every field, credentials stay sealed inside matstore, and errors pass through so a broken store
// fails closed.
package extrasstore

import (
	"context"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// Repo implements extrasbackend.Repository over matstore.Extras.
type Repo struct {
	store matstore.Extras
}

var _ extrasbackend.Repository = (*Repo)(nil)

// NewRepo returns the adapter over store. store must not be nil.
func NewRepo(store matstore.Extras) *Repo { return &Repo{store: store} }

func sleepStateIn(s matstore.SleepState) extrasbackend.SleepState {
	return extrasbackend.SleepState{
		State: s.State, Since: s.Since, InBedSince: s.InBedSince,
		ObservedAt: s.ObservedAt, LastEventAt: s.LastEventAt, LastEventType: s.LastEventType, LastEventWire: s.LastEventWire,
	}
}

func sleepStateOut(s extrasbackend.SleepState) matstore.SleepState {
	return matstore.SleepState{
		State: s.State, Since: s.Since, InBedSince: s.InBedSince,
		ObservedAt: s.ObservedAt, LastEventAt: s.LastEventAt, LastEventType: s.LastEventType, LastEventWire: s.LastEventWire,
	}
}

func (r *Repo) SleepState(ctx context.Context, deviceID int64) (extrasbackend.SleepState, bool, error) {
	st, ok, err := r.store.SleepState(ctx, deviceID)
	if err != nil || !ok {
		return extrasbackend.SleepState{}, ok, err
	}
	return sleepStateIn(st), true, nil
}

func (r *Repo) SaveSleepState(ctx context.Context, deviceID int64, state extrasbackend.SleepState, tr *extrasbackend.SleepTransition) error {
	var out *matstore.SleepTransition
	if tr != nil {
		out = &matstore.SleepTransition{
			DeviceID: tr.DeviceID, At: tr.At, From: tr.From, To: tr.To, Since: tr.Since, Cause: string(tr.Cause),
		}
	}
	return r.store.SaveSleepState(ctx, deviceID, sleepStateOut(state), out)
}

func commandIn(c matstore.QueuedCommand) extrasbackend.QueuedCommand {
	return extrasbackend.QueuedCommand{Kind: c.Kind, QueuedAt: c.QueuedAt, ExpiresAt: c.ExpiresAt}
}

func (r *Repo) Commands(ctx context.Context, deviceID int64) ([]extrasbackend.QueuedCommand, error) {
	rows, err := r.store.Commands(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	out := make([]extrasbackend.QueuedCommand, len(rows))
	for i, c := range rows {
		out[i] = commandIn(c)
	}
	return out, nil
}

func (r *Repo) PutCommand(ctx context.Context, deviceID int64, c extrasbackend.QueuedCommand) error {
	return r.store.PutCommand(ctx, deviceID, matstore.QueuedCommand{Kind: c.Kind, QueuedAt: c.QueuedAt, ExpiresAt: c.ExpiresAt})
}

func (r *Repo) DeleteCommand(ctx context.Context, deviceID int64, kind matlive.Command) error {
	return r.store.DeleteCommand(ctx, deviceID, kind)
}

func networkIn(n matstore.Network) extrasbackend.Network {
	return extrasbackend.Network{SSID: n.SSID, Password: n.Password}
}

func networkOut(n extrasbackend.Network) matstore.Network {
	return matstore.Network{SSID: n.SSID, Password: n.Password}
}

func wifiIn(st matstore.WifiState) extrasbackend.WifiState {
	out := extrasbackend.WifiState{LastStamp: st.LastStamp, Current: networkIn(st.Current)}
	if st.Pending != nil {
		out.Pending = &extrasbackend.WifiPending{
			Offer: networkIn(st.Pending.Offer), Stamps: cloneStamps(st.Pending.Stamps),
			StartedAt: st.Pending.StartedAt, ExpiresAt: st.Pending.ExpiresAt,
		}
	}
	if st.Last != nil {
		out.Last = &extrasbackend.WifiOutcome{
			At: st.Last.At, Kind: extrasbackend.WifiOutcomeKind(st.Last.Kind), Status: st.Last.Status,
			JoinCode: st.Last.JoinCode, DHCPCode: st.Last.DHCPCode, TS: st.Last.TS,
		}
	}
	return out
}

func wifiOut(st extrasbackend.WifiState) matstore.WifiState {
	out := matstore.WifiState{LastStamp: st.LastStamp, Current: networkOut(st.Current)}
	if st.Pending != nil {
		out.Pending = &matstore.WifiPending{
			Offer: networkOut(st.Pending.Offer), Stamps: cloneStamps(st.Pending.Stamps),
			StartedAt: st.Pending.StartedAt, ExpiresAt: st.Pending.ExpiresAt,
		}
	}
	if st.Last != nil {
		out.Last = &matstore.WifiOutcome{
			At: st.Last.At, Kind: matstore.WifiOutcomeKind(st.Last.Kind), Status: st.Last.Status,
			JoinCode: st.Last.JoinCode, DHCPCode: st.Last.DHCPCode, TS: st.Last.TS,
		}
	}
	return out
}

func (r *Repo) WifiState(ctx context.Context, deviceID int64) (extrasbackend.WifiState, bool, error) {
	st, ok, err := r.store.WifiState(ctx, deviceID)
	if err != nil || !ok {
		return extrasbackend.WifiState{}, ok, err
	}
	return wifiIn(st), true, nil
}

func (r *Repo) SaveWifiState(ctx context.Context, deviceID int64, st extrasbackend.WifiState) error {
	return r.store.SaveWifiState(ctx, deviceID, wifiOut(st))
}

func keyIn(st matstore.KeyState) extrasbackend.KeyState {
	out := extrasbackend.KeyState{LastStamp: st.LastStamp, Current: st.Current}
	if st.Pending != nil {
		out.Pending = &extrasbackend.KeyPending{
			NewKey: st.Pending.NewKey, Stamps: cloneStamps(st.Pending.Stamps),
			StartedAt: st.Pending.StartedAt, ExpiresAt: st.Pending.ExpiresAt,
		}
	}
	if st.Last != nil {
		out.Last = &extrasbackend.KeyOutcome{
			At: st.Last.At, Kind: extrasbackend.KeyOutcomeKind(st.Last.Kind), Status: st.Last.Status,
			TS: st.Last.TS, Terminal: st.Last.Terminal,
		}
	}
	return out
}

func keyOut(st extrasbackend.KeyState) matstore.KeyState {
	out := matstore.KeyState{LastStamp: st.LastStamp, Current: st.Current}
	if st.Pending != nil {
		out.Pending = &matstore.KeyPending{
			NewKey: st.Pending.NewKey, Stamps: cloneStamps(st.Pending.Stamps),
			StartedAt: st.Pending.StartedAt, ExpiresAt: st.Pending.ExpiresAt,
		}
	}
	if st.Last != nil {
		out.Last = &matstore.KeyOutcome{
			At: st.Last.At, Kind: matstore.KeyOutcomeKind(st.Last.Kind), Status: st.Last.Status,
			TS: st.Last.TS, Terminal: st.Last.Terminal,
		}
	}
	return out
}

func (r *Repo) KeyState(ctx context.Context, deviceID int64) (extrasbackend.KeyState, bool, error) {
	st, ok, err := r.store.KeyState(ctx, deviceID)
	if err != nil || !ok {
		return extrasbackend.KeyState{}, ok, err
	}
	return keyIn(st), true, nil
}

func (r *Repo) SaveKeyState(ctx context.Context, deviceID int64, st extrasbackend.KeyState) error {
	return r.store.SaveKeyState(ctx, deviceID, keyOut(st))
}

func cloneStamps(s matextras.Stamps) matextras.Stamps {
	if s.Sent == nil {
		return s
	}
	return matextras.Stamps{Last: s.Last, Sent: append([]uint32(nil), s.Sent...)}
}

func calibrationIn(c matstore.Calibration) extrasbackend.Calibration {
	return extrasbackend.Calibration{Enabled: c.Enabled, Limits: c.Limits}
}

func calibrationOut(c extrasbackend.Calibration) matstore.Calibration {
	return matstore.Calibration{Enabled: c.Enabled, Limits: c.Limits}
}

func (r *Repo) Calibration(ctx context.Context, deviceID int64) (extrasbackend.Calibration, bool, error) {
	c, ok, err := r.store.Calibration(ctx, deviceID)
	if err != nil || !ok {
		return extrasbackend.Calibration{}, ok, err
	}
	return calibrationIn(c), true, nil
}

func (r *Repo) SetCalibration(ctx context.Context, deviceID int64, c extrasbackend.Calibration) error {
	return r.store.SetCalibration(ctx, deviceID, calibrationOut(c))
}
