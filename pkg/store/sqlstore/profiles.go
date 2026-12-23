package sqlstore

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Guest and child profiles of a household (design section 24.13): rows of users that nobody can sign
// in to. A row is an account or a profile from its first moment to its last, so a check before a
// write is enough.

// isAccount selects the users that are accounts.
const isAccount = "profile_household_id IS NULL"

// accountOnly is ErrNotFound for a profile, which has no way of signing in and never gets one.
func accountOnly(ctx context.Context, db bun.IDB, userID int64) error {
	profile, err := db.NewSelect().Model((*userRow)(nil)).Where("id = ?", userID).Where("profile_household_id IS NOT NULL").Exists(ctx)
	if err == nil && profile {
		err = store.ErrNotFound
	}
	return err
}

// profileRow checks what was entered and returns the columns it fills in the row of the user id.
func (s *Store) profileRow(id int64, p store.Profile) (userRow, error) {
	var row userRow
	name, ok := models.CleanPersonName(p.Name)
	if !ok || name == "" {
		return row, fmt.Errorf("%w: a profile needs a name of at most %d characters, without control characters", store.ErrInvalid, models.MaxPersonNameLen)
	}
	if h := p.HeightCm; h != nil && (math.IsNaN(*h) || math.IsInf(*h, 0)) {
		return row, fmt.Errorf("%w: height must be a number", store.ErrInvalid)
	}
	if !models.ValidSex(p.Sex) {
		return row, fmt.Errorf("%w: the sex is not male, female or intersex", store.ErrInvalid)
	}
	row.FirstName, row.HeightCm = name, p.HeightCm
	if p.BirthDate != nil {
		y, m, d := p.BirthDate.Date()
		day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		if day.After(time.Now().UTC()) {
			return row, fmt.Errorf("%w: the birth date is in the future", store.ErrInvalid)
		}
		row.BirthDate = s.encrypt(day.Format(birthDateLayout), birthDateContext(id))
	}
	if p.Sex != "" {
		row.Sex = s.encrypt(p.Sex, sexContext(id))
	}
	return row, nil
}

// mustOwn is ErrNotOwner unless the actor is an active owner of the household. Unlike the members,
// whom an administrator may change too, a profile is its owners' alone.
func mustOwn(ctx context.Context, tx bun.Tx, householdID, actorID int64) error {
	ok, err := tx.NewSelect().Model((*householdMemberRow)(nil)).Where("household_id = ?", householdID).Where("user_id = ?", actorID).
		Where("owner = ?", true).Where("state = ?", models.HouseholdMemberActive).Exists(ctx)
	if err == nil && !ok {
		err = store.ErrNotOwner
	}
	return err
}

// inOwnedHousehold runs f with the household locked, for an actor who owns it at that moment.
func (s *Store) inOwnedHousehold(ctx context.Context, householdID, actorID int64, f func(ctx context.Context, tx bun.Tx) error) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockHousehold(ctx, tx, householdID); err != nil {
			return err
		}
		if err := mustOwn(ctx, tx, householdID, actorID); err != nil {
			return err
		}
		return f(ctx, tx)
	})
}

// CreateProfile makes a profile and its membership of the household, which counts towards
// MaxHouseholdMembers. Its username is one that no account can have.
func (s *Store) CreateProfile(ctx context.Context, actorID int64, p store.Profile) (models.User, error) {
	var out models.User
	if _, err := time.LoadLocation(p.Timezone); err != nil || p.Timezone == "" || p.Timezone == "Local" {
		return out, fmt.Errorf("%w: unknown time zone %q", store.ErrInvalid, p.Timezone)
	}
	err := s.inOwnedHousehold(ctx, p.HouseholdID, actorID, func(ctx context.Context, tx bun.Tx) error {
		n, err := householdMembers(ctx, tx, p.HouseholdID, models.HouseholdMemberActive)
		if err != nil {
			return err
		}
		if n >= store.MaxHouseholdMembers {
			return store.ErrHouseholdFull
		}
		id, err := s.freeUserID(ctx, tx)
		if err != nil {
			return err
		}
		row, err := s.profileRow(id, p)
		if err != nil {
			return err
		}
		t := now()
		row.ID, row.Username, row.Role = id, "~"+strconv.FormatInt(id, 10), models.RoleUser
		row.Timezone, row.CreatedAt, row.JobPriority, row.ProfileHouseholdID = p.Timezone, t, models.DefaultJobPriority, &p.HouseholdID
		if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
			return err
		}
		m := householdMemberRow{HouseholdID: p.HouseholdID, UserID: id, State: models.HouseholdMemberActive, InvitedBy: &actorID, InvitedAt: t, AcceptedAt: &t}
		if _, err := tx.NewInsert().Model(&m).Exec(ctx); err != nil {
			return err
		}
		out, err = s.userModel(&row)
		return err
	})
	return out, err
}

// UpdateProfile changes the name, height, birth date and sex of a profile of p.HouseholdID. The time
// zone stays. A user who is no profile of that household is ErrNotFound.
func (s *Store) UpdateProfile(ctx context.Context, actorID, userID int64, p store.Profile) error {
	row, err := s.profileRow(userID, p)
	if err != nil {
		return err
	}
	return s.inOwnedHousehold(ctx, p.HouseholdID, actorID, func(ctx context.Context, tx bun.Tx) error {
		return affected(tx.NewUpdate().Model((*userRow)(nil)).Set("first_name = ?", row.FirstName).Set("height_cm = ?", row.HeightCm).
			Set("birth_date = ?", row.BirthDate).Set("sex = ?", row.Sex).Set("data_version = data_version + 1").
			Where("id = ?", userID).Where("profile_household_id = ?", p.HouseholdID).Exec(ctx))
	})
}

// DeleteProfile removes a profile of the household, with its membership, its notices, the moves it
// took part in and its place among the candidates of waiting weigh-ins. Its readings are the body
// service's and its slots the scales': the caller removes them.
func (s *Store) DeleteProfile(ctx context.Context, actorID, householdID, userID int64) error {
	return s.inOwnedHousehold(ctx, householdID, actorID, func(ctx context.Context, tx bun.Tx) error {
		ok, err := tx.NewSelect().Model((*userRow)(nil)).Where("id = ?", userID).Where("profile_household_id = ?", householdID).Exists(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return store.ErrNotFound
		}
		return s.removeProfile(ctx, tx, userID)
	})
}

// removeProfile deletes the row of a profile and what names it without a reference. A move that gave
// somebody else a reading of the profile stays, from nobody (0, as an assignment has it), so that they
// can still send it back.
func (s *Store) removeProfile(ctx context.Context, tx bun.Tx, userID int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_moves WHERE to_user = ? OR by_user = ?`, userID, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device_moves SET from_user = 0 WHERE from_user = ?`, userID); err != nil {
		return err
	}
	if err := s.dropCandidate(ctx, tx, userID); err != nil {
		return err
	}
	_, err := tx.NewDelete().Model((*userRow)(nil)).Where("id = ?", userID).Exec(ctx)
	return err
}

// ListProfiles lists the profiles of a household, by name; 0 lists those of every household.
func (s *Store) ListProfiles(ctx context.Context, householdID int64) ([]models.User, error) {
	var rows []userRow
	q := s.db.NewSelect().Model(&rows).Where("profile_household_id IS NOT NULL").OrderExpr("first_name, id")
	if householdID != 0 {
		q = q.Where("profile_household_id = ?", householdID)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]models.User, 0, len(rows))
	for i := range rows {
		u, err := s.userModel(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}
