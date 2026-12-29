package matstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

var _ Extras = (*SQL)(nil)

func sleepStateContext(deviceID int64) string {
	return fmt.Sprintf("wsm02_sleep_state.data:%d", deviceID)
}

func sleepTransitionContext(id string) string {
	return "wsm02_sleep_transitions.data:" + id
}

func wifiStateContext(deviceID int64) string {
	return fmt.Sprintf("wsm02_wifi_state.data:%d", deviceID)
}

func keyStateContext(deviceID int64) string {
	return fmt.Sprintf("wsm02_key_state.data:%d", deviceID)
}

func clipContext(id string) string {
	return "wsm02_clips.data:" + id
}

type commandRow struct {
	bun.BaseModel `bun:"table:wsm02_commands"`

	DeviceID  int64     `bun:"device_id,pk"`
	Kind      string    `bun:"kind,pk"`
	QueuedAt  time.Time `bun:"queued_at"`
	ExpiresAt time.Time `bun:"expires_at"`
}

type sleepStateRow struct {
	bun.BaseModel `bun:"table:wsm02_sleep_state"`

	DeviceID  int64     `bun:"device_id,pk"`
	Data      string    `bun:"data"`
	UpdatedAt time.Time `bun:"updated_at"`
}

type sleepTransitionRow struct {
	bun.BaseModel `bun:"table:wsm02_sleep_transitions"`

	TransitionID string    `bun:"transition_id,pk"`
	DeviceID     int64     `bun:"device_id"`
	CreatedAt    time.Time `bun:"created_at"`
	Data         string    `bun:"data"`
}

type wifiStateRow struct {
	bun.BaseModel `bun:"table:wsm02_wifi_state"`

	DeviceID  int64     `bun:"device_id,pk"`
	Data      string    `bun:"data"`
	UpdatedAt time.Time `bun:"updated_at"`
}

type keyStateRow struct {
	bun.BaseModel `bun:"table:wsm02_key_state"`

	DeviceID  int64     `bun:"device_id,pk"`
	Data      string    `bun:"data"`
	UpdatedAt time.Time `bun:"updated_at"`
}

type calibrationRow struct {
	bun.BaseModel `bun:"table:wsm02_calibration"`

	DeviceID      int64     `bun:"device_id,pk"`
	Enabled       bool      `bun:"enabled"`
	EntryLimit    int       `bun:"entry_limit"`
	ScoreLimit    int       `bun:"score_limit"`
	ExitTicks     int       `bun:"exit_ticks"`
	PartnerRatio  int       `bun:"partner_ratio"`
	PartnerWeight int       `bun:"partner_weight"`
	UpdatedAt     time.Time `bun:"updated_at"`
}

type clipRow struct {
	bun.BaseModel `bun:"table:wsm02_clips"`

	ClipID    string    `bun:"clip_id,pk"`
	DeviceID  int64     `bun:"device_id"`
	ExpiresAt time.Time `bun:"expires_at"`
	Data      string    `bun:"data"`
}

type sleepStateWire struct {
	State         sleepnight.State `json:"state"`
	Since         time.Time        `json:"since"`
	InBedSince    time.Time        `json:"in_bed_since"`
	ObservedAt    time.Time        `json:"observed_at"`
	LastEventAt   time.Time        `json:"last_event_at"`
	LastEventType int64            `json:"last_event_type"`
	LastEventWire int64            `json:"last_event_wire,omitempty"`
}

type sleepTransitionWire struct {
	At    time.Time        `json:"at"`
	From  sleepnight.State `json:"from"`
	To    sleepnight.State `json:"to"`
	Since time.Time        `json:"since"`
	Cause string           `json:"cause"`
}

type networkWire struct {
	SSID     string `json:"ssid"`
	Password string `json:"password"`
}

type wifiPendingWire struct {
	Offer     networkWire `json:"offer"`
	LastStamp uint32      `json:"stamp_last"`
	Sent      []uint32    `json:"stamps"`
	StartedAt time.Time   `json:"started_at"`
	ExpiresAt time.Time   `json:"expires_at"`
}

type wifiOutcomeWire struct {
	At       time.Time            `json:"at"`
	Kind     WifiOutcomeKind      `json:"kind"`
	Status   matextras.WifiStatus `json:"status"`
	JoinCode uint8                `json:"join_code"`
	DHCPCode uint8                `json:"dhcp_code"`
	TS       uint32               `json:"ts"`
}

type wifiStateWire struct {
	LastStamp uint32           `json:"last_stamp,omitempty"`
	Current   networkWire      `json:"current"`
	Pending   *wifiPendingWire `json:"pending,omitempty"`
	Last      *wifiOutcomeWire `json:"last,omitempty"`
}

type keyPendingWire struct {
	NewKey    string    `json:"new_key"`
	LastStamp uint32    `json:"stamp_last"`
	Sent      []uint32  `json:"stamps"`
	StartedAt time.Time `json:"started_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type keyOutcomeWire struct {
	At       time.Time           `json:"at"`
	Kind     KeyOutcomeKind      `json:"kind"`
	Status   matextras.KeyStatus `json:"status"`
	TS       uint32              `json:"ts"`
	Terminal bool                `json:"terminal"`
}

type keyStateWire struct {
	LastStamp uint32          `json:"last_stamp,omitempty"`
	Current   string          `json:"current,omitempty"`
	Pending   *keyPendingWire `json:"pending,omitempty"`
	Last      *keyOutcomeWire `json:"last,omitempty"`
}

type clipWire struct {
	Start      time.Time     `json:"start"`
	ReceivedAt time.Time     `json:"received_at"`
	Duration   time.Duration `json:"duration"`
	SampleRate uint16        `json:"sample_rate"`
	Samples    int           `json:"samples"`
	Shift      uint8         `json:"shift"`
	Aborted    bool          `json:"aborted"`
}

func normTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return t.UTC()
}

func stampTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t.UTC()
}

func keyText(k matextras.BluetoothKey) string {
	if k == (matextras.BluetoothKey{}) {
		return ""
	}
	return k.Hex()
}

func parseStoredKey(s string) (matextras.BluetoothKey, error) {
	if s == "" {
		return matextras.BluetoothKey{}, nil
	}
	return matextras.ParseBluetoothKey(s)
}

// WithDeviceExtras serializes a read/decide/write operation against other backend replicas.
func (s *SQL) WithDeviceExtras(ctx context.Context, id int64, f func(context.Context, Extras) error) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockDevice(ctx, tx, id); err != nil {
			return err
		}
		return f(ctx, &SQL{db: tx, sealer: s.sealer})
	})
}

func (s *SQL) lockDevice(ctx context.Context, tx bun.Tx, deviceID int64) error {
	return one(tx.ExecContext(ctx, "UPDATE wsm02_devices SET device_id = device_id WHERE device_id = ?", deviceID))
}

func (s *SQL) sealJSON(sealCtx string, v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return s.sealer.Seal(sealCtx, string(raw)), nil
}

func (s *SQL) openJSON(sealCtx, raw string, v any) error {
	plain, err := s.sealer.Open(sealCtx, raw)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(plain), v)
}

func (s *SQL) Commands(ctx context.Context, deviceID int64) ([]QueuedCommand, error) {
	var rows []commandRow
	if err := s.db.NewSelect().Model(&rows).Where("device_id = ?", deviceID).OrderExpr("kind").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]QueuedCommand, len(rows))
	for i, r := range rows {
		out[i] = QueuedCommand{Kind: matlive.Command(r.Kind), QueuedAt: utc(r.QueuedAt), ExpiresAt: utc(r.ExpiresAt)}
	}
	return out, nil
}

func (s *SQL) PutCommand(ctx context.Context, deviceID int64, command QueuedCommand) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockDevice(ctx, tx, deviceID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO wsm02_commands (device_id, kind, queued_at, expires_at) "+
			"VALUES (?, ?, ?, ?) ON CONFLICT (device_id, kind) DO UPDATE SET "+
			"queued_at = excluded.queued_at, expires_at = excluded.expires_at",
			deviceID, string(command.Kind), utc(command.QueuedAt), utc(command.ExpiresAt))
		return err
	})
}

func (s *SQL) DeleteCommand(ctx context.Context, deviceID int64, kind matlive.Command) error {
	_, err := s.db.NewDelete().Model((*commandRow)(nil)).
		Where("device_id = ?", deviceID).Where("kind = ?", string(kind)).Exec(ctx)
	return err
}

func (s *SQL) SleepState(ctx context.Context, deviceID int64) (SleepState, bool, error) {
	var row sleepStateRow
	if err := s.db.NewSelect().Model(&row).Where("device_id = ?", deviceID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SleepState{}, false, nil
		}
		return SleepState{}, false, err
	}
	var w sleepStateWire
	if err := s.openJSON(sleepStateContext(deviceID), row.Data, &w); err != nil {
		return SleepState{}, false, err
	}
	return SleepState{
		State: w.State, Since: normTime(w.Since), InBedSince: normTime(w.InBedSince),
		ObservedAt: normTime(w.ObservedAt), LastEventAt: normTime(w.LastEventAt), LastEventType: w.LastEventType, LastEventWire: w.LastEventWire,
	}, true, nil
}

func (s *SQL) SaveSleepState(ctx context.Context, deviceID int64, state SleepState, transition *SleepTransition) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockDevice(ctx, tx, deviceID); err != nil {
			return err
		}
		data, err := s.sealJSON(sleepStateContext(deviceID), sleepStateWire{
			State: state.State, Since: utc(state.Since), InBedSince: utc(state.InBedSince),
			ObservedAt: utc(state.ObservedAt), LastEventAt: utc(state.LastEventAt), LastEventType: state.LastEventType, LastEventWire: state.LastEventWire,
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO wsm02_sleep_state (device_id, data, updated_at) "+
			"VALUES (?, ?, ?) ON CONFLICT (device_id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at",
			deviceID, data, stampTime(state.ObservedAt)); err != nil {
			return err
		}
		if transition == nil {
			return nil
		}
		id := rand.Text()
		trData, err := s.sealJSON(sleepTransitionContext(id), sleepTransitionWire{
			At: utc(transition.At), From: transition.From, To: transition.To, Since: utc(transition.Since), Cause: transition.Cause,
		})
		if err != nil {
			return err
		}
		at := transition.At
		if at.IsZero() {
			at = state.ObservedAt
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO wsm02_sleep_transitions (transition_id, device_id, created_at, data) "+
			"VALUES (?, ?, ?, ?)", id, deviceID, stampTime(at), trData)
		return err
	})
}

func (s *SQL) SleepTransitions(ctx context.Context, deviceID int64, since time.Time) ([]SleepTransition, error) {
	var rows []sleepTransitionRow
	q := s.db.NewSelect().Model(&rows).Where("device_id = ?", deviceID).OrderExpr("created_at, transition_id")
	if !since.IsZero() {
		q = q.Where("created_at >= ?", utc(since))
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]SleepTransition, len(rows))
	for i, row := range rows {
		var w sleepTransitionWire
		if err := s.openJSON(sleepTransitionContext(row.TransitionID), row.Data, &w); err != nil {
			return nil, err
		}
		out[i] = SleepTransition{
			DeviceID: row.DeviceID, At: normTime(w.At), From: w.From, To: w.To,
			Since: normTime(w.Since), Cause: w.Cause,
		}
	}
	return out, nil
}

func (s *SQL) WifiState(ctx context.Context, deviceID int64) (WifiState, bool, error) {
	var row wifiStateRow
	if err := s.db.NewSelect().Model(&row).Where("device_id = ?", deviceID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WifiState{}, false, nil
		}
		return WifiState{}, false, err
	}
	var w wifiStateWire
	if err := s.openJSON(wifiStateContext(deviceID), row.Data, &w); err != nil {
		return WifiState{}, false, err
	}
	st := WifiState{LastStamp: w.LastStamp, Current: Network{SSID: w.Current.SSID, Password: matextras.Password(w.Current.Password)}}
	if w.Pending != nil {
		st.Pending = &WifiPending{
			Offer:     Network{SSID: w.Pending.Offer.SSID, Password: matextras.Password(w.Pending.Offer.Password)},
			Stamps:    matextras.Stamps{Last: w.Pending.LastStamp, Sent: w.Pending.Sent},
			StartedAt: normTime(w.Pending.StartedAt), ExpiresAt: normTime(w.Pending.ExpiresAt),
		}
	}
	if w.Last != nil {
		st.Last = &WifiOutcome{
			At: normTime(w.Last.At), Kind: w.Last.Kind, Status: w.Last.Status,
			JoinCode: w.Last.JoinCode, DHCPCode: w.Last.DHCPCode, TS: w.Last.TS,
		}
	}
	return st, true, nil
}

func (s *SQL) SaveWifiState(ctx context.Context, deviceID int64, state WifiState) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockDevice(ctx, tx, deviceID); err != nil {
			return err
		}
		w := wifiStateWire{LastStamp: state.LastStamp, Current: networkWire{SSID: state.Current.SSID, Password: string(state.Current.Password)}}
		if state.Pending != nil {
			w.Pending = &wifiPendingWire{
				Offer:     networkWire{SSID: state.Pending.Offer.SSID, Password: string(state.Pending.Offer.Password)},
				LastStamp: state.Pending.Stamps.Last, Sent: state.Pending.Stamps.Sent,
				StartedAt: utc(state.Pending.StartedAt), ExpiresAt: utc(state.Pending.ExpiresAt),
			}
		}
		if state.Last != nil {
			w.Last = &wifiOutcomeWire{
				At: utc(state.Last.At), Kind: state.Last.Kind, Status: state.Last.Status,
				JoinCode: state.Last.JoinCode, DHCPCode: state.Last.DHCPCode, TS: state.Last.TS,
			}
		}
		data, err := s.sealJSON(wifiStateContext(deviceID), w)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO wsm02_wifi_state (device_id, data, updated_at) "+
			"VALUES (?, ?, ?) ON CONFLICT (device_id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at",
			deviceID, data, time.Now().UTC())
		return err
	})
}

func (s *SQL) KeyState(ctx context.Context, deviceID int64) (KeyState, bool, error) {
	var row keyStateRow
	if err := s.db.NewSelect().Model(&row).Where("device_id = ?", deviceID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return KeyState{}, false, nil
		}
		return KeyState{}, false, err
	}
	var w keyStateWire
	if err := s.openJSON(keyStateContext(deviceID), row.Data, &w); err != nil {
		return KeyState{}, false, err
	}
	cur, err := parseStoredKey(w.Current)
	if err != nil {
		return KeyState{}, false, err
	}
	st := KeyState{LastStamp: w.LastStamp, Current: cur}
	if w.Pending != nil {
		k, err := parseStoredKey(w.Pending.NewKey)
		if err != nil {
			return KeyState{}, false, err
		}
		st.Pending = &KeyPending{
			NewKey: k, Stamps: matextras.Stamps{Last: w.Pending.LastStamp, Sent: w.Pending.Sent},
			StartedAt: normTime(w.Pending.StartedAt), ExpiresAt: normTime(w.Pending.ExpiresAt),
		}
	}
	if w.Last != nil {
		st.Last = &KeyOutcome{
			At: normTime(w.Last.At), Kind: w.Last.Kind, Status: w.Last.Status,
			TS: w.Last.TS, Terminal: w.Last.Terminal,
		}
	}
	return st, true, nil
}

func (s *SQL) SaveKeyState(ctx context.Context, deviceID int64, state KeyState) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockDevice(ctx, tx, deviceID); err != nil {
			return err
		}
		w := keyStateWire{LastStamp: state.LastStamp, Current: keyText(state.Current)}
		if state.Pending != nil {
			w.Pending = &keyPendingWire{
				NewKey: keyText(state.Pending.NewKey), LastStamp: state.Pending.Stamps.Last, Sent: state.Pending.Stamps.Sent,
				StartedAt: utc(state.Pending.StartedAt), ExpiresAt: utc(state.Pending.ExpiresAt),
			}
		}
		if state.Last != nil {
			w.Last = &keyOutcomeWire{
				At: utc(state.Last.At), Kind: state.Last.Kind, Status: state.Last.Status,
				TS: state.Last.TS, Terminal: state.Last.Terminal,
			}
		}
		data, err := s.sealJSON(keyStateContext(deviceID), w)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO wsm02_key_state (device_id, data, updated_at) "+
			"VALUES (?, ?, ?) ON CONFLICT (device_id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at",
			deviceID, data, time.Now().UTC())
		return err
	})
}

func (s *SQL) Calibration(ctx context.Context, deviceID int64) (Calibration, bool, error) {
	var row calibrationRow
	if err := s.db.NewSelect().Model(&row).Where("device_id = ?", deviceID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Calibration{}, false, nil
		}
		return Calibration{}, false, err
	}
	if row.EntryLimit < 0 || row.EntryLimit > 65535 || row.ScoreLimit < 0 || row.ScoreLimit > 65535 ||
		row.ExitTicks < 0 || row.ExitTicks > 255 || row.PartnerRatio < 0 || row.PartnerRatio > 255 ||
		row.PartnerWeight < 0 || row.PartnerWeight > 255 {
		return Calibration{}, false, errors.New("wsm02: calibration value out of range")
	}
	return Calibration{
		Enabled: row.Enabled,
		Limits: matextras.Limits{
			Entry: uint16(row.EntryLimit), Score: uint16(row.ScoreLimit), ExitTicks: uint8(row.ExitTicks),
			PartnerRatio: uint8(row.PartnerRatio), PartnerWeight: uint8(row.PartnerWeight),
		},
	}, true, nil
}

func (s *SQL) SetCalibration(ctx context.Context, deviceID int64, c Calibration) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockDevice(ctx, tx, deviceID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO wsm02_calibration (device_id, enabled, entry_limit, score_limit, "+
			"exit_ticks, partner_ratio, partner_weight, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) "+
			"ON CONFLICT (device_id) DO UPDATE SET enabled = excluded.enabled, entry_limit = excluded.entry_limit, "+
			"score_limit = excluded.score_limit, exit_ticks = excluded.exit_ticks, partner_ratio = excluded.partner_ratio, "+
			"partner_weight = excluded.partner_weight, updated_at = excluded.updated_at",
			deviceID, c.Enabled, int(c.Limits.Entry), int(c.Limits.Score), int(c.Limits.ExitTicks),
			int(c.Limits.PartnerRatio), int(c.Limits.PartnerWeight), time.Now().UTC())
		return err
	})
}

func validClip(c Clip) bool {
	return c.ID != "" && len(c.ID) <= 64 && c.DeviceID > 0 && !c.Start.IsZero() && !c.ReceivedAt.IsZero() &&
		!c.ExpiresAt.IsZero() && c.ExpiresAt.After(c.ReceivedAt) && c.Duration >= 0 && c.Samples >= 0 && c.SampleRate > 0
}

func (s *SQL) AddClip(ctx context.Context, c Clip) error {
	if !validClip(c) {
		return ErrBadClip
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockDevice(ctx, tx, c.DeviceID); err != nil {
			return err
		}
		if _, err := tx.NewDelete().Model((*clipRow)(nil)).
			Where("device_id = ?", c.DeviceID).Where("expires_at <= ?", utc(c.ReceivedAt)).Exec(ctx); err != nil {
			return err
		}
		var n struct {
			N int64 `bun:"n"`
		}
		if err := tx.NewSelect().Model((*clipRow)(nil)).ColumnExpr("COUNT(*) AS n").
			Where("device_id = ?", c.DeviceID).Scan(ctx, &n); err != nil {
			return err
		}
		if n.N >= matextras.MaxClipsPerMat {
			return ErrTooManyClips
		}
		data, err := s.sealJSON(clipContext(c.ID), clipWire{
			Start: utc(c.Start), ReceivedAt: utc(c.ReceivedAt), Duration: c.Duration, SampleRate: c.SampleRate,
			Samples: c.Samples, Shift: c.Shift, Aborted: c.Aborted,
		})
		if err != nil {
			return err
		}
		_, err = tx.NewInsert().Model(&clipRow{
			ClipID: c.ID, DeviceID: c.DeviceID, ExpiresAt: utc(c.ExpiresAt), Data: data,
		}).Exec(ctx)
		if err != nil {
			dup, qerr := tx.NewSelect().Model((*clipRow)(nil)).Where("clip_id = ?", c.ID).Exists(ctx)
			if qerr == nil && dup {
				return ErrDuplicate
			}
			return err
		}
		return nil
	})
}

func (s *SQL) openClip(row clipRow) (Clip, error) {
	var w clipWire
	if err := s.openJSON(clipContext(row.ClipID), row.Data, &w); err != nil {
		return Clip{}, err
	}
	return Clip{
		ID: row.ClipID, DeviceID: row.DeviceID, Start: normTime(w.Start), ReceivedAt: normTime(w.ReceivedAt),
		ExpiresAt: utc(row.ExpiresAt), Duration: w.Duration, SampleRate: w.SampleRate, Samples: w.Samples,
		Shift: w.Shift, Aborted: w.Aborted,
	}, nil
}

func (s *SQL) Clips(ctx context.Context, deviceID int64) ([]Clip, error) {
	var rows []clipRow
	if err := s.db.NewSelect().Model(&rows).Where("device_id = ?", deviceID).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]Clip, len(rows))
	for i, row := range rows {
		c, err := s.openClip(row)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ReceivedAt.Equal(out[j].ReceivedAt) {
			return out[i].ReceivedAt.Before(out[j].ReceivedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *SQL) Clip(ctx context.Context, clipID string) (Clip, error) {
	var row clipRow
	if err := s.db.NewSelect().Model(&row).Where("clip_id = ?", clipID).Scan(ctx); err != nil {
		return Clip{}, notFound(err)
	}
	return s.openClip(row)
}

func (s *SQL) DeleteClip(ctx context.Context, deviceID int64, clipID string) error {
	return one(s.db.NewDelete().Model((*clipRow)(nil)).
		Where("device_id = ?", deviceID).Where("clip_id = ?", clipID).Exec(ctx))
}

func (s *SQL) PurgeExtras(ctx context.Context, now time.Time, batch int) (int64, error) {
	if batch <= 0 {
		return 0, nil
	}
	var total int64
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		statements := []struct {
			sql  string
			args []any
		}{
			{"DELETE FROM wsm02_commands WHERE (device_id, kind) IN (SELECT device_id, kind FROM wsm02_commands WHERE expires_at <= ? ORDER BY expires_at ASC LIMIT ?)",
				[]any{utc(now), batch}},
			{"DELETE FROM wsm02_sleep_transitions WHERE transition_id IN (SELECT transition_id FROM wsm02_sleep_transitions WHERE created_at <= ? ORDER BY created_at ASC LIMIT ?)",
				[]any{utc(now.Add(-TransitionRetention)), batch}},
			{"DELETE FROM wsm02_clips WHERE clip_id IN (SELECT clip_id FROM wsm02_clips WHERE expires_at <= ? ORDER BY expires_at ASC LIMIT ?)",
				[]any{utc(now), batch}},
		}
		for _, st := range statements {
			res, err := tx.ExecContext(ctx, st.sql, st.args...)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			total += n
		}
		return nil
	})
	return total, err
}
