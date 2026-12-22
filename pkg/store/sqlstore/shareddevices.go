package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Shared devices: a device used by a household, who may use it and look after its readings, the
// pointers to readings that wait for an owner, the relay of messages between processes, the notices
// shown to users and the history of moved readings. Nothing here knows what kind of device it is.

type sharedDeviceRow struct {
	bun.BaseModel `bun:"table:shared_devices"`

	ID           int64      `bun:"id,pk,autoincrement"`
	Kind         string     `bun:"kind"`
	Label        string     `bun:"label"`
	TimeZone     string     `bun:"time_zone"`
	Enabled      bool       `bun:"enabled"`
	BatteryLevel *int       `bun:"battery_level"`
	LastSeenAt   *time.Time `bun:"last_seen_at"`
	CreatedAt    time.Time  `bun:"created_at"`
	UpdatedAt    time.Time  `bun:"updated_at"`
	HouseholdID  int64      `bun:"household_id,nullzero"`
}

type deviceMemberRow struct {
	bun.BaseModel `bun:"table:device_members"`

	DeviceID   int64      `bun:"device_id,pk"`
	UserID     int64      `bun:"user_id,pk"`
	Owner      bool       `bun:"owner"`
	State      string     `bun:"state"`
	InvitedBy  *int64     `bun:"invited_by"`
	InvitedAt  time.Time  `bun:"invited_at"`
	AcceptedAt *time.Time `bun:"accepted_at"`
}

type unattributedRefRow struct {
	bun.BaseModel `bun:"table:unattributed_refs"`

	ID         int64     `bun:"id,pk"`
	DeviceID   int64     `bun:"device_id"`
	MeasuredAt time.Time `bun:"measured_at"`
	CreatedAt  time.Time `bun:"created_at"`
	Candidates string    `bun:"candidates"` // sealed JSON list of user ids, or empty
}

type relayRow struct {
	bun.BaseModel `bun:"table:relay_messages"`

	ID        int64     `bun:"id,pk,autoincrement"`
	Channel   string    `bun:"channel"`
	Direction string    `bun:"direction"`
	CreatedAt time.Time `bun:"created_at"`
	Payload   string    `bun:"payload"` // sealed
}

type deviceNoticeRow struct {
	bun.BaseModel `bun:"table:device_notices"`

	ID          int64      `bun:"id,pk,autoincrement"`
	UserID      int64      `bun:"user_id"`
	DeviceID    int64      `bun:"device_id,nullzero"`
	HouseholdID int64      `bun:"household_id,nullzero"`
	Kind        string     `bun:"kind"`
	Text        string     `bun:"text"`
	CreatedAt   time.Time  `bun:"created_at"`
	ReadAt      *time.Time `bun:"read_at"`
}

type deviceMoveRow struct {
	bun.BaseModel `bun:"table:device_moves"`

	ID        int64      `bun:"id,pk,autoincrement"`
	DeviceID  int64      `bun:"device_id"`
	ReadingID int64      `bun:"reading_id"`
	FromUser  int64      `bun:"from_user"`
	ToUser    int64      `bun:"to_user"`
	ByUser    int64      `bun:"by_user"`
	At        time.Time  `bun:"at"`
	UndoneAt  *time.Time `bun:"undone_at"`
}

func unattributedRefContext(id int64) string { return fmt.Sprintf("unattributed_ref:%d", id) }
func relayContext(id int64) string           { return fmt.Sprintf("relay:%d", id) }

// Limits on the text a caller can put in a row.
const (
	maxDeviceKind   = 40
	maxDeviceLabel  = 100
	maxNoticeKind   = 40
	maxNoticeText   = 500
	maxRelayChannel = 100
)

func tooLong(what, v string, max int) error {
	if len(v) > max {
		return fmt.Errorf("%w: the %s is longer than %d bytes", store.ErrInvalid, what, max)
	}
	return nil
}

func validZone(zone string) error {
	if zone == "" {
		return nil
	}
	if _, err := time.LoadLocation(zone); err != nil || zone == "Local" {
		return fmt.Errorf("%w: unknown time zone %q", store.ErrInvalid, zone)
	}
	return nil
}

// affected turns "no row changed" into ErrNotFound.
func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// ---- devices ----

func (r *sharedDeviceRow) model() models.SharedDevice {
	d := models.SharedDevice{ID: r.ID, Kind: r.Kind, Label: r.Label, TimeZone: r.TimeZone, Enabled: r.Enabled,
		BatteryLevel: r.BatteryLevel, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), HouseholdID: r.HouseholdID}
	if r.LastSeenAt != nil {
		t := r.LastSeenAt.UTC()
		d.LastSeenAt = &t
	}
	return d
}

// CreateSharedDevice stores a new device (its ID, CreatedAt and UpdatedAt are set). The kind is
// required and the time zone, when there is one, must be an IANA name. A device made in a household
// counts towards its MaxHouseholdDevices (ErrHouseholdDevicesFull); an unknown one is ErrNotFound.
func (s *Store) CreateSharedDevice(ctx context.Context, d models.SharedDevice) (models.SharedDevice, error) {
	d.Kind, d.Label = strings.TrimSpace(d.Kind), strings.TrimSpace(d.Label)
	if d.Kind == "" {
		return d, fmt.Errorf("%w: a device needs a kind", store.ErrInvalid)
	}
	if err := errors.Join(tooLong("kind", d.Kind, maxDeviceKind), tooLong("label", d.Label, maxDeviceLabel), validZone(d.TimeZone)); err != nil {
		return d, err
	}
	t := now()
	row := sharedDeviceRow{Kind: d.Kind, Label: d.Label, TimeZone: d.TimeZone, Enabled: d.Enabled, BatteryLevel: d.BatteryLevel, CreatedAt: t, UpdatedAt: t, HouseholdID: d.HouseholdID}
	if d.LastSeenAt != nil {
		seen := d.LastSeenAt.UTC()
		row.LastSeenAt = &seen
	}
	insert := func(ctx context.Context, db bun.IDB) error {
		_, err := db.NewInsert().Model(&row).Exec(ctx)
		return err
	}
	var err error
	if row.HouseholdID == 0 {
		err = insert(ctx, s.db)
	} else {
		err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if err := lockHousehold(ctx, tx, row.HouseholdID); err != nil {
				return err
			}
			if err := insert(ctx, tx); err != nil {
				return err
			}
			return checkHouseholdDevices(ctx, tx, row.HouseholdID) // rolls the insert back
		})
	}
	if err != nil {
		return d, err
	}
	return row.model(), nil
}

// GetSharedDevice returns one device, or ErrNotFound.
func (s *Store) GetSharedDevice(ctx context.Context, id int64) (models.SharedDevice, error) {
	var row sharedDeviceRow
	if err := s.db.NewSelect().Model(&row).Where("id = ?", id).Scan(ctx); err != nil {
		return models.SharedDevice{}, notFound(err)
	}
	return row.model(), nil
}

// ListSharedDevices returns every device, oldest first.
func (s *Store) ListSharedDevices(ctx context.Context) ([]models.SharedDevice, error) {
	var rows []sharedDeviceRow
	if err := s.db.NewSelect().Model(&rows).OrderExpr("id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.SharedDevice, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].model())
	}
	return out, nil
}

// UpdateSharedDevice changes the label, the time zone and whether the device is enabled.
func (s *Store) UpdateSharedDevice(ctx context.Context, id int64, label, timeZone string, enabled bool) error {
	label = strings.TrimSpace(label)
	if err := errors.Join(tooLong("label", label, maxDeviceLabel), validZone(timeZone)); err != nil {
		return err
	}
	return affected(s.db.NewUpdate().Model((*sharedDeviceRow)(nil)).Set("label = ?", label).Set("time_zone = ?", timeZone).
		Set("enabled = ?", enabled).Set("updated_at = ?", now()).Where("id = ?", id).Exec(ctx))
}

// TouchSharedDevice records that the device was heard from at the time, and its battery level when
// it reported one (nil leaves the last one).
func (s *Store) TouchSharedDevice(ctx context.Context, id int64, battery *int, at time.Time) error {
	q := s.db.NewUpdate().Model((*sharedDeviceRow)(nil)).Set("last_seen_at = ?", at.UTC())
	if battery != nil {
		q = q.Set("battery_level = ?", *battery)
	}
	return affected(q.Where("id = ?", id).Exec(ctx))
}

// DeleteSharedDevice removes a device with its members, notices, moves and pointers.
func (s *Store) DeleteSharedDevice(ctx context.Context, id int64) error {
	return affected(s.db.NewDelete().Model((*sharedDeviceRow)(nil)).Where("id = ?", id).Exec(ctx))
}

// ---- members ----

func (r *deviceMemberRow) model() models.DeviceMember {
	m := models.DeviceMember{DeviceID: r.DeviceID, UserID: r.UserID, Owner: r.Owner, State: r.State, InvitedBy: r.InvitedBy, InvitedAt: r.InvitedAt.UTC()}
	if r.AcceptedAt != nil {
		t := r.AcceptedAt.UTC()
		m.AcceptedAt = &t
	}
	return m
}

// InviteDeviceMember adds a user to a device as pending (they must accept), or as active when m.State
// is active (an administrator adds them). A user who is already pending or active is ErrExists, as is
// an invitation within store.DeclinedInviteCooldown of the user declining one; after that one who
// declined is invited again. An active member more than MaxActiveDeviceMembers is ErrDeviceFull. An
// unknown device or user is ErrNotFound. InvitedAt and AcceptedAt are set here.
func (s *Store) InviteDeviceMember(ctx context.Context, m models.DeviceMember) error {
	if m.State != models.DeviceMemberPending && m.State != models.DeviceMemberActive {
		return fmt.Errorf("%w: a new member is pending or active", store.ErrInvalid)
	}
	t := now()
	row := deviceMemberRow{DeviceID: m.DeviceID, UserID: m.UserID, Owner: m.Owner, State: m.State, InvitedBy: m.InvitedBy, InvitedAt: t}
	cooled := t // an administrator may add someone who declined a moment ago
	if m.State == models.DeviceMemberActive {
		row.AcceptedAt = &t
	} else {
		cooled = t.Add(-store.DeclinedInviteCooldown)
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockDevice(ctx, tx, m.DeviceID); err != nil {
			return err
		}
		n, err := activeCount(ctx, tx, m.DeviceID)
		if err != nil {
			return err
		}
		res, err := tx.NewInsert().Model(&row).On("CONFLICT (device_id, user_id) DO UPDATE").
			Set("owner = EXCLUDED.owner").Set("state = EXCLUDED.state").Set("invited_by = EXCLUDED.invited_by").
			Set("invited_at = EXCLUDED.invited_at").Set("accepted_at = EXCLUDED.accepted_at").
			Where("device_member_row.state = 'declined' AND device_member_row.invited_at <= ?", cooled).Exec(ctx)
		if isFK(err) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if c, _ := res.RowsAffected(); c == 0 {
			return store.ErrExists
		}
		if m.State == models.DeviceMemberActive && n >= store.MaxActiveDeviceMembers {
			return store.ErrDeviceFull // rolls the insert back
		}
		return nil
	})
}

func activeCount(ctx context.Context, tx bun.Tx, deviceID int64) (int64, error) {
	return tx.NewSelect().Model((*deviceMemberRow)(nil)).Where("device_id = ?", deviceID).Where("state = ?", models.DeviceMemberActive).Count(ctx)
}

// CancelDeviceInvite withdraws a pending invitation. Without one it is ErrNotFound: a member, and
// one who declined (whose cooldown this must not end), are left alone.
func (s *Store) CancelDeviceInvite(ctx context.Context, deviceID, userID int64) error {
	return affected(s.db.NewDelete().Model((*deviceMemberRow)(nil)).Where("device_id = ?", deviceID).Where("user_id = ?", userID).
		Where("state = ?", models.DeviceMemberPending).Exec(ctx))
}

// AcceptDeviceInvite makes a pending membership active. Without a pending invitation it is
// ErrNotFound, and ErrDeviceFull when the device has MaxActiveDeviceMembers active members; the
// count and the change are one step under the device's lock.
func (s *Store) AcceptDeviceInvite(ctx context.Context, deviceID, userID int64) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockDevice(ctx, tx, deviceID); err != nil {
			return err
		}
		n, err := activeCount(ctx, tx, deviceID)
		if err != nil {
			return err
		}
		res, err := tx.NewUpdate().Model((*deviceMemberRow)(nil)).Set("state = ?", models.DeviceMemberActive).Set("accepted_at = ?", now()).
			Where("device_id = ?", deviceID).Where("user_id = ?", userID).Where("state = ?", models.DeviceMemberPending).Exec(ctx)
		if err := affected(res, err); err != nil {
			return err
		}
		if n >= store.MaxActiveDeviceMembers {
			return store.ErrDeviceFull // rolls the change back
		}
		return nil
	})
}

// PurgeDeviceInvites deletes the pending invitations made before the cutoff and returns how many.
func (s *Store) PurgeDeviceInvites(ctx context.Context, before time.Time) (int64, error) {
	return purged(s.db.NewDelete().Model((*deviceMemberRow)(nil)).Where("state = ?", models.DeviceMemberPending).Where("invited_at < ?", before.UTC()).Exec(ctx))
}

// DeclineDeviceInvite refuses a pending invitation. Without one it is ErrNotFound. The row's
// invited_at becomes the time of the answer, from which the cooldown of a new invitation counts.
func (s *Store) DeclineDeviceInvite(ctx context.Context, deviceID, userID int64) error {
	return affected(s.db.NewUpdate().Model((*deviceMemberRow)(nil)).Set("state = ?", models.DeviceMemberDeclined).Set("owner = ?", false).Set("invited_at = ?", now()).
		Where("device_id = ?", deviceID).Where("user_id = ?", userID).Where("state = ?", models.DeviceMemberPending).Exec(ctx))
}

// lockDevice takes the device's row for the transaction, so that two changes of its owners cannot
// each look at the other's old state (PostgreSQL would let both pass). A missing device is ErrNotFound.
func lockDevice(ctx context.Context, tx bun.Tx, id int64) error {
	return affected(tx.ExecContext(ctx, "UPDATE shared_devices SET updated_at = updated_at WHERE id = ?", id))
}

// otherOwner is true when the device has an active owner other than the member: the guard of the
// changes that take an owner away.
const otherOwner = `EXISTS (SELECT 1 FROM device_members o WHERE o.device_id = ? AND o.user_id <> ? AND o.owner = ? AND o.state = 'active')`

// guardedOwnerChange runs one statement that changes no row when it would leave members without an
// owner, and tells a missing member from a refused change. The statement takes the role away, so the
// invitations the member sent and nobody answered are withdrawn with it.
func (s *Store) guardedOwnerChange(ctx context.Context, deviceID, userID int64, query string, args ...any) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockDevice(ctx, tx, deviceID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			_, err := tx.NewDelete().Model((*deviceMemberRow)(nil)).Where("device_id = ?", deviceID).Where("invited_by = ?", userID).
				Where("state = ?", models.DeviceMemberPending).Exec(ctx)
			return err
		}
		exists, err := tx.NewSelect().Model((*deviceMemberRow)(nil)).Where("device_id = ?", deviceID).Where("user_id = ?", userID).Exists(ctx)
		if err != nil {
			return err
		}
		if !exists {
			return store.ErrNotFound
		}
		return store.ErrLastOwner
	})
}

// RemoveDeviceMember removes a member in any state. The last active owner of a
// device that has other active members cannot be removed (ErrLastOwner); the check and the delete
// are one statement under the device's lock. A missing member is ErrNotFound.
func (s *Store) RemoveDeviceMember(ctx context.Context, deviceID, userID int64) error {
	return s.guardedOwnerChange(ctx, deviceID, userID, `DELETE FROM device_members WHERE device_id = ? AND user_id = ? AND NOT (owner = ? AND state = 'active' AND NOT `+otherOwner+
		` AND EXISTS (SELECT 1 FROM device_members a WHERE a.device_id = ? AND a.user_id <> ? AND a.state = 'active'))`,
		deviceID, userID, true, deviceID, userID, true, deviceID, userID)
}

// SetDeviceMemberOwner makes an active member an owner, or takes the role away. Taking it from the
// last owner is ErrLastOwner. A member who is not active is ErrNotFound.
func (s *Store) SetDeviceMemberOwner(ctx context.Context, deviceID, userID int64, owner bool) error {
	if owner {
		return affected(s.db.NewUpdate().Model((*deviceMemberRow)(nil)).Set("owner = ?", true).
			Where("device_id = ?", deviceID).Where("user_id = ?", userID).Where("state = ?", models.DeviceMemberActive).Exec(ctx))
	}
	return s.guardedOwnerChange(ctx, deviceID, userID, `UPDATE device_members SET owner = ? WHERE device_id = ? AND user_id = ? AND state = 'active' AND (owner = ? OR `+otherOwner+`)`,
		false, deviceID, userID, false, deviceID, userID, true)
}

// GetDeviceMember returns one membership, or ErrNotFound.
func (s *Store) GetDeviceMember(ctx context.Context, deviceID, userID int64) (models.DeviceMember, error) {
	var row deviceMemberRow
	if err := s.db.NewSelect().Model(&row).Where("device_id = ?", deviceID).Where("user_id = ?", userID).Scan(ctx); err != nil {
		return models.DeviceMember{}, notFound(err)
	}
	return row.model(), nil
}

func (s *Store) listMembers(ctx context.Context, column string, id int64, order string) ([]models.DeviceMember, error) {
	var rows []deviceMemberRow
	if err := s.db.NewSelect().Model(&rows).Where(column+" = ?", id).OrderExpr(order).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.DeviceMember, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].model())
	}
	return out, nil
}

// ListDeviceMembers returns the members of a device in any state, in the order they were invited.
func (s *Store) ListDeviceMembers(ctx context.Context, deviceID int64) ([]models.DeviceMember, error) {
	return s.listMembers(ctx, "device_id", deviceID, "invited_at, user_id")
}

// ListUserMemberships returns a user's memberships in any state, by device.
func (s *Store) ListUserMemberships(ctx context.Context, userID int64) ([]models.DeviceMember, error) {
	return s.listMembers(ctx, "user_id", userID, "device_id")
}

// ---- readings that wait for an owner ----

func (s *Store) refModel(r *unattributedRefRow) (models.UnattributedRef, error) {
	ref := models.UnattributedRef{ID: r.ID, DeviceID: r.DeviceID, MeasuredAt: r.MeasuredAt.UTC(), CreatedAt: r.CreatedAt.UTC(), Candidates: []int64{}}
	plain, err := s.decrypt(r.Candidates, unattributedRefContext(r.ID))
	if err != nil {
		return ref, fmt.Errorf("unattributed reading %d: %w", r.ID, err)
	}
	if plain != "" {
		if err := json.Unmarshal([]byte(plain), &ref.Candidates); err != nil {
			return ref, fmt.Errorf("unattributed reading %d: %w", r.ID, err)
		}
	}
	return ref, nil
}

func (s *Store) sealCandidates(id int64, ids []int64) string {
	if len(ids) == 0 {
		return ""
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	raw, _ := json.Marshal(slices.Compact(ids)) // a list of numbers always marshals
	return s.encrypt(string(raw), unattributedRefContext(id))
}

// AddUnattributedRef stores the pointer to a group the body service holds for a device. The id is the
// body service's. The same id twice is ErrExists and an unknown device ErrNotFound.
func (s *Store) AddUnattributedRef(ctx context.Context, ref models.UnattributedRef) error {
	row := unattributedRefRow{ID: ref.ID, DeviceID: ref.DeviceID, MeasuredAt: ref.MeasuredAt.UTC(), CreatedAt: now(), Candidates: s.sealCandidates(ref.ID, ref.Candidates)}
	_, err := s.db.NewInsert().Model(&row).Exec(ctx)
	switch {
	case isUnique(err):
		return store.ErrExists
	case isFK(err):
		return store.ErrNotFound
	}
	return err
}

func (s *Store) readRefs(ctx context.Context, q *bun.SelectQuery) ([]models.UnattributedRef, error) {
	var rows []unattributedRefRow
	if err := q.Model(&rows).OrderExpr("measured_at DESC, id DESC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.UnattributedRef, 0, len(rows))
	for i := range rows {
		ref, err := s.refModel(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, nil
}

// SetUnattributedCandidates replaces the candidates of a pointer of the device.
func (s *Store) SetUnattributedCandidates(ctx context.Context, deviceID, id int64, candidates []int64) error {
	return affected(s.db.NewUpdate().Model((*unattributedRefRow)(nil)).Set("candidates = ?", s.sealCandidates(id, candidates)).
		Where("id = ?", id).Where("device_id = ?", deviceID).Exec(ctx))
}

// ListUnattributedRefs lists the pointers of one device, newest first.
func (s *Store) ListUnattributedRefs(ctx context.Context, deviceID int64) ([]models.UnattributedRef, error) {
	return s.readRefs(ctx, s.db.NewSelect().Where("device_id = ?", deviceID))
}

// ListUnattributedRefsForUser lists the pointers, of every device, that name the user as a possible
// owner, newest first.
func (s *Store) ListUnattributedRefsForUser(ctx context.Context, userID int64) ([]models.UnattributedRef, error) {
	all, err := s.readRefs(ctx, s.db.NewSelect().Where("candidates <> ''"))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(r models.UnattributedRef) bool { return !slices.Contains(r.Candidates, userID) }), nil
}

// GetUnattributedRef returns one pointer, or ErrNotFound.
func (s *Store) GetUnattributedRef(ctx context.Context, id int64) (models.UnattributedRef, error) {
	var row unattributedRefRow
	if err := s.db.NewSelect().Model(&row).Where("id = ?", id).Scan(ctx); err != nil {
		return models.UnattributedRef{}, notFound(err)
	}
	return s.refModel(&row)
}

// DeleteUnattributedRef removes one pointer, or returns ErrNotFound.
func (s *Store) DeleteUnattributedRef(ctx context.Context, id int64) error {
	return affected(s.db.NewDelete().Model((*unattributedRefRow)(nil)).Where("id = ?", id).Exec(ctx))
}

// RemoveUnattributedCandidate takes a user off the sealed candidates of a pointer, or returns
// ErrNotFound when there is no pointer that names them.
func (s *Store) RemoveUnattributedCandidate(ctx context.Context, id, userID int64) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The row is locked first, so that two people rejecting at once do not undo each other.
		if err := affected(tx.ExecContext(ctx, "UPDATE unattributed_refs SET candidates = candidates WHERE id = ?", id)); err != nil {
			return err
		}
		var row unattributedRefRow
		if err := tx.NewSelect().Model(&row).Where("id = ?", id).Scan(ctx); err != nil {
			return err
		}
		ref, err := s.refModel(&row)
		if err != nil {
			return err
		}
		if !slices.Contains(ref.Candidates, userID) {
			return store.ErrNotFound
		}
		kept := slices.DeleteFunc(ref.Candidates, func(u int64) bool { return u == userID })
		_, err = tx.NewUpdate().Model((*unattributedRefRow)(nil)).Set("candidates = ?", s.sealCandidates(id, kept)).Where("id = ?", id).Exec(ctx)
		return err
	})
}

// TrimUnattributedRefs keeps the newest keep pointers of a device (by id, as the body service keeps
// its groups) and deletes the others.
func (s *Store) TrimUnattributedRefs(ctx context.Context, deviceID int64, keep int) error {
	// The subquery is NULL, and so nothing is deleted, while there are no more than keep.
	_, err := s.db.ExecContext(ctx, `DELETE FROM unattributed_refs WHERE device_id = ? AND id <= (
		SELECT id FROM unattributed_refs WHERE device_id = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`, deviceID, deviceID, keep)
	return err
}

// PurgeUnattributedRefs deletes the pointers created before the cutoff and returns how many.
func (s *Store) PurgeUnattributedRefs(ctx context.Context, before time.Time) (int64, error) {
	return purged(s.db.NewDelete().Model((*unattributedRefRow)(nil)).Where("created_at < ?", before.UTC()).Exec(ctx))
}

func purged(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// dropCandidate removes a user from the sealed candidates of every pointer, in the transaction that
// deletes the user. A pointer that is left with nobody stays: the owners of its device can still
// assign it.
func (s *Store) dropCandidate(ctx context.Context, tx bun.Tx, userID int64) error {
	var rows []unattributedRefRow
	if err := tx.NewSelect().Model(&rows).Where("candidates <> ''").Scan(ctx); err != nil {
		return err
	}
	for i := range rows {
		ref, err := s.refModel(&rows[i])
		if err != nil {
			return err
		}
		if !slices.Contains(ref.Candidates, userID) {
			continue
		}
		kept := slices.DeleteFunc(ref.Candidates, func(id int64) bool { return id == userID })
		if _, err := tx.NewUpdate().Model((*unattributedRefRow)(nil)).Set("candidates = ?", s.sealCandidates(ref.ID, kept)).Where("id = ?", ref.ID).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ---- relay ----

// AppendRelayMessage stores a message for a channel and direction and returns its id. The payload is
// sealed, with a context that names the row, so it is written in two steps in one transaction.
func (s *Store) AppendRelayMessage(ctx context.Context, channel, direction, payload string) (int64, error) {
	if channel == "" || direction == "" {
		return 0, fmt.Errorf("%w: a message needs a channel and a direction", store.ErrInvalid)
	}
	if err := errors.Join(tooLong("channel", channel, maxRelayChannel), tooLong("direction", direction, maxRelayChannel)); err != nil {
		return 0, err
	}
	row := relayRow{Channel: channel, Direction: direction, CreatedAt: now()}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewUpdate().Model((*relayRow)(nil)).Set("payload = ?", s.encrypt(payload, relayContext(row.ID))).Where("id = ?", row.ID).Exec(ctx)
		return err
	})
	return row.ID, err
}

// ReadRelayMessages returns up to limit messages of a channel with an id above afterID, oldest first.
// An empty direction means both.
func (s *Store) ReadRelayMessages(ctx context.Context, channel, direction string, afterID int64, limit int) ([]models.RelayMessage, error) {
	var rows []relayRow
	q := s.db.NewSelect().Model(&rows).Where("channel = ?", channel).Where("id > ?", afterID).OrderExpr("id").Limit(int64(max(limit, 1)))
	if direction != "" {
		q = q.Where("direction = ?", direction)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.RelayMessage, 0, len(rows))
	for _, r := range rows {
		payload, err := s.decrypt(r.Payload, relayContext(r.ID))
		if err != nil {
			return nil, fmt.Errorf("relay message %d: %w", r.ID, err)
		}
		out = append(out, models.RelayMessage{ID: r.ID, Channel: r.Channel, Direction: r.Direction, CreatedAt: r.CreatedAt.UTC(), Payload: payload})
	}
	return out, nil
}

// DeleteRelayMessages removes the delivered messages of a channel and direction, up to and including
// the id, and returns how many.
func (s *Store) DeleteRelayMessages(ctx context.Context, channel, direction string, upToID int64) (int64, error) {
	return purged(s.db.NewDelete().Model((*relayRow)(nil)).Where("channel = ?", channel).Where("direction = ?", direction).Where("id <= ?", upToID).Exec(ctx))
}

// DeleteRelayMessage removes one delivered message; one that is gone already is no error.
func (s *Store) DeleteRelayMessage(ctx context.Context, id int64) error {
	_, err := s.db.NewDelete().Model((*relayRow)(nil)).Where("id = ?", id).Exec(ctx)
	return err
}

// LastRelayMessageID returns the highest id of a channel and direction, 0 for none: where a reader
// that wants only what comes next starts.
func (s *Store) LastRelayMessageID(ctx context.Context, channel, direction string) (int64, error) {
	var id int64
	err := s.db.NewSelect().Model((*relayRow)(nil)).ColumnExpr("COALESCE(MAX(id), 0)").
		Where("channel = ?", channel).Where("direction = ?", direction).Scan(ctx, &id)
	return id, err
}

// PurgeRelayMessages deletes the messages created before the cutoff and returns how many.
func (s *Store) PurgeRelayMessages(ctx context.Context, before time.Time) (int64, error) {
	return purged(s.db.NewDelete().Model((*relayRow)(nil)).Where("created_at < ?", before.UTC()).Exec(ctx))
}

// ---- notices ----

func (r *deviceNoticeRow) model() models.DeviceNotice {
	n := models.DeviceNotice{ID: r.ID, UserID: r.UserID, DeviceID: r.DeviceID, HouseholdID: r.HouseholdID, Kind: r.Kind, Text: r.Text, CreatedAt: r.CreatedAt.UTC()}
	if r.ReadAt != nil {
		t := r.ReadAt.UTC()
		n.ReadAt = &t
	}
	return n
}

// AddDeviceNotice stores a notice for a user (its ID and CreatedAt are set), about a device, a
// household, both or neither. The notice goes when what it is about is deleted. An unknown user,
// device or household is ErrNotFound.
func (s *Store) AddDeviceNotice(ctx context.Context, n models.DeviceNotice) (models.DeviceNotice, error) {
	if n.Kind == "" || n.Text == "" {
		return n, fmt.Errorf("%w: a notice needs a kind and a text", store.ErrInvalid)
	}
	if err := errors.Join(tooLong("kind", n.Kind, maxNoticeKind), tooLong("text", n.Text, maxNoticeText)); err != nil {
		return n, err
	}
	row := deviceNoticeRow{UserID: n.UserID, DeviceID: n.DeviceID, HouseholdID: n.HouseholdID, Kind: n.Kind, Text: n.Text, CreatedAt: now()}
	_, err := s.db.NewInsert().Model(&row).Exec(ctx)
	if isFK(err) {
		return n, store.ErrNotFound
	}
	if err != nil {
		return n, err
	}
	return row.model(), nil
}

// ListDeviceNotices returns a user's notices, newest first; unreadOnly leaves out the read ones and a
// limit of 0 means 100.
func (s *Store) ListDeviceNotices(ctx context.Context, userID int64, unreadOnly bool, limit int) ([]models.DeviceNotice, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows []deviceNoticeRow
	q := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID).OrderExpr("id DESC").Limit(int64(limit))
	if unreadOnly {
		q = q.Where("read_at IS NULL")
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.DeviceNotice, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].model())
	}
	return out, nil
}

// MarkDeviceNoticesRead marks the user's unread notices read: the ones with these ids, or all of
// them when ids is empty. It returns how many changed. Another user's notice is never touched.
func (s *Store) MarkDeviceNoticesRead(ctx context.Context, userID int64, ids []int64) (int64, error) {
	q := s.db.NewUpdate().Model((*deviceNoticeRow)(nil)).Set("read_at = ?", now()).Where("user_id = ?", userID).Where("read_at IS NULL")
	if len(ids) > 0 {
		q = q.Where("id IN (?)", bun.In(ids))
	}
	return purged(q.Exec(ctx))
}

// PurgeDeviceNotices deletes the notices created before the cutoff and returns how many.
func (s *Store) PurgeDeviceNotices(ctx context.Context, before time.Time) (int64, error) {
	return purged(s.db.NewDelete().Model((*deviceNoticeRow)(nil)).Where("created_at < ?", before.UTC()).Exec(ctx))
}

// ---- moves ----

func (r *deviceMoveRow) model() models.DeviceMove {
	m := models.DeviceMove{ID: r.ID, DeviceID: r.DeviceID, ReadingID: r.ReadingID, FromUser: r.FromUser, ToUser: r.ToUser, ByUser: r.ByUser, At: r.At.UTC()}
	if r.UndoneAt != nil {
		t := r.UndoneAt.UTC()
		m.UndoneAt = &t
	}
	return m
}

// RecordDeviceMove stores a move (its ID and At are set). An unknown device is ErrNotFound.
func (s *Store) RecordDeviceMove(ctx context.Context, m models.DeviceMove) (models.DeviceMove, error) {
	row := deviceMoveRow{DeviceID: m.DeviceID, ReadingID: m.ReadingID, FromUser: m.FromUser, ToUser: m.ToUser, ByUser: m.ByUser, At: now()}
	_, err := s.db.NewInsert().Model(&row).Exec(ctx)
	if isFK(err) {
		return m, store.ErrNotFound
	}
	if err != nil {
		return m, err
	}
	return row.model(), nil
}

// GetDeviceMove returns one move, or ErrNotFound.
func (s *Store) GetDeviceMove(ctx context.Context, id int64) (models.DeviceMove, error) {
	var row deviceMoveRow
	if err := s.db.NewSelect().Model(&row).Where("id = ?", id).Scan(ctx); err != nil {
		return models.DeviceMove{}, notFound(err)
	}
	return row.model(), nil
}

func (s *Store) listMoves(ctx context.Context, q func(*bun.SelectQuery) *bun.SelectQuery, limit int) ([]models.DeviceMove, error) {
	var rows []deviceMoveRow
	sel := q(s.db.NewSelect().Model(&rows)).OrderExpr("id DESC")
	if limit > 0 {
		sel = sel.Limit(int64(limit))
	}
	if err := sel.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.DeviceMove, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].model())
	}
	return out, nil
}

// ListDeviceMoves returns the moves of a device, newest first (a limit of 0 means all).
func (s *Store) ListDeviceMoves(ctx context.Context, deviceID int64, limit int) ([]models.DeviceMove, error) {
	return s.listMoves(ctx, func(q *bun.SelectQuery) *bun.SelectQuery { return q.Where("device_id = ?", deviceID) }, limit)
}

// ListUserDeviceMoves returns the moves the user took part in (as the one who lost the reading, the
// one who got it or the one who did it), newest first.
func (s *Store) ListUserDeviceMoves(ctx context.Context, userID int64) ([]models.DeviceMove, error) {
	return s.listMoves(ctx, func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Where("from_user = ? OR to_user = ? OR by_user = ?", userID, userID, userID)
	}, 0)
}

// MarkDeviceMoveUndone notes that a move was undone. A move that does not exist, or was undone
// already, is ErrNotFound.
func (s *Store) MarkDeviceMoveUndone(ctx context.Context, id int64) error {
	return affected(s.db.NewUpdate().Model((*deviceMoveRow)(nil)).Set("undone_at = ?", now()).Where("id = ?", id).Where("undone_at IS NULL").Exec(ctx))
}
