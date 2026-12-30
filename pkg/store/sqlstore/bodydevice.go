package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// ---- shared devices: the readings taken on one, moving them, and the ones nobody owns yet ----

// unattributedRow is a group of a shared device that no user owns. scale_ref is the device reference,
// never a person; the group is one JSON document in data, sealed with the body key.
type unattributedRow struct {
	bun.BaseModel `bun:"table:unattributed_readings"`

	ID            int64     `bun:"id,pk,autoincrement"`
	ScaleRef      string    `bun:"scale_ref"`
	ExternalID    *string   `bun:"external_id"` // what a resend of the same group is known by
	MeasuredAt    time.Time `bun:"measured_at"`
	UntrustedTime bool      `bun:"untrusted_time"`
	CreatedAt     time.Time `bun:"created_at"`
	RowUID        string    `bun:"row_uid"`
	Data          string    `bun:"data"`
}

// unattributedContext names the row a value is sealed for, so a value copied into another row does
// not open.
func unattributedContext(scaleRef, rowUID string) string {
	return fmt.Sprintf("unattributed:%s:%s", scaleRef, rowUID)
}

func (s *BodyStore) unattributedModel(r *unattributedRow) (models.UnattributedReading, error) {
	plain, err := openWith(s.cipher, r.Data, unattributedContext(r.ScaleRef, r.RowUID))
	if err != nil {
		return models.UnattributedReading{}, fmt.Errorf("unattributed reading %d: %w", r.ID, err)
	}
	var g models.UnattributedGroup
	if err := json.Unmarshal([]byte(plain), &g); err != nil {
		return models.UnattributedReading{}, fmt.Errorf("unattributed reading %d: %w", r.ID, err)
	}
	return models.UnattributedReading{
		ID: r.ID, ScaleRef: r.ScaleRef, MeasuredAt: r.MeasuredAt.UTC(), UntrustedTime: r.UntrustedTime,
		CreatedAt: r.CreatedAt.UTC(), Group: g,
	}, nil
}

// InsertUnattributed stores a group nobody owns yet and drops the oldest ones of that device beyond
// store.MaxUnattributedPerScale, in one transaction.
func (s *BodyStore) InsertUnattributed(ctx context.Context, scaleRef string, g models.UnattributedGroup, measuredAt time.Time, untrusted bool) (int64, error) {
	if scaleRef == "" || measuredAt.IsZero() {
		return 0, fmt.Errorf("%w: a device and a time are required", store.ErrInvalid)
	}
	var id int64
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) (err error) {
		id, err = s.insertUnattributedTx(ctx, tx, scaleRef, g, measuredAt, untrusted)
		return err
	})
	return id, err
}

func (s *BodyStore) insertUnattributedTx(ctx context.Context, tx bun.Tx, scaleRef string, g models.UnattributedGroup, measuredAt time.Time, untrusted bool) (int64, error) {
	raw, err := json.Marshal(g)
	if err != nil {
		return 0, err
	}
	row := unattributedRow{ScaleRef: scaleRef, MeasuredAt: measuredAt.UTC(), UntrustedTime: untrusted, CreatedAt: now(), RowUID: newRowUID()}
	row.Data = sealWith(s.cipher, string(raw), unattributedContext(scaleRef, row.RowUID))
	if ext := groupExternalID(g); ext != "" {
		row.ExternalID = &ext
	}
	// The same group again (a resend) replaces what is there and keeps its id and age.
	if _, err := tx.NewInsert().Model(&row).Returning("id").On("CONFLICT (scale_ref, external_id) DO UPDATE").
		Set("measured_at = EXCLUDED.measured_at").Set("untrusted_time = EXCLUDED.untrusted_time").
		Set("row_uid = EXCLUDED.row_uid").Set("data = EXCLUDED.data").Exec(ctx); err != nil {
		return 0, err
	}
	// The oldest beyond the cap go: everything up to the first id past the newest MaxUnattributed
	// ones (the subquery is NULL, and so nothing is deleted, while there are fewer).
	_, err = tx.ExecContext(ctx, `DELETE FROM unattributed_readings WHERE scale_ref = ? AND id <= (
		SELECT id FROM unattributed_readings WHERE scale_ref = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`,
		scaleRef, scaleRef, store.MaxUnattributedPerScale)
	return row.ID, err
}

// groupExternalID is the source's id of a group: the reading's, or its first measurement's or series'.
func groupExternalID(g models.UnattributedGroup) string {
	if g.Reading != nil && g.Reading.ExternalID != nil {
		return *g.Reading.ExternalID
	}
	if len(g.Measurements) > 0 {
		return g.Measurements[0].ExternalID
	}
	if len(g.Series) > 0 {
		return g.Series[0].ExternalID
	}
	return ""
}

// ListUnattributed lists the groups of one device, newest first.
func (s *BodyStore) ListUnattributed(ctx context.Context, scaleRef string, f store.ListFilter) ([]models.UnattributedReading, *store.Cursor, error) {
	var rows []unattributedRow
	q := s.db.NewSelect().Model(&rows).Where("scale_ref = ?", scaleRef)
	if err := keyset(q, f).Scan(ctx); err != nil {
		return nil, nil, err
	}
	var next *store.Cursor
	if f.Limit > 0 && len(rows) > f.Limit {
		rows = rows[:f.Limit]
		last := rows[len(rows)-1]
		next = &store.Cursor{MeasuredAt: last.MeasuredAt.UTC(), ID: last.ID}
	}
	out := make([]models.UnattributedReading, 0, len(rows))
	for i := range rows {
		m, err := s.unattributedModel(&rows[i])
		if err != nil {
			return nil, nil, err
		}
		out = append(out, m)
	}
	return out, next, nil
}

// keyset applies the paging of a ListFilter to a query on a table with measured_at and id (and no
// user column: the caller has already narrowed it down).
func keyset(q *bun.SelectQuery, f store.ListFilter) *bun.SelectQuery {
	if !f.Since.IsZero() {
		q = q.Where("measured_at >= ?", f.Since.UTC())
	}
	if !f.Until.IsZero() {
		q = q.Where("measured_at <= ?", f.Until.UTC())
	}
	if f.After != nil {
		q = q.Where("(measured_at < ? OR (measured_at = ? AND id < ?))", f.After.MeasuredAt.UTC(), f.After.MeasuredAt.UTC(), f.After.ID)
	}
	q = q.OrderExpr("measured_at DESC, id DESC")
	if f.Limit > 0 {
		q = q.Limit(int64(f.Limit) + 1)
	}
	return q
}

// GetUnattributed returns one group of the device.
func (s *BodyStore) GetUnattributed(ctx context.Context, scaleRef string, id int64) (models.UnattributedReading, error) {
	var row unattributedRow
	err := s.db.NewSelect().Model(&row).Where("id = ?", id).Where("scale_ref = ?", scaleRef).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return models.UnattributedReading{}, store.ErrNotFound
	}
	if err != nil {
		return models.UnattributedReading{}, err
	}
	return s.unattributedModel(&row)
}

// DeleteUnattributed removes one group of the device.
func (s *BodyStore) DeleteUnattributed(ctx context.Context, scaleRef string, id int64) error {
	res, err := s.db.NewDelete().Model((*unattributedRow)(nil)).Where("id = ?", id).Where("scale_ref = ?", scaleRef).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// PurgeUnattributed deletes the groups stored before cutoff.
func (s *BodyStore) PurgeUnattributed(ctx context.Context, cutoff time.Time) (int, error) {
	res, err := s.db.NewDelete().Model((*unattributedRow)(nil)).Where("created_at < ?", cutoff.UTC()).Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// onDevice requires every item to name the device; a matching item cannot authorize another.
func onDevice(g models.UnattributedGroup, deviceID string) bool {
	if deviceID == "" || (g.Reading == nil && len(g.Measurements) == 0 && len(g.Series) == 0) {
		return false
	}
	matches := func(d *models.DeviceRef) bool { return d != nil && d.ID == deviceID }
	if g.Reading != nil && !matches(g.Reading.Device) {
		return false
	}
	for _, m := range g.Measurements {
		if !matches(m.Device) {
			return false
		}
	}
	for _, x := range g.Series {
		if !matches(x.Device) {
			return false
		}
	}
	return true
}

// ClaimUnattributed moves a group into a user's readings in one transaction (see store.BodyStore).
func (s *BodyStore) ClaimUnattributed(ctx context.Context, scaleRef string, id int64, deviceID string, toUserID int64, athleteMode bool) (int64, error) {
	var newID int64
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var row unattributedRow
		err := tx.NewSelect().Model(&row).Where("id = ?", id).Where("scale_ref = ?", scaleRef).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		m, err := s.unattributedModel(&row)
		if err != nil {
			return err
		}
		g := m.Group
		if !onDevice(g, deviceID) {
			return store.ErrNotFound
		}
		if g.Reading != nil {
			r := g.Reading
			if r.ExternalID == nil || r.Source == "" || r.MeasuredAt.IsZero() {
				return fmt.Errorf("%w: the reading has no source, time or external id", store.ErrInvalid)
			}
			method := r.Method
			if method == "" {
				method = models.MethodScale
			}
			sr := scaleRow{
				UserID: toUserID, MeasuredAt: r.MeasuredAt.UTC(), Source: r.Source, Method: method, AthleteMode: athleteMode,
				ExternalID: r.ExternalID, CreatedAt: now(), DeviceRef: &scaleRef,
				Vals: scaleValues{
					WeightKg: r.WeightKg, FatRatioPct: r.FatRatioPct, FatMassKg: r.FatMassKg, FatFreeMassKg: r.FatFreeMassKg,
					MuscleMassKg: r.MuscleMassKg, HydrationKg: r.HydrationKg, BoneMassKg: r.BoneMassKg, VisceralFatIndex: r.VisceralFatIndex,
					Device: r.Device, Meta: r.Meta, Fasted: r.Fasted, LoadedLastDay: r.LoadedLastDay, Phase: r.Phase, Notes: r.Notes,
					AthleteSet: r.AthleteSet,
				},
			}
			must.Do(s.sealScale(&sr)) // the document came from JSON: it encodes again
			if err := insertOnce(ctx, tx, &sr); err != nil {
				return err
			}
			newID = sr.ID
		}
		for _, x := range g.Measurements {
			if x.Source == "" || x.ExternalID == "" || x.Kind == "" || x.Method == "" || x.MeasuredAt.IsZero() {
				return fmt.Errorf("%w: a measurement lacks its source, id, kind, method or time", store.ErrInvalid)
			}
			mr := measurementRow{
				UserID: toUserID, MeasuredAt: x.MeasuredAt.UTC(), Source: x.Source, Method: x.Method, Kind: x.Kind,
				ExternalID: x.ExternalID, CreatedAt: now(), DeviceRef: &scaleRef,
				Vals: measurementValues{Values: x.Values, Meta: x.Meta, Device: x.Device, Timezone: x.Timezone, Attrib: x.Attrib, Raw: x.Raw},
			}
			must.Do(s.sealMeasurement(&mr))
			// An import of the user may have stored it already (a weigh-in of a day that another source
			// holds: the reading is kept here, the measurement is theirs): that one stays.
			if err := insertOnce(ctx, tx, &mr); err != nil && !errors.Is(err, store.ErrExists) {
				return err
			}
		}
		if len(g.Series) > 0 {
			srows, err := seriesRows(toUserID, g.Series)
			if err != nil {
				return err
			}
			if err := s.upsertSeriesTx(ctx, tx, srows); err != nil {
				return err
			}
		}
		if err := deleteOne(ctx, tx, (*unattributedRow)(nil), id); err != nil {
			return err
		}
		return bumpBodyVersion(ctx, tx, toUserID)
	})
	if err != nil {
		return 0, err
	}
	return newID, nil
}

// UnassignScaleReading takes a reading away from a user and keeps it with the device (see
// store.BodyStore).
func (s *BodyStore) UnassignScaleReading(ctx context.Context, deviceRef, deviceID string, userID, readingID int64) (int64, time.Time, error) {
	if deviceRef == "" {
		return 0, time.Time{}, fmt.Errorf("%w: a device is required", store.ErrInvalid)
	}
	var newID int64
	var at time.Time
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var old scaleRow
		err := tx.NewSelect().Model(&old).Where("id = ?", readingID).Where("user_id = ?", userID).Where("device_ref = ?", deviceRef).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		reading, err := s.scaleModel(&old)
		if err != nil {
			return err
		}
		if reading.Device == nil || reading.Device.ID != deviceID || deviceID == "" {
			return store.ErrNotFound
		}
		if old.ExternalID == nil {
			return fmt.Errorf("%w: the reading has no external id", store.ErrInvalid)
		}
		reading.ID, reading.UserID, reading.AthleteMode = 0, 0, false
		g := models.UnattributedGroup{Reading: &reading, Reason: "rejected"}
		var rows []measurementRow
		if err := tx.NewSelect().Model(&rows).Where("user_id = ?", userID).Where("source = ?", old.Source).
			Where("external_id = ?", *old.ExternalID).Where("device_ref = ?", deviceRef).Scan(ctx); err != nil {
			return err
		}
		for i := range rows {
			m, err := s.measurementModel(&rows[i])
			if err != nil {
				return err
			}
			if m.Device == nil || m.Device.ID != deviceID {
				continue
			}
			m.ID, m.UserID = 0, 0
			g.Measurements = append(g.Measurements, m)
			if err := deleteOne(ctx, tx, (*measurementRow)(nil), rows[i].ID); err != nil {
				return err
			}
		}
		// The numbered ECG channels go back with the reading; also find a channel-zero recording.
		exts := make([]string, 0, models.MaxSeriesChannels+1)
		for n := 0; n <= models.MaxSeriesChannels; n++ {
			exts = append(exts, *old.ExternalID+strconv.Itoa(n))
		}
		var srows []seriesRow
		if err := tx.NewSelect().Model(&srows).Where("user_id = ?", userID).Where("source = ?", old.Source).
			Where("kind = ?", models.SeriesECG).Where("external_id IN (?)", bun.In(exts)).Scan(ctx); err != nil {
			return err
		}
		for i := range srows {
			x, err := s.seriesModel(&srows[i], true)
			if err != nil {
				return err
			}
			if x.Device == nil || x.Device.ID != deviceID || (x.ExternalID == *old.ExternalID+"0" && x.Channel != 0) {
				continue
			}
			if len(g.Series) == models.MaxSeriesChannels {
				return fmt.Errorf("%w: too many series for an unattributed group", store.ErrInvalid)
			}
			x.ID, x.UserID, x.CreatedAt = 0, 0, time.Time{}
			g.Series = append(g.Series, x)
			if err := deleteOne(ctx, tx, (*seriesRow)(nil), srows[i].ID); err != nil {
				return err
			}
		}
		if err := deleteOne(ctx, tx, (*scaleRow)(nil), old.ID); err != nil {
			return err
		}
		at = old.MeasuredAt.UTC()
		if newID, err = s.insertUnattributedTx(ctx, tx, deviceRef, g, at, false); err != nil {
			return err
		}
		return bumpBodyVersion(ctx, tx, userID)
	})
	if err != nil {
		return 0, time.Time{}, err
	}
	return newID, at, nil
}

// deleteOne deletes the row a claim or a move took its data from. When another transaction took it
// first (PostgreSQL lets both read it), no row is deleted and ErrNotFound rolls this one back, so
// that one weigh-in never ends up with two users.
func deleteOne(ctx context.Context, tx bun.Tx, model any, id int64) error {
	res, err := tx.NewDelete().Model(model).Where("id = ?", id).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return store.ErrNotFound
	}
	return nil
}

// insertOnce inserts a row of a table with the unique key (user, source, external id) and refuses
// with store.ErrExists when the user already has one, without touching it.
func insertOnce(ctx context.Context, tx bun.Tx, model any) error {
	// RETURNING id gives the new row its id, and no row at all when the conflict skipped the insert.
	res, err := tx.NewInsert().Model(model).Returning("id").On("CONFLICT (user_id, source, external_id) DO NOTHING").Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrExists
	}
	return nil
}

// ListDeviceReadings lists the readings taken on a device, of every user, newest first.
func (s *BodyStore) ListDeviceReadings(ctx context.Context, deviceRef string, f store.ListFilter) ([]models.DeviceReading, *store.Cursor, error) {
	var rows []scaleRow
	q := s.db.NewSelect().Model(&rows).Where("device_ref = ?", deviceRef)
	if err := keyset(q, f).Scan(ctx); err != nil {
		return nil, nil, err
	}
	var next *store.Cursor
	if f.Limit > 0 && len(rows) > f.Limit {
		rows = rows[:f.Limit]
		last := rows[len(rows)-1]
		next = &store.Cursor{MeasuredAt: last.MeasuredAt.UTC(), ID: last.ID}
	}
	out := make([]models.DeviceReading, 0, len(rows))
	for i := range rows {
		m, err := s.scaleModel(&rows[i])
		if err != nil {
			return nil, nil, err
		}
		d := models.DeviceReading{ScaleReading: m}
		if rows[i].MovedFrom != nil {
			d.MovedFrom = *rows[i].MovedFrom
		}
		out = append(out, d)
	}
	return out, next, nil
}

// MoveScaleReading moves a reading and its measurement group to another user in one transaction (see
// store.BodyStore). The rows are sealed again for the target, because the sealing context holds the
// user id and the row uid; the plain document is carried over unchanged.
func (s *BodyStore) MoveScaleReading(ctx context.Context, deviceRef, deviceID string, fromUserID, toUserID, readingID int64) (int64, error) {
	if fromUserID == toUserID || deviceRef == "" {
		return 0, fmt.Errorf("%w: a move needs two different users and a device", store.ErrInvalid)
	}
	var newID int64
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var old scaleRow
		err := tx.NewSelect().Model(&old).Where("id = ?", readingID).Where("user_id = ?", fromUserID).Where("device_ref = ?", deviceRef).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := s.openScale(&old); err != nil {
			return err
		}
		if old.Vals.Device == nil || old.Vals.Device.ID != deviceID || deviceID == "" {
			return store.ErrNotFound
		}
		if old.ExternalID == nil {
			return fmt.Errorf("%w: the reading has no external id", store.ErrInvalid)
		}
		from := fromUserID
		moved := scaleRow{
			UserID: toUserID, MeasuredAt: old.MeasuredAt, Source: old.Source, Method: old.Method, AthleteMode: old.AthleteMode,
			ExternalID: old.ExternalID, CreatedAt: old.CreatedAt, DeviceRef: &deviceRef, MovedFrom: &from, Vals: old.Vals,
		}
		must.Do(s.sealScale(&moved))
		if err := insertOnce(ctx, tx, &moved); err != nil {
			return err
		}
		newID = moved.ID
		if err := deleteOne(ctx, tx, (*scaleRow)(nil), old.ID); err != nil {
			return err
		}
		// The measurement group of the same weigh-in goes with it.
		var groups []measurementRow
		if err := tx.NewSelect().Model(&groups).Where("user_id = ?", fromUserID).Where("source = ?", old.Source).
			Where("external_id = ?", *old.ExternalID).Where("device_ref = ?", deviceRef).Scan(ctx); err != nil {
			return err
		}
		for i := range groups {
			g := groups[i]
			plain, err := openWith(s.cipher, g.Data, measurementContext(g.UserID, g.RowUID))
			if err != nil {
				return fmt.Errorf("measurement %d: %w", g.ID, err)
			}
			mv := measurementRow{
				UserID: toUserID, MeasuredAt: g.MeasuredAt, Source: g.Source, Method: g.Method, Kind: g.Kind,
				ExternalID: g.ExternalID, CreatedAt: g.CreatedAt, DeviceRef: &deviceRef, MovedFrom: &from, RowUID: newRowUID(),
			}
			mv.Data = sealWith(s.cipher, plain, measurementContext(toUserID, mv.RowUID))
			if err := insertOnce(ctx, tx, &mv); err != nil {
				return err
			}
			if err := deleteOne(ctx, tx, (*measurementRow)(nil), g.ID); err != nil {
				return err
			}
		}
		if err := bumpBodyVersion(ctx, tx, fromUserID); err != nil {
			return err
		}
		return bumpBodyVersion(ctx, tx, toUserID)
	})
	if err != nil {
		return 0, err
	}
	return newID, nil
}
