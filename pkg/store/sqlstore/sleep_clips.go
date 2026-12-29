package sqlstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// ---- sleep clips: snoring clips of a WSM02 sleep mat ----

// sleepClipRow is a snoring clip of one device and owner (user_id 0: nobody yet). The metadata is
// plain for listing; data holds the playback WAV (base64 text, sealed with the body key).
type sleepClipRow struct {
	bun.BaseModel `bun:"table:sleep_clips"`

	ID         int64     `bun:"id,pk,autoincrement"`
	DeviceRef  string    `bun:"device_ref"`
	UserID     int64     `bun:"user_id"`
	ClipID     string    `bun:"clip_id"`
	StartAt    time.Time `bun:"start_at"`
	DurationMs int64     `bun:"duration_ms"`
	SampleRate int       `bun:"sample_rate"`
	Shift      int       `bun:"shift"`
	Aborted    bool      `bun:"aborted"`
	Size       int       `bun:"size"`
	CreatedAt  time.Time `bun:"created_at"`
	UpdatedAt  time.Time `bun:"updated_at"`
	RowUID     string    `bun:"row_uid"`
	Data       string    `bun:"data"`
}

// sleepClipContext names the user and row a clip's audio is sealed for.
func sleepClipContext(userID int64, rowUID string) string {
	return fmt.Sprintf("sleep_clip:%d:%s", userID, rowUID)
}

func sleepClipModel(r *sleepClipRow) models.SleepClip {
	return models.SleepClip{
		ID: r.ID, UserID: r.UserID, ClipID: r.ClipID, Start: r.StartAt.UTC(),
		DurationMs: r.DurationMs, SampleRate: r.SampleRate, Shift: r.Shift,
		Aborted: r.Aborted, Size: r.Size, CreatedAt: r.CreatedAt,
	}
}

// The audio is base64 text in the data column even without a key: it is binary, and a TEXT column
// cannot hold NUL bytes on PostgreSQL.
func (s *BodyStore) sealSleepClipAudio(r *sleepClipRow, audio []byte) {
	r.RowUID = newRowUID()
	r.Data = sealWith(s.cipher, base64.StdEncoding.EncodeToString(audio), sleepClipContext(r.UserID, r.RowUID))
}

func (s *BodyStore) openSleepClipAudio(r *sleepClipRow) ([]byte, error) {
	plain, err := openWith(s.cipher, r.Data, sleepClipContext(r.UserID, r.RowUID))
	if err != nil {
		return nil, fmt.Errorf("sleep clip %d: %w", r.ID, err)
	}
	audio, err := base64.StdEncoding.DecodeString(plain)
	if err != nil {
		return nil, fmt.Errorf("sleep clip %d: %w", r.ID, err)
	}
	return audio, nil
}

func bumpSleepClipOwners(ctx context.Context, tx bun.Tx, affected map[int64]bool) error {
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
}

// PutSleepClip stores a parsed snoring clip (see store.BodyStore).
func (s *BodyStore) PutSleepClip(ctx context.Context, deviceRef string, userID int64, clip models.SleepClip, audio []byte) (models.SleepClip, error) {
	var out models.SleepClip
	switch {
	case deviceRef == "":
		return out, fmt.Errorf("%w: a device is required", store.ErrInvalid)
	case userID < 0:
		return out, fmt.Errorf("%w: a user id cannot be negative", store.ErrInvalid)
	case clip.ClipID == "" || len(clip.ClipID) > models.MaxSleepClipID:
		return out, fmt.Errorf("%w: clip_id is required and limited to %d characters", store.ErrInvalid, models.MaxSleepClipID)
	case clip.Start.IsZero():
		return out, fmt.Errorf("%w: a clip needs a start", store.ErrInvalid)
	case clip.DurationMs <= 0 || clip.DurationMs > models.MaxSleepClipDurationMs:
		return out, fmt.Errorf("%w: duration_ms is out of range", store.ErrInvalid)
	case clip.SampleRate < models.MinSleepClipRate || clip.SampleRate > models.MaxSleepClipRate:
		return out, fmt.Errorf("%w: sample_rate is out of range", store.ErrInvalid)
	case clip.Shift < 0 || clip.Shift > models.MaxSleepClipShift:
		return out, fmt.Errorf("%w: shift is out of range", store.ErrInvalid)
	case len(audio) == 0 || len(audio) > models.MaxSleepClipAudio:
		return out, fmt.Errorf("%w: audio is limited to %d bytes", store.ErrInvalid, models.MaxSleepClipAudio)
	}
	start := clip.Start.UTC().Truncate(time.Microsecond)
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockSleep(ctx, tx); err != nil {
			return err
		}
		out = models.SleepClip{}
		var rows []sleepClipRow
		if err := tx.NewSelect().Model(&rows).Where("device_ref = ?", deviceRef).
			Where("(clip_id = ? OR start_at = ?)", clip.ClipID, start).Scan(ctx); err != nil {
			return err
		}
		if len(rows) > 1 {
			return fmt.Errorf("%w: a clip with this clip id and another with this start time already exist", store.ErrExists)
		}
		nowT := now()
		affected := map[int64]bool{}
		var row sleepClipRow
		switch len(rows) {
		case 0:
			row = sleepClipRow{
				DeviceRef: deviceRef, UserID: userID, ClipID: clip.ClipID, StartAt: start,
				DurationMs: clip.DurationMs, SampleRate: clip.SampleRate, Shift: clip.Shift,
				Aborted: clip.Aborted, Size: len(audio), CreatedAt: nowT, UpdatedAt: nowT,
			}
			s.sealSleepClipAudio(&row, audio)
			if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
				return err
			}
			if userID > 0 {
				affected[userID] = true
			}
		default:
			row = rows[0]
			row.StartAt = row.StartAt.UTC()
			oldAudio, err := s.openSleepClipAudio(&row)
			if err != nil {
				return err
			}
			oldOwner := row.UserID
			owner := oldOwner
			if owner == 0 && userID > 0 {
				owner = userID
			}
			unchanged := owner == oldOwner && row.ClipID == clip.ClipID && row.StartAt.Equal(start) &&
				row.DurationMs == clip.DurationMs && row.SampleRate == clip.SampleRate &&
				row.Shift == clip.Shift && row.Aborted == clip.Aborted &&
				row.Size == len(audio) && bytes.Equal(oldAudio, audio)
			if unchanged {
				break
			}
			row.UserID, row.ClipID, row.StartAt = owner, clip.ClipID, start
			row.DurationMs, row.SampleRate, row.Shift = clip.DurationMs, clip.SampleRate, clip.Shift
			row.Aborted, row.Size, row.UpdatedAt = clip.Aborted, len(audio), nowT
			s.sealSleepClipAudio(&row, audio)
			if _, err := tx.NewUpdate().Model((*sleepClipRow)(nil)).
				Set("user_id = ?", row.UserID).Set("clip_id = ?", row.ClipID).Set("start_at = ?", row.StartAt).
				Set("duration_ms = ?", row.DurationMs).Set("sample_rate = ?", row.SampleRate).
				Set("shift = ?", row.Shift).Set("aborted = ?", row.Aborted).Set("size = ?", row.Size).
				Set("updated_at = ?", row.UpdatedAt).Set("row_uid = ?", row.RowUID).
				Set("data = ?", row.Data).Where("id = ?", row.ID).Exec(ctx); err != nil {
				return err
			}
			if owner > 0 {
				affected[owner] = true
			}
		}
		// Bound what one mat may keep: drop the oldest received clips beyond MaxSleepClipsPerDevice.
		count, err := tx.NewSelect().Model((*sleepClipRow)(nil)).Where("device_ref = ?", deviceRef).Count(ctx)
		if err != nil {
			return err
		}
		if excess := count - models.MaxSleepClipsPerDevice; excess > 0 {
			var old []sleepClipRow
			if err := tx.NewSelect().Model(&old).Where("device_ref = ?", deviceRef).Where("id != ?", row.ID).
				OrderExpr("created_at ASC, id ASC").Limit(int64(excess)).Scan(ctx); err != nil {
				return err
			}
			for i := range old {
				if _, err := tx.NewDelete().Model((*sleepClipRow)(nil)).Where("id = ?", old[i].ID).Exec(ctx); err != nil {
					return err
				}
				if old[i].UserID > 0 {
					affected[old[i].UserID] = true
				}
			}
		}
		out = sleepClipModel(&row)
		return bumpSleepClipOwners(ctx, tx, affected)
	})
	if err != nil {
		return models.SleepClip{}, err
	}
	return out, nil
}

// ListSleepClips returns the user's clips that start in [from, to) (see store.BodyStore).
func (s *BodyStore) ListSleepClips(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepClip, error) {
	var rows []sleepClipRow
	q := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID)
	if !from.IsZero() {
		q = q.Where("start_at >= ?", from.UTC())
	}
	if !to.IsZero() {
		q = q.Where("start_at < ?", to.UTC())
	}
	if err := q.OrderExpr("start_at ASC, id ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.SleepClip, 0, len(rows))
	for i := range rows {
		out = append(out, sleepClipModel(&rows[i]))
	}
	return out, nil
}

// SleepClipAudio returns the playback WAV of one of the user's clips (see store.BodyStore).
func (s *BodyStore) SleepClipAudio(ctx context.Context, userID, id int64) ([]byte, error) {
	var row sleepClipRow
	err := s.db.NewSelect().Model(&row).Where("id = ?", id).Where("user_id = ?", userID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.openSleepClipAudio(&row)
}

// ListUnassignedSleepClips lists the unassigned clips of a device in [from, to) (see store.BodyStore).
func (s *BodyStore) ListUnassignedSleepClips(ctx context.Context, deviceRef string, from, to time.Time) ([]models.SleepClip, error) {
	if deviceRef == "" {
		return nil, fmt.Errorf("%w: a device is required", store.ErrInvalid)
	}
	var rows []sleepClipRow
	q := s.db.NewSelect().Model(&rows).Where("device_ref = ?", deviceRef).Where("user_id = 0")
	if !from.IsZero() {
		q = q.Where("start_at >= ?", from.UTC())
	}
	if !to.IsZero() {
		q = q.Where("start_at < ?", to.UTC())
	}
	if err := q.OrderExpr("start_at ASC, id ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.SleepClip, 0, len(rows))
	for i := range rows {
		out = append(out, sleepClipModel(&rows[i]))
	}
	return out, nil
}

// ClaimSleepClips moves the unassigned clips of a device in [from, to) to a user (see store.BodyStore).
func (s *BodyStore) ClaimSleepClips(ctx context.Context, deviceRef string, from, to time.Time, toUserID int64) (int, error) {
	if deviceRef == "" || toUserID <= 0 || from.IsZero() || to.IsZero() || !from.Before(to) {
		return 0, fmt.Errorf("%w: a device, a target user and a window are required", store.ErrInvalid)
	}
	from, to = from.UTC(), to.UTC()
	n := 0
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockSleep(ctx, tx); err != nil {
			return err
		}
		n = 0
		var rows []sleepClipRow
		if err := tx.NewSelect().Model(&rows).Where("device_ref = ?", deviceRef).Where("user_id = 0").
			Where("start_at >= ?", from).Where("start_at < ?", to).OrderExpr("id ASC").Scan(ctx); err != nil {
			return err
		}
		nowT := now()
		for i := range rows {
			r := &rows[i]
			audio, err := s.openSleepClipAudio(r)
			if err != nil {
				return err
			}
			r.UserID, r.UpdatedAt = toUserID, nowT
			s.sealSleepClipAudio(r, audio)
			if _, err := tx.NewUpdate().Model((*sleepClipRow)(nil)).
				Set("user_id = ?", r.UserID).Set("updated_at = ?", r.UpdatedAt).
				Set("row_uid = ?", r.RowUID).Set("data = ?", r.Data).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return store.ErrNotFound
		}
		return bumpBodyVersion(ctx, tx, toUserID)
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// DeleteUnassignedSleepClips deletes the unassigned clips of a device in [from, to) (see store.BodyStore).
func (s *BodyStore) DeleteUnassignedSleepClips(ctx context.Context, deviceRef string, from, to time.Time) (int, error) {
	if deviceRef == "" || from.IsZero() || to.IsZero() || !from.Before(to) {
		return 0, fmt.Errorf("%w: a device and a window are required", store.ErrInvalid)
	}
	from, to = from.UTC(), to.UTC()
	n := 0
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockSleep(ctx, tx); err != nil {
			return err
		}
		res, err := tx.NewDelete().Model((*sleepClipRow)(nil)).Where("device_ref = ?", deviceRef).Where("user_id = 0").
			Where("start_at >= ?", from).Where("start_at < ?", to).Exec(ctx)
		if err != nil {
			return err
		}
		rows, _ := res.RowsAffected()
		n = int(rows)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// DeleteSleepClip deletes one of the user's clips (see store.BodyStore).
func (s *BodyStore) DeleteSleepClip(ctx context.Context, userID, id int64) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockSleep(ctx, tx); err != nil {
			return err
		}
		res, err := tx.NewDelete().Model((*sleepClipRow)(nil)).Where("id = ?", id).Where("user_id = ?", userID).Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return store.ErrNotFound
		}
		return bumpBodyVersion(ctx, tx, userID)
	})
}

// DeleteSleepClipRef deletes the clip of a device by its clip id (see store.BodyStore).
func (s *BodyStore) DeleteSleepClipRef(ctx context.Context, deviceRef, clipID string) error {
	if deviceRef == "" || clipID == "" || len(clipID) > models.MaxSleepClipID {
		return fmt.Errorf("%w: a device and a clip id are required", store.ErrInvalid)
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockSleep(ctx, tx); err != nil {
			return err
		}
		var row sleepClipRow
		err := tx.NewSelect().Model(&row).Column("id", "user_id").
			Where("device_ref = ?", deviceRef).Where("clip_id = ?", clipID).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		res, err := tx.NewDelete().Model((*sleepClipRow)(nil)).Where("id = ?", row.ID).Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return store.ErrNotFound
		}
		if row.UserID > 0 {
			return bumpBodyVersion(ctx, tx, row.UserID)
		}
		return nil
	})
}

// PurgeSleepClips deletes clips received before cutoff in batches (see store.BodyStore).
func (s *BodyStore) PurgeSleepClips(ctx context.Context, cutoff time.Time) (int, error) {
	cutoff = cutoff.UTC()
	total := 0
	for {
		var rows []sleepClipRow
		removed := 0
		err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if err := s.lockSleep(ctx, tx); err != nil {
				return err
			}
			rows = rows[:0]
			removed = 0
			if err := tx.NewSelect().Model(&rows).Column("id", "user_id").Where("created_at < ?", cutoff).
				OrderExpr("id ASC").Limit(int64(sleepPurgeBatch)).Scan(ctx); err != nil {
				return err
			}
			if len(rows) == 0 {
				return nil
			}
			ids := make([]int64, 0, len(rows))
			affected := map[int64]bool{}
			for i := range rows {
				ids = append(ids, rows[i].ID)
				if rows[i].UserID > 0 {
					affected[rows[i].UserID] = true
				}
			}
			res, err := tx.NewDelete().Model((*sleepClipRow)(nil)).Where("id IN (?)", bun.In(ids)).Exec(ctx)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			removed = int(n)
			return bumpSleepClipOwners(ctx, tx, affected)
		})
		if err != nil {
			return total, err
		}
		total += removed
		if len(rows) < sleepPurgeBatch {
			break
		}
	}
	return total, nil
}
