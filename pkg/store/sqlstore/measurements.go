package sqlstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// ---- measurements: every measure group of a source ----

func (s *BodyStore) sealMeasurement(r *measurementRow) error {
	r.RowUID = newRowUID()
	raw, err := json.Marshal(r.Vals)
	if err != nil {
		return err
	}
	r.Data = sealWith(s.cipher, string(raw), measurementContext(r.UserID, r.RowUID))
	return nil
}

func (s *BodyStore) measurementModel(r *measurementRow) (models.Measurement, error) {
	plain, err := openWith(s.cipher, r.Data, measurementContext(r.UserID, r.RowUID))
	if err != nil {
		return models.Measurement{}, fmt.Errorf("measurement %d: %w", r.ID, err)
	}
	var v measurementValues
	if err := json.Unmarshal([]byte(plain), &v); err != nil {
		return models.Measurement{}, fmt.Errorf("measurement %d: %w", r.ID, err)
	}
	if v.Values == nil {
		v.Values = map[string]float64{}
	}
	return models.Measurement{
		ID: r.ID, UserID: r.UserID, MeasuredAt: r.MeasuredAt.UTC(), Source: r.Source, Method: r.Method,
		Kind: r.Kind, ExternalID: r.ExternalID, Values: v.Values, Meta: v.Meta, Device: v.Device,
		Timezone: v.Timezone, Attrib: v.Attrib, Raw: v.Raw, CreatedAt: r.CreatedAt,
	}, nil
}

func (s *BodyStore) measurementModels(rows []measurementRow) ([]models.Measurement, error) {
	out := make([]models.Measurement, 0, len(rows))
	for i := range rows {
		m, err := s.measurementModel(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// UpsertMeasurements inserts measurements and updates the ones whose (user, source, external_id)
// exists. When one external id comes twice in a call, the last wins.
func (s *BodyStore) UpsertMeasurements(ctx context.Context, userID int64, ms []models.Measurement) (int, error) {
	return s.UpsertMeasurementsOnDevice(ctx, userID, "", ms)
}

// UpsertMeasurementsOnDevice is UpsertMeasurements for groups taken on a shared device; an update
// keeps the device reference it has when deviceRef is empty.
func (s *BodyStore) UpsertMeasurementsOnDevice(ctx context.Context, userID int64, deviceRef string, ms []models.Measurement) (int, error) {
	last := map[[2]string]int{} // (source, external id) -> index of the row to keep
	rows := make([]measurementRow, 0, len(ms))
	for i := range ms {
		m := &ms[i]
		switch {
		case m.MeasuredAt.IsZero():
			return 0, fmt.Errorf("%w: measured_at is required", store.ErrInvalid)
		case m.Source == "" || m.ExternalID == "":
			return 0, fmt.Errorf("%w: source and external_id are required", store.ErrInvalid)
		case m.Kind == "" || m.Method == "":
			return 0, fmt.Errorf("%w: kind and method are required", store.ErrInvalid)
		}
		row := measurementRow{
			UserID: userID, MeasuredAt: m.MeasuredAt.UTC(), Source: m.Source, Method: m.Method, Kind: m.Kind,
			ExternalID: m.ExternalID, CreatedAt: now(), DeviceRef: nilIfEmpty(deviceRef), Vals: measurementValues{Values: m.Values, Meta: m.Meta, Device: m.Device, Timezone: m.Timezone, Attrib: m.Attrib, Raw: m.Raw},
		}
		k := [2]string{m.Source, m.ExternalID}
		if at, ok := last[k]; ok {
			rows[at] = row
			continue
		}
		last[k] = len(rows)
		rows = append(rows, row)
	}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for i := range rows {
			if err := s.sealMeasurement(&rows[i]); err != nil {
				return err
			}
		}
		for start := 0; start < len(rows); start += upsertChunk {
			chunk := rows[start:min(start+upsertChunk, len(rows))]
			if _, err := tx.NewInsert().Model(&chunk).Returning("NULL").
				On("CONFLICT (user_id, source, external_id) DO UPDATE").
				Set("measured_at = EXCLUDED.measured_at").
				Set("method = EXCLUDED.method").
				Set("kind = EXCLUDED.kind").
				Set("row_uid = EXCLUDED.row_uid").
				Set("device_ref = COALESCE(EXCLUDED.device_ref, measurement_row.device_ref)").
				Set("data = EXCLUDED.data").Exec(ctx); err != nil {
				return err
			}
		}
		if len(rows) == 0 {
			return nil
		}
		return bumpBodyVersion(ctx, tx, userID)
	})
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

// ListMeasurements returns all of a user's measurements, newest first.
func (s *BodyStore) ListMeasurements(ctx context.Context, userID int64) ([]models.Measurement, error) {
	var rows []measurementRow
	if err := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID).
		OrderExpr("measured_at DESC, id DESC").Scan(ctx); err != nil {
		return nil, err
	}
	return s.measurementModels(rows)
}

// ListMeasurementsPage lists one page of a kind ("" for every kind). The cursor is non-nil when
// there are older measurements.
func (s *BodyStore) ListMeasurementsPage(ctx context.Context, userID int64, kind string, f store.ListFilter) ([]models.Measurement, *store.Cursor, error) {
	var rows []measurementRow
	q := s.db.NewSelect().Model(&rows)
	if kind != "" {
		q = q.Where("kind = ?", kind)
	}
	if err := window(q, userID, f).Scan(ctx); err != nil {
		return nil, nil, err
	}
	var next *store.Cursor
	if f.Limit > 0 && len(rows) > f.Limit {
		rows = rows[:f.Limit]
		last := rows[len(rows)-1]
		next = &store.Cursor{MeasuredAt: last.MeasuredAt.UTC(), ID: last.ID}
	}
	out, err := s.measurementModels(rows)
	if err != nil {
		return nil, nil, err
	}
	return out, next, nil
}

// MeasurementsForReconcile returns what an import needs to know about a user's measurements: those
// of source inside the window of f (only Since and Until count; with neither, none) and those of
// source with one of the external ids, wherever they lie. One that is both comes once.
func (s *BodyStore) MeasurementsForReconcile(ctx context.Context, userID int64, f store.ListFilter, source string, externalIDs []string) ([]models.Measurement, error) {
	var rows []measurementRow
	have := map[int64]bool{}
	if !f.Since.IsZero() || !f.Until.IsZero() {
		q := s.db.NewSelect().Model(&rows).Where("source = ?", source)
		if err := window(q, userID, store.ListFilter{Since: f.Since, Until: f.Until}).Scan(ctx); err != nil {
			return nil, err
		}
		for _, r := range rows {
			have[r.ID] = true
		}
	}
	for start := 0; start < len(externalIDs); start += upsertChunk {
		var more []measurementRow
		if err := s.db.NewSelect().Model(&more).Where("user_id = ?", userID).Where("source = ?", source).
			Where("external_id IN (?)", bun.In(externalIDs[start:min(start+upsertChunk, len(externalIDs))])).Scan(ctx); err != nil {
			return nil, err
		}
		for _, r := range more {
			if !have[r.ID] {
				have[r.ID] = true
				rows = append(rows, r)
			}
		}
	}
	return s.measurementModels(rows)
}

// DeleteMeasurement deletes one of the user's measurements, or returns store.ErrNotFound.
func (s *BodyStore) DeleteMeasurement(ctx context.Context, userID, id int64) error {
	return s.deleteOwned(ctx, (*measurementRow)(nil), userID, id)
}

// DeleteMeasurements deletes the user's measurements with these ids in one transaction and returns
// how many there were. The body version grows once, and only when something was deleted.
func (s *BodyStore) DeleteMeasurements(ctx context.Context, userID int64, ids []int64) (int, error) {
	var deleted int
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		deleted = 0 // the transaction may be run again
		for start := 0; start < len(ids); start += upsertChunk {
			res, err := tx.NewDelete().Model((*measurementRow)(nil)).Where("user_id = ?", userID).
				Where("id IN (?)", bun.In(ids[start:min(start+upsertChunk, len(ids))])).Exec(ctx)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			deleted += int(n)
		}
		if deleted == 0 {
			return nil
		}
		return bumpBodyVersion(ctx, tx, userID)
	})
	return deleted, err
}
