package sqlstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// ---- devices: what a source says the user has linked ----

func (s *BodyStore) sealDevice(r *deviceRow) error {
	r.RowUID = newRowUID()
	raw, err := json.Marshal(r.Vals)
	if err != nil {
		return err
	}
	r.Data = sealWith(s.cipher, string(raw), deviceContext(r.UserID, r.RowUID))
	return nil
}

func (s *BodyStore) deviceModel(r *deviceRow) (models.Device, error) {
	plain, err := openWith(s.cipher, r.Data, deviceContext(r.UserID, r.RowUID))
	if err != nil {
		return models.Device{}, fmt.Errorf("device %d: %w", r.ID, err)
	}
	var v deviceValues
	if err := json.Unmarshal([]byte(plain), &v); err != nil {
		return models.Device{}, fmt.Errorf("device %d: %w", r.ID, err)
	}
	return models.Device{
		ID: r.ID, UserID: r.UserID, Source: r.Source, ExternalID: r.ExternalID,
		Type: v.Type, Model: v.Model, ModelID: v.ModelID, Battery: v.Battery, Firmware: v.Firmware, Timezone: v.Timezone,
		FirstSession: v.FirstSession, LastSession: v.LastSession, LastSeen: r.LastSeen.UTC(), CreatedAt: r.CreatedAt,
	}, nil
}

// UpsertDevices inserts the devices of a source and updates the ones whose (user, source,
// external_id) exists; the last of one external id in a call wins. A device is never deleted by an
// import: the source lists only what is linked now, and older measurements still point at the rest.
func (s *BodyStore) UpsertDevices(ctx context.Context, userID int64, ds []models.Device) (int, error) {
	last := map[[2]string]int{}
	rows := make([]deviceRow, 0, len(ds))
	for i := range ds {
		d := &ds[i]
		if d.Source == "" || d.ExternalID == "" {
			return 0, fmt.Errorf("%w: source and external_id are required", store.ErrInvalid)
		}
		seen := d.LastSeen
		if seen.IsZero() {
			seen = now()
		}
		row := deviceRow{
			UserID: userID, Source: d.Source, ExternalID: d.ExternalID, LastSeen: seen.UTC(), CreatedAt: now(),
			Vals: deviceValues{Type: d.Type, Model: d.Model, ModelID: d.ModelID, Battery: d.Battery, Firmware: d.Firmware,
				Timezone: d.Timezone, FirstSession: d.FirstSession, LastSession: d.LastSession},
		}
		k := [2]string{d.Source, d.ExternalID}
		if at, ok := last[k]; ok {
			rows[at] = row
			continue
		}
		last[k] = len(rows)
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for i := range rows {
			if err := s.sealDevice(&rows[i]); err != nil {
				return err
			}
		}
		_, err := tx.NewInsert().Model(&rows).Returning("NULL").
			On("CONFLICT (user_id, source, external_id) DO UPDATE").
			Set("last_seen = EXCLUDED.last_seen").
			Set("row_uid = EXCLUDED.row_uid").
			Set("data = EXCLUDED.data").Exec(ctx)
		return err // no change of the body version: devices do not enter any estimate
	})
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

// ListDevices returns the user's devices, the ones seen most recently first.
func (s *BodyStore) ListDevices(ctx context.Context, userID int64) ([]models.Device, error) {
	var rows []deviceRow
	if err := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID).OrderExpr("last_seen DESC, id DESC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.Device, 0, len(rows))
	for i := range rows {
		d, err := s.deviceModel(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}
