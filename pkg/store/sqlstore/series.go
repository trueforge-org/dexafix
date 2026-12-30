package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// ---- series: the signal of an ECG, the heart rate of a day ----

// seriesChunk is how many series one INSERT carries: an ECG is up to a few hundred kilobytes.
const seriesChunk = 50

// Limits of the device reference of a series, the same as the body service checks.
const (
	maxSeriesDeviceText = 128
	maxSeriesModelID    = 1 << 32
)

// seriesDeviceOK checks the device reference of a series: nil is acceptable, text fields are short
// and model_id, when present, is in range.
func seriesDeviceOK(d *models.DeviceRef) bool {
	if d == nil {
		return true
	}
	if len(d.ID) > maxSeriesDeviceText || len(d.Model) > maxSeriesDeviceText {
		return false
	}
	return d.ModelID == nil || (*d.ModelID >= 0 && *d.ModelID <= maxSeriesModelID)
}

func (s *BodyStore) sealSeries(r *seriesRow) error {
	r.RowUID = newRowUID()
	raw, err := json.Marshal(r.Vals)
	if err != nil {
		return err
	}
	r.Data = sealWith(s.cipher, string(raw), seriesContext(r.UserID, r.RowUID))
	return nil
}

// seriesModel reads a row. The samples are returned only when withSamples is set: a list keeps the
// description of a recording (its values, frequency and position) without the signal.
func (s *BodyStore) seriesModel(r *seriesRow, withSamples bool) (models.Series, error) {
	out := models.Series{
		ID: r.ID, UserID: r.UserID, Source: r.Source, Kind: r.Kind, ExternalID: r.ExternalID,
		MeasuredAt: r.MeasuredAt.UTC(), N: r.N, CreatedAt: r.CreatedAt,
	}
	plain, err := openWith(s.cipher, r.Data, seriesContext(r.UserID, r.RowUID))
	if err != nil {
		return models.Series{}, fmt.Errorf("series %d: %w", r.ID, err)
	}
	var v seriesValues
	if err := json.Unmarshal([]byte(plain), &v); err != nil {
		return models.Series{}, fmt.Errorf("series %d: %w", r.ID, err)
	}
	out.SamplingHz, out.WearPosition, out.Channel, out.Device, out.Values = v.SamplingHz, v.WearPosition, v.Channel, v.Device, v.Values
	if withSamples {
		out.Samples, out.Points = v.Samples, v.Points
	}
	return out, nil
}

// seriesRows checks series and builds their rows. When one key comes twice in a call, the last
// wins.
func seriesRows(userID int64, ss []models.Series) ([]seriesRow, error) {
	last := map[[3]string]int{}
	rows := make([]seriesRow, 0, len(ss))
	for i := range ss {
		x := &ss[i]
		switch {
		case x.MeasuredAt.IsZero():
			return nil, fmt.Errorf("%w: measured_at is required", store.ErrInvalid)
		case x.Source == "" || x.ExternalID == "":
			return nil, fmt.Errorf("%w: source and external_id are required", store.ErrInvalid)
		case !models.ValidSeriesKind(x.Kind):
			return nil, fmt.Errorf("%w: unknown kind %q", store.ErrInvalid, x.Kind)
		case x.Channel < 0 || x.Channel > models.MaxSeriesChannels:
			return nil, fmt.Errorf("%w: channel must be between 0 and %d", store.ErrInvalid, models.MaxSeriesChannels)
		case !seriesDeviceOK(x.Device):
			return nil, fmt.Errorf("%w: the device is out of range", store.ErrInvalid)
		}
		row := seriesRow{
			UserID: userID, Source: x.Source, Kind: x.Kind, ExternalID: x.ExternalID, MeasuredAt: x.MeasuredAt.UTC(),
			N: x.SeriesSamples(), CreatedAt: now(),
			Vals: seriesValues{SamplingHz: x.SamplingHz, WearPosition: x.WearPosition, Channel: x.Channel, Device: x.Device, Values: x.Values, Samples: x.Samples, Points: x.Points},
		}
		k := [3]string{x.Source, x.Kind, x.ExternalID}
		if at, ok := last[k]; ok {
			rows[at] = row
			continue
		}
		last[k] = len(rows)
		rows = append(rows, row)
	}
	return rows, nil
}

// upsertSeriesTx seals series rows and inserts them in a transaction, replacing the ones whose
// (user, source, kind, external_id) exists.
func (s *BodyStore) upsertSeriesTx(ctx context.Context, tx bun.Tx, rows []seriesRow) error {
	for i := range rows {
		if err := s.sealSeries(&rows[i]); err != nil {
			return err
		}
	}
	for start := 0; start < len(rows); start += seriesChunk {
		chunk := rows[start:min(start+seriesChunk, len(rows))]
		if _, err := tx.NewInsert().Model(&chunk).Returning("NULL").
			On("CONFLICT (user_id, source, kind, external_id) DO UPDATE").
			Set("measured_at = EXCLUDED.measured_at").
			Set("n = EXCLUDED.n").
			Set("row_uid = EXCLUDED.row_uid").
			Set("data = EXCLUDED.data").Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// UpsertSeries inserts series and replaces the ones whose (user, source, kind, external_id) exists.
// When one key comes twice in a call, the last wins. The body version does not move: no estimate
// uses a series.
func (s *BodyStore) UpsertSeries(ctx context.Context, userID int64, ss []models.Series) (int, error) {
	rows, err := seriesRows(userID, ss)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return s.upsertSeriesTx(ctx, tx, rows)
	})
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

// SeriesExternalIDs lists the external ids of the user's series of a source and kind.
func (s *BodyStore) SeriesExternalIDs(ctx context.Context, userID int64, source, kind string) ([]string, error) {
	var ids []string
	err := s.db.NewSelect().Model((*seriesRow)(nil)).Column("external_id").
		Where("user_id = ?", userID).Where("source = ?", source).Where("kind = ?", kind).
		OrderExpr("external_id").Scan(ctx, &ids)
	return ids, err
}

// ListSeriesPage lists one page of a kind, newest first, without the samples.
func (s *BodyStore) ListSeriesPage(ctx context.Context, userID int64, kind string, f store.ListFilter) ([]models.Series, *store.Cursor, error) {
	var rows []seriesRow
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
	out := make([]models.Series, 0, len(rows))
	for i := range rows {
		x, err := s.seriesModel(&rows[i], false)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, x)
	}
	return out, next, nil
}

// GetSeries returns one of the user's series with its samples.
func (s *BodyStore) GetSeries(ctx context.Context, userID, id int64) (models.Series, error) {
	var row seriesRow
	err := s.db.NewSelect().Model(&row).Where("id = ?", id).Where("user_id = ?", userID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Series{}, store.ErrNotFound
	}
	if err != nil {
		return models.Series{}, err
	}
	return s.seriesModel(&row, true)
}

// DeleteSeries deletes one of the user's series, or returns store.ErrNotFound. Like an upsert, it
// leaves the body version alone.
func (s *BodyStore) DeleteSeries(ctx context.Context, userID, id int64) error {
	res, err := s.db.NewDelete().Model((*seriesRow)(nil)).Where("id = ?", id).Where("user_id = ?", userID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}
