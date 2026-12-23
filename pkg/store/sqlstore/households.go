package sqlstore

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Households: the users who share devices. Every change of the members or devices of a household
// takes its row first (lockHousehold), so that two changes cannot each look at the other's old state.

type householdRow struct {
	bun.BaseModel `bun:"table:households"`

	ID        int64     `bun:"id,pk,autoincrement"`
	Name      string    `bun:"name"`
	CreatedBy int64     `bun:"created_by"`
	CreatedAt time.Time `bun:"created_at"`
	UpdatedAt time.Time `bun:"updated_at"`
}

type householdMemberRow struct {
	bun.BaseModel `bun:"table:household_members"`

	HouseholdID int64      `bun:"household_id,pk"`
	UserID      int64      `bun:"user_id,pk"`
	Owner       bool       `bun:"owner"`
	State       string     `bun:"state"`
	InvitedBy   *int64     `bun:"invited_by"`
	InvitedAt   time.Time  `bun:"invited_at"`
	AcceptedAt  *time.Time `bun:"accepted_at"`
}

const maxHouseholdName = 100

func (r *householdRow) model() models.Household {
	return models.Household{ID: r.ID, Name: r.Name, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
}

func (r *householdMemberRow) model() models.HouseholdMember {
	m := models.HouseholdMember{HouseholdID: r.HouseholdID, UserID: r.UserID, Owner: r.Owner, State: r.State, InvitedBy: r.InvitedBy, InvitedAt: r.InvitedAt.UTC()}
	if r.AcceptedAt != nil {
		t := r.AcceptedAt.UTC()
		m.AcceptedAt = &t
	}
	return m
}

func householdName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: a household needs a name", store.ErrInvalid)
	}
	return name, tooLong("name", name, maxHouseholdName)
}

// ---- households ----

// CreateHousehold stores a household with ownerID as its first owner. An unknown owner is
// ErrNotFound.
func (s *Store) CreateHousehold(ctx context.Context, h models.Household, ownerID int64) (models.Household, error) {
	name, err := householdName(h.Name)
	if err != nil {
		return h, err
	}
	if err := accountOnly(ctx, s.db, ownerID); err != nil {
		return h, err
	}
	t := now()
	row := householdRow{Name: name, CreatedBy: h.CreatedBy, CreatedAt: t, UpdatedAt: t}
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
			return err
		}
		m := householdMemberRow{HouseholdID: row.ID, UserID: ownerID, Owner: true, State: models.HouseholdMemberActive, InvitedAt: t, AcceptedAt: &t}
		if h.CreatedBy != ownerID {
			m.InvitedBy = &h.CreatedBy
		}
		_, err := tx.NewInsert().Model(&m).Exec(ctx)
		if isFK(err) {
			return store.ErrNotFound
		}
		return err
	})
	if err != nil {
		return h, err
	}
	return row.model(), nil
}

// GetHousehold returns one household, or ErrNotFound.
func (s *Store) GetHousehold(ctx context.Context, id int64) (models.Household, error) {
	var row householdRow
	if err := s.db.NewSelect().Model(&row).Where("id = ?", id).Scan(ctx); err != nil {
		return models.Household{}, notFound(err)
	}
	return row.model(), nil
}

// ListHouseholds returns every household, oldest first.
func (s *Store) ListHouseholds(ctx context.Context) ([]models.Household, error) {
	var rows []householdRow
	if err := s.db.NewSelect().Model(&rows).OrderExpr("id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.Household, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].model())
	}
	return out, nil
}

// RenameHousehold changes the name. A missing household is ErrNotFound.
func (s *Store) RenameHousehold(ctx context.Context, id int64, name string) error {
	name, err := householdName(name)
	if err != nil {
		return err
	}
	return affected(s.db.NewUpdate().Model((*householdRow)(nil)).Set("name = ?", name).Set("updated_at = ?", now()).Where("id = ?", id).Exec(ctx))
}

// DeleteHousehold removes the household with its members and notices, and unbinds and disables the
// devices it still has. A missing household is ErrNotFound.
func (s *Store) DeleteHousehold(ctx context.Context, id int64) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockHousehold(ctx, tx, id); err != nil {
			return err
		}
		return s.removeHousehold(ctx, tx, id)
	})
}

// removeHousehold disables the devices (their references are set to NULL by the database), removes the
// household's profiles and deletes the household.
func (s *Store) removeHousehold(ctx context.Context, tx bun.Tx, id int64) error {
	var profiles []int64
	if err := tx.NewSelect().Model((*userRow)(nil)).Column("id").Where("profile_household_id = ?", id).Scan(ctx, &profiles); err != nil {
		return err
	}
	for _, p := range profiles {
		if err := s.removeProfile(ctx, tx, p); err != nil {
			return err
		}
	}
	if _, err := tx.NewUpdate().Model((*sharedDeviceRow)(nil)).Set("enabled = ?", false).Set("updated_at = ?", now()).Where("household_id = ?", id).Exec(ctx); err != nil {
		return err
	}
	_, err := tx.NewDelete().Model((*householdRow)(nil)).Where("id = ?", id).Exec(ctx)
	return err
}

// dropEmptyHouseholds removes those of the households that have no active member with an account
// left: a household of profiles only could be looked after by nobody.
func (s *Store) dropEmptyHouseholds(ctx context.Context, tx bun.Tx, ids []int64) error {
	for _, id := range ids {
		n, err := tx.NewSelect().Model((*householdMemberRow)(nil)).Where("household_id = ?", id).Where("state = ?", models.HouseholdMemberActive).
			Where("user_id IN (SELECT id FROM users WHERE " + isAccount + ")").Count(ctx)
		if err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if err := s.removeHousehold(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// lockHousehold takes the household's row for the transaction (PostgreSQL would let two changes of
// its owners both pass otherwise). A missing household is ErrNotFound.
func lockHousehold(ctx context.Context, tx bun.Tx, id int64) error {
	return affected(tx.ExecContext(ctx, "UPDATE households SET updated_at = updated_at WHERE id = ?", id))
}

// lockUserHouseholds locks the households the user has a place in, and returns their ids.
func lockUserHouseholds(ctx context.Context, tx bun.Tx, userID int64) ([]int64, error) {
	if _, err := tx.ExecContext(ctx, "UPDATE households SET updated_at = updated_at WHERE id IN (SELECT household_id FROM household_members WHERE user_id = ?)", userID); err != nil {
		return nil, err
	}
	var ids []int64
	err := tx.NewSelect().Model((*householdMemberRow)(nil)).ColumnExpr("household_id").Where("user_id = ?", userID).Scan(ctx, &ids)
	return ids, err
}

// ---- members ----

func householdMembers(ctx context.Context, tx bun.Tx, householdID int64, state string) (int64, error) {
	return tx.NewSelect().Model((*householdMemberRow)(nil)).Where("household_id = ?", householdID).Where("state = ?", state).Count(ctx)
}

// mayChangeMembers is ErrNotOwner unless the actor is an active owner of the household or an
// administrator. It reads inside the transaction that holds the household's lock, so that an owner
// who was demoted or removed a moment ago can change nothing any more.
func mayChangeMembers(ctx context.Context, tx bun.Tx, householdID, actorID int64) error {
	ok, err := tx.NewSelect().Model((*householdMemberRow)(nil)).Where("household_id = ?", householdID).Where("user_id = ?", actorID).
		Where("owner = ?", true).Where("state = ?", models.HouseholdMemberActive).Exists(ctx)
	if err != nil || ok {
		return err
	}
	ok, err = tx.NewSelect().Model((*userRow)(nil)).Where("id = ?", actorID).Where("role = ?", models.RoleAdmin).Exists(ctx)
	if err == nil && !ok {
		err = store.ErrNotOwner
	}
	return err
}

// InviteHouseholdMember adds a user as pending (they must accept), or as active when m.State is
// active (an administrator adds them). A user who is already pending or active is ErrExists, as is an
// invitation within store.DeclinedInviteCooldown of the user declining one; after that one who
// declined is invited again. An active member more than MaxHouseholdMembers is ErrHouseholdFull, an
// invitation more than MaxPendingHouseholdInvites is ErrTooManyInvites. An unknown household or user
// is ErrNotFound. InvitedAt and AcceptedAt are set here. actorID must be an owner or an
// administrator (ErrNotOwner).
func (s *Store) InviteHouseholdMember(ctx context.Context, actorID int64, m models.HouseholdMember) error {
	if m.State != models.HouseholdMemberPending && m.State != models.HouseholdMemberActive {
		return fmt.Errorf("%w: a new member is pending or active", store.ErrInvalid)
	}
	if err := accountOnly(ctx, s.db, m.UserID); err != nil { // a profile is in one household, from its start
		return err
	}
	t := now()
	row := householdMemberRow{HouseholdID: m.HouseholdID, UserID: m.UserID, Owner: m.Owner, State: m.State, InvitedBy: m.InvitedBy, InvitedAt: t}
	cooled, limit, full := t, int64(store.MaxHouseholdMembers), store.ErrHouseholdFull // an administrator may add someone who declined a moment ago
	if m.State == models.HouseholdMemberActive {
		row.AcceptedAt = &t
	} else {
		cooled, limit, full = t.Add(-store.DeclinedInviteCooldown), store.MaxPendingHouseholdInvites, store.ErrTooManyInvites
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockHousehold(ctx, tx, m.HouseholdID); err != nil {
			return err
		}
		if err := mayChangeMembers(ctx, tx, m.HouseholdID, actorID); err != nil {
			return err
		}
		n, err := householdMembers(ctx, tx, m.HouseholdID, m.State)
		if err != nil {
			return err
		}
		res, err := tx.NewInsert().Model(&row).On("CONFLICT (household_id, user_id) DO UPDATE").
			Set("owner = EXCLUDED.owner").Set("state = EXCLUDED.state").Set("invited_by = EXCLUDED.invited_by").
			Set("invited_at = EXCLUDED.invited_at").Set("accepted_at = EXCLUDED.accepted_at").
			Where("household_member_row.state = 'declined' AND household_member_row.invited_at <= ?", cooled).Exec(ctx)
		if isFK(err) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if c, _ := res.RowsAffected(); c == 0 {
			return store.ErrExists
		}
		if n >= limit {
			return full // rolls the insert back
		}
		return nil
	})
}

// AcceptHouseholdInvite makes a pending membership active. Without a pending invitation it is
// ErrNotFound, and ErrHouseholdFull when the household has MaxHouseholdMembers active members.
func (s *Store) AcceptHouseholdInvite(ctx context.Context, householdID, userID int64) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockHousehold(ctx, tx, householdID); err != nil {
			return err
		}
		n, err := householdMembers(ctx, tx, householdID, models.HouseholdMemberActive)
		if err != nil {
			return err
		}
		res, err := tx.NewUpdate().Model((*householdMemberRow)(nil)).Set("state = ?", models.HouseholdMemberActive).Set("accepted_at = ?", now()).
			Where("household_id = ?", householdID).Where("user_id = ?", userID).Where("state = ?", models.HouseholdMemberPending).Exec(ctx)
		if err := affected(res, err); err != nil {
			return err
		}
		if n >= store.MaxHouseholdMembers {
			return store.ErrHouseholdFull // rolls the change back
		}
		return nil
	})
}

// DeclineHouseholdInvite refuses a pending invitation. Without one it is ErrNotFound. The row's
// invited_at becomes the time of the answer, from which the cooldown of a new invitation counts.
func (s *Store) DeclineHouseholdInvite(ctx context.Context, householdID, userID int64) error {
	return affected(s.db.NewUpdate().Model((*householdMemberRow)(nil)).Set("state = ?", models.HouseholdMemberDeclined).Set("owner = ?", false).Set("invited_at = ?", now()).
		Where("household_id = ?", householdID).Where("user_id = ?", userID).Where("state = ?", models.HouseholdMemberPending).Exec(ctx))
}

// CancelHouseholdInvite withdraws a pending invitation. Without one it is ErrNotFound: a member, and
// one who declined (whose cooldown this must not end), are left alone.
func (s *Store) CancelHouseholdInvite(ctx context.Context, householdID, userID int64) error {
	return affected(s.db.NewDelete().Model((*householdMemberRow)(nil)).Where("household_id = ?", householdID).Where("user_id = ?", userID).
		Where("state = ?", models.HouseholdMemberPending).Exec(ctx))
}

// PurgeHouseholdInvites deletes the pending invitations made before the cutoff and returns how many.
func (s *Store) PurgeHouseholdInvites(ctx context.Context, before time.Time) (int64, error) {
	return purged(s.db.NewDelete().Model((*householdMemberRow)(nil)).Where("state = ?", models.HouseholdMemberPending).Where("invited_at < ?", before.UTC()).Exec(ctx))
}

// otherHouseholdOwner is true when the household has an active owner other than the member: the guard
// of the changes that take an owner away.
const otherHouseholdOwner = `EXISTS (SELECT 1 FROM household_members o WHERE o.household_id = ? AND o.user_id <> ? AND o.owner = ? AND o.state = 'active')`

// guardedHouseholdChange runs one statement that changes no row when it would take the last owner
// away, and tells a missing member (none that matches exists) from a refused change. The statement
// takes the role away, so the invitations the member sent and nobody answered are withdrawn with it,
// and a household that has no active member left is removed.
func (s *Store) guardedHouseholdChange(ctx context.Context, actorID, householdID, userID int64, self bool, exists func(*bun.SelectQuery) *bun.SelectQuery, query string, args ...any) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockHousehold(ctx, tx, householdID); err != nil {
			return err
		}
		if !self || actorID != userID {
			if err := mayChangeMembers(ctx, tx, householdID, actorID); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			found, err := exists(tx.NewSelect().Model((*householdMemberRow)(nil)).Where("household_id = ?", householdID).Where("user_id = ?", userID)).Exists(ctx)
			if err != nil {
				return err
			}
			if !found {
				return store.ErrNotFound
			}
			return store.ErrLastOwner
		}
		if _, err := tx.NewDelete().Model((*householdMemberRow)(nil)).Where("household_id = ?", householdID).Where("invited_by = ?", userID).
			Where("state = ?", models.HouseholdMemberPending).Exec(ctx); err != nil {
			return err
		}
		return s.dropEmptyHouseholds(ctx, tx, []int64{householdID})
	})
}

// RemoveHouseholdMember removes a member in any state. The last active owner cannot be removed
// (ErrLastOwner): one who is alone deletes the household instead. A missing member is ErrNotFound.
// Removing someone else needs actorID to be an owner or an administrator (ErrNotOwner).
func (s *Store) RemoveHouseholdMember(ctx context.Context, actorID, householdID, userID int64) error {
	if err := accountOnly(ctx, s.db, userID); err != nil { // a profile goes with DeleteProfile
		return err
	}
	return s.guardedHouseholdChange(ctx, actorID, householdID, userID, true, func(q *bun.SelectQuery) *bun.SelectQuery { return q },
		`DELETE FROM household_members WHERE household_id = ? AND user_id = ? AND NOT (owner = ? AND state = 'active' AND NOT `+otherHouseholdOwner+`)`,
		householdID, userID, true, householdID, userID, true)
}

// SetHouseholdMemberOwner makes an active member an owner, or takes the role away. Taking it from the
// last owner is ErrLastOwner. A member who is not active is ErrNotFound. actorID must be an owner or
// an administrator (ErrNotOwner).
func (s *Store) SetHouseholdMemberOwner(ctx context.Context, actorID, householdID, userID int64, owner bool) error {
	if err := accountOnly(ctx, s.db, userID); err != nil {
		return err
	}
	if owner {
		return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if err := lockHousehold(ctx, tx, householdID); err != nil {
				return err
			}
			if err := mayChangeMembers(ctx, tx, householdID, actorID); err != nil {
				return err
			}
			return affected(tx.NewUpdate().Model((*householdMemberRow)(nil)).Set("owner = ?", true).
				Where("household_id = ?", householdID).Where("user_id = ?", userID).Where("state = ?", models.HouseholdMemberActive).Exec(ctx))
		})
	}
	active := func(q *bun.SelectQuery) *bun.SelectQuery { return q.Where("state = ?", models.HouseholdMemberActive) }
	return s.guardedHouseholdChange(ctx, actorID, householdID, userID, false, active,
		`UPDATE household_members SET owner = ? WHERE household_id = ? AND user_id = ? AND state = 'active' AND (owner = ? OR `+otherHouseholdOwner+`)`,
		false, householdID, userID, false, householdID, userID, true)
}

// GetHouseholdMember returns one membership, or ErrNotFound.
func (s *Store) GetHouseholdMember(ctx context.Context, householdID, userID int64) (models.HouseholdMember, error) {
	var row householdMemberRow
	if err := s.db.NewSelect().Model(&row).Where("household_id = ?", householdID).Where("user_id = ?", userID).Scan(ctx); err != nil {
		return models.HouseholdMember{}, notFound(err)
	}
	return row.model(), nil
}

func (s *Store) listHouseholdMembers(ctx context.Context, column string, id int64, order string) ([]models.HouseholdMember, error) {
	var rows []householdMemberRow
	if err := s.db.NewSelect().Model(&rows).Where(column+" = ?", id).OrderExpr(order).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.HouseholdMember, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].model())
	}
	return out, nil
}

// ListHouseholdMembers returns the members of a household in any state, in the order they were
// invited.
func (s *Store) ListHouseholdMembers(ctx context.Context, householdID int64) ([]models.HouseholdMember, error) {
	return s.listHouseholdMembers(ctx, "household_id", householdID, "invited_at, user_id")
}

// ListUserHouseholdMemberships returns a user's memberships in any state, by household.
func (s *Store) ListUserHouseholdMemberships(ctx context.Context, userID int64) ([]models.HouseholdMember, error) {
	return s.listHouseholdMembers(ctx, "user_id", userID, "household_id")
}

// ---- devices of a household ----

// ListHouseholdDevices returns the devices bound to a household, oldest first.
func (s *Store) ListHouseholdDevices(ctx context.Context, householdID int64) ([]models.SharedDevice, error) {
	var rows []sharedDeviceRow
	if err := s.db.NewSelect().Model(&rows).Where("household_id = ?", householdID).OrderExpr("id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.SharedDevice, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].model())
	}
	return out, nil
}

// checkHouseholdDevices is ErrHouseholdDevicesFull when the household has more devices than allowed,
// for the transaction that added one to roll back.
func checkHouseholdDevices(ctx context.Context, tx bun.Tx, householdID int64) error {
	n, err := tx.NewSelect().Model((*sharedDeviceRow)(nil)).Where("household_id = ?", householdID).Count(ctx)
	if err == nil && n > store.MaxHouseholdDevices {
		err = store.ErrHouseholdDevicesFull
	}
	return err
}

// BindSharedDevice puts an unbound device in a household. A missing device or household is
// ErrNotFound, a device that is bound already ErrExists and a household with MaxHouseholdDevices
// ErrHouseholdDevicesFull.
func (s *Store) BindSharedDevice(ctx context.Context, deviceID, householdID int64) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockHousehold(ctx, tx, householdID); err != nil {
			return err
		}
		res, err := tx.NewUpdate().Model((*sharedDeviceRow)(nil)).Set("household_id = ?", householdID).Set("updated_at = ?", now()).
			Where("id = ?", deviceID).Where("household_id IS NULL").Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			found, err := tx.NewSelect().Model((*sharedDeviceRow)(nil)).Where("id = ?", deviceID).Exists(ctx)
			if err != nil {
				return err
			}
			if !found {
				return store.ErrNotFound
			}
			return store.ErrExists
		}
		return checkHouseholdDevices(ctx, tx, householdID)
	})
}
