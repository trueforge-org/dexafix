package sqlstore

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// ---- sleep: the minutes and summaries of a WSM02 sleep mat ----

// sleepHourRow is one hour of sleep minutes of one device and owner (user_id 0: nobody yet). The
// minutes are one JSON document in data, sealed with the body key; n says how many there are.
type sleepHourRow struct {
	bun.BaseModel `bun:"table:sleep_hours"`

	ID        int64     `bun:"id,pk,autoincrement"`
	DeviceRef string    `bun:"device_ref"`
	UserID    int64     `bun:"user_id"`
	HourStart time.Time `bun:"hour_start"`
	N         int       `bun:"n"`
	CreatedAt time.Time `bun:"created_at"`
	UpdatedAt time.Time `bun:"updated_at"`
	RowUID    string    `bun:"row_uid"`
	Data      string    `bun:"data"`

	Vals sleepHourValues `bun:"-"`
}

// sleepHourValues is the document in sleepHourRow.Data.
type sleepHourValues struct {
	Minutes []models.SleepMinute `json:"minutes"`
}

// sleepRecordRow is a summary or activity of one device and owner (user_id 0: nobody yet). Its raw
// JSON document is in data, sealed with the body key.
type sleepRecordRow struct {
	bun.BaseModel `bun:"table:sleep_records"`

	ID         int64     `bun:"id,pk,autoincrement"`
	DeviceRef  string    `bun:"device_ref"`
	UserID     int64     `bun:"user_id"`
	Kind       string    `bun:"kind"`
	ExternalID string    `bun:"external_id"`
	StartAt    time.Time `bun:"start_at"`
	EndAt      time.Time `bun:"end_at"`
	CreatedAt  time.Time `bun:"created_at"`
	UpdatedAt  time.Time `bun:"updated_at"`
	RowUID     string    `bun:"row_uid"`
	Data       string    `bun:"data"`
}

// sleepHourContext and sleepRecordContext name the user and row a value is sealed for.
func sleepHourContext(userID int64, rowUID string) string {
	return fmt.Sprintf("sleep_hour:%d:%s", userID, rowUID)
}

func sleepRecordContext(userID int64, rowUID string) string {
	return fmt.Sprintf("sleep_record:%d:%s", userID, rowUID)
}

// sleepLockKey is the PostgreSQL advisory lock that serializes sleep writes (7274708 keeps the
// set of administrators apart). SQLite serializes writers itself.
const sleepLockKey = 7274709

func (s *BodyStore) lockSleep(ctx context.Context, tx bun.Tx) error {
	if s.driver != DriverPostgres {
		return nil
	}
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(?)", sleepLockKey)
	return err
}

// sleepPurgeBatch is how many rows a purge transaction handles at once, a variable so tests can
// force several batches.
var sleepPurgeBatch = 500

func (s *BodyStore) sealSleepHour(r *sleepHourRow) {
	r.RowUID = newRowUID()
	raw := must.Value(json.Marshal(r.Vals)) // minutes are integers and bools: cannot fail
	r.Data = sealWith(s.cipher, string(raw), sleepHourContext(r.UserID, r.RowUID))
}

func (s *BodyStore) openSleepHour(r *sleepHourRow) error {
	plain, err := openWith(s.cipher, r.Data, sleepHourContext(r.UserID, r.RowUID))
	if err != nil {
		return fmt.Errorf("sleep hour %d: %w", r.ID, err)
	}
	r.Vals = sleepHourValues{}
	if err := json.Unmarshal([]byte(plain), &r.Vals); err != nil {
		return fmt.Errorf("sleep hour %d: %w", r.ID, err)
	}
	return nil
}

func (s *BodyStore) openSleepRecordRaw(r *sleepRecordRow) (string, error) {
	plain, err := openWith(s.cipher, r.Data, sleepRecordContext(r.UserID, r.RowUID))
	if err != nil {
		return "", fmt.Errorf("sleep record %d: %w", r.ID, err)
	}
	return plain, nil
}

func (s *BodyStore) sleepRecordModel(r *sleepRecordRow) (models.SleepRecord, error) {
	plain, err := s.openSleepRecordRaw(r)
	if err != nil {
		return models.SleepRecord{}, err
	}
	out := models.SleepRecord{Kind: r.Kind, ExternalID: r.ExternalID, Start: r.StartAt.UTC(), End: r.EndAt.UTC()}
	if plain != "" {
		out.Raw = json.RawMessage(plain)
	}
	return out, nil
}

func updateSleepHourRow(ctx context.Context, tx bun.Tx, r *sleepHourRow) error {
	_, err := tx.NewUpdate().Model((*sleepHourRow)(nil)).
		Set("n = ?", r.N).Set("updated_at = ?", r.UpdatedAt).Set("row_uid = ?", r.RowUID).Set("data = ?", r.Data).
		Where("id = ?", r.ID).Exec(ctx)
	return err
}

func updateSleepRecordRow(ctx context.Context, tx bun.Tx, r *sleepRecordRow) error {
	_, err := tx.NewUpdate().Model((*sleepRecordRow)(nil)).
		Set("user_id = ?", r.UserID).Set("start_at = ?", r.StartAt).Set("end_at = ?", r.EndAt).
		Set("updated_at = ?", r.UpdatedAt).Set("row_uid = ?", r.RowUID).Set("data = ?", r.Data).
		Where("id = ?", r.ID).Exec(ctx)
	return err
}

// sleepHourStart is the UTC start of the hour a minute beginning at at falls in.
func sleepHourStart(at int64) time.Time { return time.Unix(at, 0).UTC().Truncate(time.Hour) }

func floorHour(t time.Time) time.Time { return t.UTC().Truncate(time.Hour) }

func compareMinutes(a, b models.SleepMinute) int { return cmp.Compare(a.At, b.At) }

func sortMinutes(ms []models.SleepMinute) {
	slices.SortFunc(ms, compareMinutes)
}

func sortedMinutes(m map[int64]models.SleepMinute) []models.SleepMinute {
	out := make([]models.SleepMinute, 0, len(m))
	for _, x := range m {
		out = append(out, x)
	}
	sortMinutes(out)
	return out
}

// mergeSleepMinute applies the merge rule: a live minute never replaces a detail one; otherwise the
// newer upload (incoming) wins. It reports whether the stored minute changes.
func mergeSleepMinute(old, incoming models.SleepMinute) (models.SleepMinute, bool) {
	if old.Detail && !incoming.Detail {
		return old, false
	}
	if reflect.DeepEqual(old, incoming) {
		return old, false
	}
	return incoming, true
}

type sleepRecordKey struct{ kind, externalID string }

// PutSleep stores an upload of a sleep device (see store.BodyStore).
func (s *BodyStore) PutSleep(ctx context.Context, deviceRef string, userID int64, minutes []models.SleepMinute, records []models.SleepRecord) (store.SleepCounts, error) {
	var result store.SleepCounts
	if deviceRef == "" {
		return result, fmt.Errorf("%w: a device is required", store.ErrInvalid)
	}
	if userID < 0 {
		return result, fmt.Errorf("%w: a user id cannot be negative", store.ErrInvalid)
	}
	byHour := map[int64]map[int64]models.SleepMinute{}
	for i := range minutes {
		m := minutes[i]
		m.DeviceRef = ""
		if m.At == 0 {
			return result, fmt.Errorf("%w: a sleep minute needs a time", store.ErrInvalid)
		}
		hk := sleepHourStart(m.At).Unix()
		if byHour[hk] == nil {
			byHour[hk] = map[int64]models.SleepMinute{}
		}
		byHour[hk][m.At] = m
	}
	recs := make([]models.SleepRecord, 0, len(records))
	lastRec := map[sleepRecordKey]int{}
	for i := range records {
		r := records[i]
		switch {
		case !models.ValidSleepRecordKind(r.Kind):
			return result, fmt.Errorf("%w: unknown record kind %q", store.ErrInvalid, r.Kind)
		case r.ExternalID == "":
			return result, fmt.Errorf("%w: a record needs an external id", store.ErrInvalid)
		case r.Start.IsZero() || r.End.IsZero():
			return result, fmt.Errorf("%w: a record needs a start and an end", store.ErrInvalid)
		case r.End.Before(r.Start):
			return result, fmt.Errorf("%w: a record cannot end before it starts", store.ErrInvalid)
		}
		// The database keeps microseconds; anything finer would make every resend look like a change.
		r.Start, r.End = r.Start.UTC().Truncate(time.Microsecond), r.End.UTC().Truncate(time.Microsecond)
		if len(r.Raw) > 0 {
			if !json.Valid(r.Raw) {
				return result, fmt.Errorf("%w: a record's raw must be valid JSON", store.ErrInvalid)
			}
			r.Raw = must.Value(json.Marshal(r.Raw)) // valid JSON compacts without error
		}
		k := sleepRecordKey{r.Kind, r.ExternalID}
		if at, ok := lastRec[k]; ok {
			recs[at] = r
			continue
		}
		lastRec[k] = len(recs)
		recs = append(recs, r)
	}
	if len(byHour) == 0 && len(recs) == 0 {
		return result, nil
	}
	hourKeys := make([]int64, 0, len(byHour))
	for hk := range byHour {
		hourKeys = append(hourKeys, hk)
	}
	slices.Sort(hourKeys)

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockSleep(ctx, tx); err != nil {
			return err
		}
		result = store.SleepCounts{}
		affected := map[int64]bool{}
		// Load every existing hour chunk of these hours, of every owner.
		var existing []sleepHourRow
		hourTimes := make([]time.Time, 0, len(hourKeys))
		for _, hk := range hourKeys {
			hourTimes = append(hourTimes, time.Unix(hk, 0).UTC())
		}
		for start := 0; start < len(hourTimes); start += upsertChunk {
			chunk := hourTimes[start:min(start+upsertChunk, len(hourTimes))]
			var rows []sleepHourRow
			if err := tx.NewSelect().Model(&rows).Where("device_ref = ?", deviceRef).
				Where("hour_start IN (?)", bun.In(chunk)).Scan(ctx); err != nil {
				return err
			}
			existing = append(existing, rows...)
		}
		existingByHour := map[int64][]*sleepHourRow{}
		for i := range existing {
			r := &existing[i]
			r.HourStart = r.HourStart.UTC()
			hk := r.HourStart.Unix()
			existingByHour[hk] = append(existingByHour[hk], r)
		}
		nowT := now()
		type bucket struct {
			row     *sleepHourRow
			minutes map[int64]models.SleepMinute
			changed bool
		}
		for _, hk := range hourKeys {
			buckets := map[int64]*bucket{}
			ownerByAt := map[int64]int64{}
			for _, r := range existingByHour[hk] {
				if err := s.openSleepHour(r); err != nil {
					return err
				}
				b := &bucket{row: r, minutes: map[int64]models.SleepMinute{}}
				for _, m := range r.Vals.Minutes {
					b.minutes[m.At] = m
					ownerByAt[m.At] = r.UserID
				}
				buckets[r.UserID] = b
			}
			incomingByAt := byHour[hk]
			ats := make([]int64, 0, len(incomingByAt))
			for at := range incomingByAt {
				ats = append(ats, at)
			}
			slices.Sort(ats)
			for _, at := range ats {
				m := incomingByAt[at]
				owner, exists := ownerByAt[at]
				if !exists {
					dest := userID
					dst := buckets[dest]
					if dst == nil {
						dst = &bucket{minutes: map[int64]models.SleepMinute{}}
						buckets[dest] = dst
					}
					dst.minutes[at] = m
					dst.changed = true
					ownerByAt[at] = dest
					result.Minutes++
					continue
				}
				src := buckets[owner]
				old := src.minutes[at]
				dest := owner
				if owner == 0 && userID > 0 {
					dest = userID
				}
				if dest == owner {
					merged, changed := mergeSleepMinute(old, m)
					if changed {
						src.minutes[at] = merged
						src.changed = true
						result.Minutes++
					}
					continue
				}
				merged, _ := mergeSleepMinute(old, m)
				delete(src.minutes, at)
				src.changed = true
				dst := buckets[dest]
				if dst == nil {
					dst = &bucket{minutes: map[int64]models.SleepMinute{}}
					buckets[dest] = dst
				}
				dst.minutes[at] = merged
				dst.changed = true
				ownerByAt[at] = dest
				result.Minutes++
			}
			for uid, b := range buckets {
				if !b.changed {
					continue
				}
				ms := sortedMinutes(b.minutes)
				if len(ms) == 0 {
					if _, err := tx.NewDelete().Model((*sleepHourRow)(nil)).Where("id = ?", b.row.ID).Exec(ctx); err != nil {
						return err
					}
					continue
				}
				if b.row == nil {
					row := sleepHourRow{
						DeviceRef: deviceRef, UserID: uid, HourStart: time.Unix(hk, 0).UTC(),
						N: len(ms), CreatedAt: nowT, UpdatedAt: nowT, Vals: sleepHourValues{Minutes: ms},
					}
					s.sealSleepHour(&row)
					if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
						return err
					}
				} else {
					b.row.N, b.row.UpdatedAt, b.row.Vals.Minutes = len(ms), nowT, ms
					s.sealSleepHour(b.row)
					if err := updateSleepHourRow(ctx, tx, b.row); err != nil {
						return err
					}
				}
				if uid > 0 {
					affected[uid] = true
				}
			}
		}

		// Records: one row per (device, kind, external id); the owner is kept when it already has one.
		byKind := map[string][]string{}
		for _, r := range recs {
			byKind[r.Kind] = append(byKind[r.Kind], r.ExternalID)
		}
		existingRecs := map[sleepRecordKey]sleepRecordRow{}
		for kind, ids := range byKind {
			for start := 0; start < len(ids); start += upsertChunk {
				chunk := ids[start:min(start+upsertChunk, len(ids))]
				var rows []sleepRecordRow
				if err := tx.NewSelect().Model(&rows).Where("device_ref = ?", deviceRef).Where("kind = ?", kind).
					Where("external_id IN (?)", bun.In(chunk)).Scan(ctx); err != nil {
					return err
				}
				for i := range rows {
					r := rows[i]
					existingRecs[sleepRecordKey{r.Kind, r.ExternalID}] = r
				}
			}
		}
		for _, r := range recs {
			k := sleepRecordKey{r.Kind, r.ExternalID}
			raw := string(r.Raw)
			old, ok := existingRecs[k]
			if !ok {
				row := sleepRecordRow{
					DeviceRef: deviceRef, UserID: userID, Kind: r.Kind, ExternalID: r.ExternalID,
					StartAt: r.Start, EndAt: r.End, CreatedAt: nowT, UpdatedAt: nowT, RowUID: newRowUID(),
				}
				row.Data = sealWith(s.cipher, raw, sleepRecordContext(userID, row.RowUID))
				if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
					return err
				}
				result.Records++
				if userID > 0 {
					affected[userID] = true
				}
				continue
			}
			oldPlain, err := s.openSleepRecordRaw(&old)
			if err != nil {
				return err
			}
			owner := old.UserID
			if owner == 0 && userID > 0 {
				owner = userID
			}
			if owner == old.UserID && old.StartAt.Equal(r.Start) && old.EndAt.Equal(r.End) && oldPlain == raw {
				continue
			}
			old.UserID, old.StartAt, old.EndAt, old.UpdatedAt = owner, r.Start, r.End, nowT
			old.RowUID = newRowUID()
			old.Data = sealWith(s.cipher, raw, sleepRecordContext(owner, old.RowUID))
			if err := updateSleepRecordRow(ctx, tx, &old); err != nil {
				return err
			}
			result.Records++
			if owner > 0 {
				affected[owner] = true
			}
		}
		users := make([]int64, 0, len(affected))
		for uid := range affected {
			users = append(users, uid)
		}
		slices.Sort(users)
		for _, uid := range users {
			if err := bumpBodyVersion(ctx, tx, uid); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return store.SleepCounts{}, err
	}
	return result, nil
}

// ListSleepMinutes returns a user's minutes in [from, to), oldest first (see store.BodyStore).
func (s *BodyStore) ListSleepMinutes(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepMinute, error) {
	var rows []sleepHourRow
	q := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID)
	if !from.IsZero() {
		q = q.Where("hour_start >= ?", floorHour(from))
	}
	if !to.IsZero() {
		q = q.Where("hour_start < ?", to.UTC())
	}
	if err := q.OrderExpr("hour_start ASC, id ASC").Scan(ctx); err != nil {
		return nil, err
	}
	var out []models.SleepMinute
	for i := range rows {
		if err := s.openSleepHour(&rows[i]); err != nil {
			return nil, err
		}
		for _, m := range rows[i].Vals.Minutes {
			t := time.Unix(m.At, 0).UTC()
			if !from.IsZero() && t.Before(from) {
				continue
			}
			if !to.IsZero() && !t.Before(to) {
				continue
			}
			m.DeviceRef = rows[i].DeviceRef
			out = append(out, m)
		}
	}
	sortMinutes(out)
	return out, nil
}

// ListSleepRecords returns a user's records starting in [from, to), oldest first.
func (s *BodyStore) ListSleepRecords(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepRecord, error) {
	var rows []sleepRecordRow
	q := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID)
	if !from.IsZero() {
		q = q.Where("start_at >= ?", from.UTC())
	}
	if !to.IsZero() {
		q = q.Where("start_at < ?", to.UTC())
	}
	if err := q.OrderExpr("start_at ASC, kind ASC, external_id ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.SleepRecord, 0, len(rows))
	for i := range rows {
		rec, err := s.sleepRecordModel(&rows[i])
		if err != nil {
			return nil, err
		}
		rec.DeviceRef = rows[i].DeviceRef
		out = append(out, rec)
	}
	return out, nil
}

// LastSleep returns a user's newest minute, or ErrNotFound. The newest hour can hold a chunk of
// more than one mat.
func (s *BodyStore) LastSleep(ctx context.Context, userID int64) (models.SleepMinute, error) {
	var rows []sleepHourRow
	if err := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID).
		Where("hour_start = (SELECT MAX(h.hour_start) FROM sleep_hours AS h WHERE h.user_id = ?)", userID).Scan(ctx); err != nil {
		return models.SleepMinute{}, err
	}
	var best models.SleepMinute
	found := false
	for i := range rows {
		if err := s.openSleepHour(&rows[i]); err != nil {
			return models.SleepMinute{}, err
		}
		for _, m := range rows[i].Vals.Minutes {
			if !found || m.At > best.At {
				best, found = m, true
			}
		}
	}
	if !found {
		return models.SleepMinute{}, store.ErrNotFound
	}
	return best, nil
}

// ListUnassignedSleepSpans lists the hour chunks of a device holding unassigned minutes in [from, to).
func (s *BodyStore) ListUnassignedSleepSpans(ctx context.Context, deviceRef string, from, to time.Time) ([]models.SleepSpan, error) {
	if deviceRef == "" {
		return nil, fmt.Errorf("%w: a device is required", store.ErrInvalid)
	}
	var rows []sleepHourRow
	q := s.db.NewSelect().Model(&rows).Where("device_ref = ?", deviceRef).Where("user_id = 0")
	if !from.IsZero() {
		q = q.Where("hour_start >= ?", floorHour(from))
	}
	if !to.IsZero() {
		q = q.Where("hour_start < ?", to.UTC())
	}
	if err := q.OrderExpr("hour_start ASC, id ASC").Scan(ctx); err != nil {
		return nil, err
	}
	var out []models.SleepSpan
	for i := range rows {
		if err := s.openSleepHour(&rows[i]); err != nil {
			return nil, err
		}
		var first, last int64
		count, found := 0, false
		for _, m := range rows[i].Vals.Minutes {
			t := time.Unix(m.At, 0).UTC()
			if !from.IsZero() && t.Before(from) {
				continue
			}
			if !to.IsZero() && !t.Before(to) {
				continue
			}
			if !found || m.At < first {
				first = m.At
			}
			if !found || m.At > last {
				last = m.At
			}
			found = true
			count++
		}
		if count == 0 {
			continue
		}
		out = append(out, models.SleepSpan{
			HourStart: rows[i].HourStart.UTC(), Count: count,
			First: time.Unix(first, 0).UTC(), Last: time.Unix(last, 0).UTC(),
		})
	}
	return out, nil
}

// ClaimSleep moves the unassigned minutes and records of a window to a user (see store.BodyStore).
func (s *BodyStore) ClaimSleep(ctx context.Context, deviceRef string, from, to time.Time, toUserID int64) (store.SleepCounts, error) {
	var result store.SleepCounts
	if deviceRef == "" || toUserID <= 0 || from.IsZero() || to.IsZero() || !from.Before(to) {
		return result, fmt.Errorf("%w: a device, a target user and a window are required", store.ErrInvalid)
	}
	from, to = from.UTC(), to.UTC()
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockSleep(ctx, tx); err != nil {
			return err
		}
		result = store.SleepCounts{}
		var rows []sleepHourRow
		if err := tx.NewSelect().Model(&rows).Where("device_ref = ?", deviceRef).
			Where("hour_start >= ?", floorHour(from)).Where("hour_start < ?", to).
			OrderExpr("hour_start ASC, id ASC").Scan(ctx); err != nil {
			return err
		}
		targetByHour := map[int64]*sleepHourRow{}
		var unassigned []*sleepHourRow
		for i := range rows {
			r := &rows[i]
			r.HourStart = r.HourStart.UTC()
			switch r.UserID {
			case 0:
				unassigned = append(unassigned, r)
			case toUserID:
				targetByHour[r.HourStart.Unix()] = r
			}
		}
		nowT := now()
		for _, row := range unassigned {
			if err := s.openSleepHour(row); err != nil {
				return err
			}
			var claimed, kept []models.SleepMinute
			for _, m := range row.Vals.Minutes {
				t := time.Unix(m.At, 0).UTC()
				if !t.Before(from) && t.Before(to) {
					claimed = append(claimed, m)
				} else {
					kept = append(kept, m)
				}
			}
			if len(claimed) == 0 {
				continue
			}
			result.Minutes += len(claimed)
			hk := row.HourStart.Unix()
			tgt := targetByHour[hk]
			targetMinutes := map[int64]models.SleepMinute{}
			if tgt != nil {
				if err := s.openSleepHour(tgt); err != nil {
					return err
				}
				for _, m := range tgt.Vals.Minutes {
					targetMinutes[m.At] = m
				}
			}
			targetChanged := tgt == nil
			for _, m := range claimed {
				if old, ok := targetMinutes[m.At]; ok {
					merged, changed := mergeSleepMinute(old, m)
					if changed {
						targetMinutes[m.At] = merged
						targetChanged = true
					}
				} else {
					targetMinutes[m.At] = m
					targetChanged = true
				}
			}
			if targetChanged {
				ms := sortedMinutes(targetMinutes)
				if tgt == nil {
					nr := sleepHourRow{
						DeviceRef: deviceRef, UserID: toUserID, HourStart: row.HourStart,
						N: len(ms), CreatedAt: nowT, UpdatedAt: nowT, Vals: sleepHourValues{Minutes: ms},
					}
					s.sealSleepHour(&nr)
					if _, err := tx.NewInsert().Model(&nr).Exec(ctx); err != nil {
						return err
					}
				} else {
					tgt.N, tgt.UpdatedAt, tgt.Vals.Minutes = len(ms), nowT, ms
					s.sealSleepHour(tgt)
					if err := updateSleepHourRow(ctx, tx, tgt); err != nil {
						return err
					}
				}
			}
			if len(kept) == 0 {
				if _, err := tx.NewDelete().Model((*sleepHourRow)(nil)).Where("id = ?", row.ID).Exec(ctx); err != nil {
					return err
				}
			} else {
				sortMinutes(kept)
				row.N, row.UpdatedAt, row.Vals.Minutes = len(kept), nowT, kept
				s.sealSleepHour(row)
				if err := updateSleepHourRow(ctx, tx, row); err != nil {
					return err
				}
			}
		}
		var recs []sleepRecordRow
		if err := tx.NewSelect().Model(&recs).Where("device_ref = ?", deviceRef).Where("user_id = 0").
			Where("start_at >= ?", from).Where("start_at < ?", to).OrderExpr("id ASC").Scan(ctx); err != nil {
			return err
		}
		for i := range recs {
			r := &recs[i]
			plain, err := s.openSleepRecordRaw(r)
			if err != nil {
				return err
			}
			r.UserID, r.UpdatedAt, r.RowUID = toUserID, nowT, newRowUID()
			r.Data = sealWith(s.cipher, plain, sleepRecordContext(toUserID, r.RowUID))
			if err := updateSleepRecordRow(ctx, tx, r); err != nil {
				return err
			}
			result.Records++
		}
		if result.Minutes == 0 && result.Records == 0 {
			return store.ErrNotFound
		}
		return bumpBodyVersion(ctx, tx, toUserID)
	})
	if err != nil {
		return store.SleepCounts{}, err
	}
	return result, nil
}

// DeleteUnassignedSleep removes the unassigned minutes and records of a window (see store.BodyStore).
func (s *BodyStore) DeleteUnassignedSleep(ctx context.Context, deviceRef string, from, to time.Time) (store.SleepCounts, error) {
	var result store.SleepCounts
	if deviceRef == "" || from.IsZero() || to.IsZero() || !from.Before(to) {
		return result, fmt.Errorf("%w: a device and a window are required", store.ErrInvalid)
	}
	from, to = from.UTC(), to.UTC()
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockSleep(ctx, tx); err != nil {
			return err
		}
		result = store.SleepCounts{}
		var rows []sleepHourRow
		if err := tx.NewSelect().Model(&rows).Where("device_ref = ?", deviceRef).Where("user_id = 0").
			Where("hour_start >= ?", floorHour(from)).Where("hour_start < ?", to).
			OrderExpr("hour_start ASC, id ASC").Scan(ctx); err != nil {
			return err
		}
		nowT := now()
		for i := range rows {
			row := &rows[i]
			row.HourStart = row.HourStart.UTC()
			if err := s.openSleepHour(row); err != nil {
				return err
			}
			var kept []models.SleepMinute
			deleted := 0
			for _, m := range row.Vals.Minutes {
				t := time.Unix(m.At, 0).UTC()
				if !t.Before(from) && t.Before(to) {
					deleted++
				} else {
					kept = append(kept, m)
				}
			}
			if deleted == 0 {
				continue
			}
			result.Minutes += deleted
			if len(kept) == 0 {
				if _, err := tx.NewDelete().Model((*sleepHourRow)(nil)).Where("id = ?", row.ID).Exec(ctx); err != nil {
					return err
				}
			} else {
				sortMinutes(kept)
				row.N, row.UpdatedAt, row.Vals.Minutes = len(kept), nowT, kept
				s.sealSleepHour(row)
				if err := updateSleepHourRow(ctx, tx, row); err != nil {
					return err
				}
			}
		}
		res, err := tx.NewDelete().Model((*sleepRecordRow)(nil)).Where("device_ref = ?", deviceRef).Where("user_id = 0").
			Where("start_at >= ?", from).Where("start_at < ?", to).Exec(ctx)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		result.Records = int(n)
		return nil
	})
	if err != nil {
		return store.SleepCounts{}, err
	}
	return result, nil
}

// PurgeUnassignedSleep deletes unassigned sleep data before cutoff in batches (see store.BodyStore).
func (s *BodyStore) PurgeUnassignedSleep(ctx context.Context, cutoff time.Time) (int, error) {
	cutoff = cutoff.UTC()
	total := 0
	var lastID int64
	for {
		var rows []sleepHourRow
		removedTotal := 0
		err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if err := s.lockSleep(ctx, tx); err != nil {
				return err
			}
			if err := tx.NewSelect().Model(&rows).Where("user_id = 0").
				Where("hour_start <= ?", cutoff).Where("id > ?", lastID).
				OrderExpr("id ASC").Limit(int64(sleepPurgeBatch)).Scan(ctx); err != nil {
				return err
			}
			if len(rows) == 0 {
				return nil
			}
			nowT := now()
			for i := range rows {
				row := &rows[i]
				row.HourStart = row.HourStart.UTC()
				lastID = row.ID
				if err := s.openSleepHour(row); err != nil {
					return err
				}
				var kept []models.SleepMinute
				removed := 0
				for _, m := range row.Vals.Minutes {
					if time.Unix(m.At, 0).UTC().Before(cutoff) {
						removed++
					} else {
						kept = append(kept, m)
					}
				}
				if removed == 0 {
					continue
				}
				removedTotal += removed
				if len(kept) == 0 {
					if _, err := tx.NewDelete().Model((*sleepHourRow)(nil)).Where("id = ?", row.ID).Exec(ctx); err != nil {
						return err
					}
				} else {
					sortMinutes(kept)
					row.N, row.UpdatedAt, row.Vals.Minutes = len(kept), nowT, kept
					s.sealSleepHour(row)
					if err := updateSleepHourRow(ctx, tx, row); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total += removedTotal
		if len(rows) < sleepPurgeBatch {
			break
		}
	}
	var lastRec int64
	for {
		var ids []int64
		deleted := 0
		err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if err := s.lockSleep(ctx, tx); err != nil {
				return err
			}
			var recs []sleepRecordRow
			if err := tx.NewSelect().Model(&recs).Column("id").Where("user_id = 0").
				Where("start_at < ?", cutoff).Where("id > ?", lastRec).
				OrderExpr("id ASC").Limit(int64(sleepPurgeBatch)).Scan(ctx); err != nil {
				return err
			}
			for _, r := range recs {
				ids = append(ids, r.ID)
			}
			if len(ids) == 0 {
				return nil
			}
			lastRec = ids[len(ids)-1]
			res, err := tx.NewDelete().Model((*sleepRecordRow)(nil)).Where("id IN (?)", bun.In(ids)).Exec(ctx)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			deleted = int(n)
			return nil
		})
		if err != nil {
			return total, err
		}
		total += deleted
		if len(ids) < sleepPurgeBatch {
			break
		}
	}
	return total, nil
}
