package yowstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/uptrace/bun"
)

// MaxECGResultsPerScale bounds how many staged ECG results (/measure action=store accepts whose
// /v2/signal may not have arrived yet) one scale keeps, so that an attacker who keeps calling
// /measure with new (claimed user, time) tuples cannot grow the table without bound: the oldest go
// first, the same way yow_login_codes and unattributed_readings are capped.
const MaxECGResultsPerScale = 64

type ecgResultRow struct {
	bun.BaseModel `bun:"table:yow_ecg_results"`

	ID               int64     `bun:"id,pk,autoincrement"`
	DeviceID         int64     `bun:"device_id"`
	ClaimedUserID    int64     `bun:"claimed_user_id"`
	MeasTime         int64     `bun:"meas_time"`
	ResolvedUserID   int64     `bun:"resolved_user_id"`
	UntrustedTime    bool      `bun:"untrusted_time"`
	Reason           string    `bun:"reason"`
	Candidates       string    `bun:"candidates"`
	ValuesJSON       string    `bun:"values_json"`
	RawJSON          string    `bun:"raw_json"`
	CreatedAt        time.Time `bun:"created_at"`
	SignalReceivedAt time.Time `bun:"signal_received_at,nullzero"`
}

func ecgValuesContext(deviceID, claimedUserID, measTime int64) string {
	return fmt.Sprintf("yow_ecg_results.values:%d:%d:%d", deviceID, claimedUserID, measTime)
}

func ecgRawContext(deviceID, claimedUserID, measTime int64) string {
	return fmt.Sprintf("yow_ecg_results.raw:%d:%d:%d", deviceID, claimedUserID, measTime)
}

func encodeInt64s(ids []int64) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(out, ",")
}

func decodeInt64s(s string) []int64 {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		if n, err := strconv.ParseInt(p, 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (s *SQL) ecgResultModel(r *ecgResultRow) (ECGResult, error) {
	valuesPlain, err := s.open(ecgValuesContext(r.DeviceID, r.ClaimedUserID, r.MeasTime), r.ValuesJSON)
	if err != nil {
		return ECGResult{}, fmt.Errorf("ecg result %d: %w", r.ID, err)
	}
	rawPlain, err := s.open(ecgRawContext(r.DeviceID, r.ClaimedUserID, r.MeasTime), r.RawJSON)
	if err != nil {
		return ECGResult{}, fmt.Errorf("ecg result %d: %w", r.ID, err)
	}
	var values map[string]float64
	if valuesPlain != "" {
		if err := json.Unmarshal([]byte(valuesPlain), &values); err != nil {
			return ECGResult{}, fmt.Errorf("ecg result %d: %w", r.ID, err)
		}
	}
	return ECGResult{
		ID: r.ID, DeviceID: r.DeviceID, ClaimedUserID: r.ClaimedUserID, MeasTime: r.MeasTime,
		ResolvedUserID: r.ResolvedUserID, UntrustedTime: r.UntrustedTime, Reason: r.Reason,
		Candidates: decodeInt64s(r.Candidates), Values: values, Raw: json.RawMessage(rawPlain),
		CreatedAt: utc(r.CreatedAt), SignalReceivedAt: utc(r.SignalReceivedAt),
	}, nil
}

// StageECGResult implements Registry (see its doc): an insert that is skipped on conflict, then read
// back, so that the attribution a concurrent or later call sees is always the first one frozen.
func (s *SQL) StageECGResult(ctx context.Context, in ECGResult) (ECGResult, bool, error) {
	valuesRaw, err := json.Marshal(in.Values)
	if err != nil {
		return ECGResult{}, false, err
	}
	row := ecgResultRow{
		DeviceID: in.DeviceID, ClaimedUserID: in.ClaimedUserID, MeasTime: in.MeasTime,
		ResolvedUserID: in.ResolvedUserID, UntrustedTime: in.UntrustedTime, Reason: in.Reason,
		Candidates: encodeInt64s(in.Candidates),
		ValuesJSON: s.seal(ecgValuesContext(in.DeviceID, in.ClaimedUserID, in.MeasTime), string(valuesRaw)),
		RawJSON:    s.seal(ecgRawContext(in.DeviceID, in.ClaimedUserID, in.MeasTime), string(in.Raw)),
		CreatedAt:  time.Now().UTC(),
	}
	var created bool
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewInsert().Model(&row).Returning("id").
			On("CONFLICT (device_id, claimed_user_id, meas_time) DO NOTHING").Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			created = true
			// The oldest beyond the cap go: the subquery is NULL (nothing deleted) while there are
			// fewer, as InsertUnattributed does for a device's groups.
			_, err := tx.ExecContext(ctx, `DELETE FROM yow_ecg_results WHERE device_id = ? AND id <= (
				SELECT id FROM yow_ecg_results WHERE device_id = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`,
				in.DeviceID, in.DeviceID, MaxECGResultsPerScale-1)
			return err
		}
		return tx.NewSelect().Model(&row).Where("device_id = ?", in.DeviceID).
			Where("claimed_user_id = ?", in.ClaimedUserID).Where("meas_time = ?", in.MeasTime).Scan(ctx)
	})
	if err != nil {
		return ECGResult{}, false, err
	}
	out, err := s.ecgResultModel(&row)
	return out, created, err
}

func (s *SQL) ECGResultByGrpID(ctx context.Context, deviceID, grpid int64) (ECGResult, error) {
	var row ecgResultRow
	if err := s.db.NewSelect().Model(&row).Where("id = ?", grpid).Where("device_id = ?", deviceID).Scan(ctx); err != nil {
		return ECGResult{}, notFound(err)
	}
	return s.ecgResultModel(&row)
}

func (s *SQL) MarkECGSignalReceived(ctx context.Context, deviceID, id int64, at time.Time) error {
	return one(s.db.NewUpdate().Model((*ecgResultRow)(nil)).Set("signal_received_at = ?", utc(at)).
		Where("id = ?", id).Where("device_id = ?", deviceID).Exec(ctx))
}

func (s *SQL) DeleteECGResult(ctx context.Context, deviceID, id int64) error {
	_, err := s.db.NewDelete().Model((*ecgResultRow)(nil)).Where("id = ?", id).Where("device_id = ?", deviceID).Exec(ctx)
	return err
}
