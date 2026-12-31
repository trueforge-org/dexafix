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

type shareRow struct {
	bun.BaseModel `bun:"table:data_shares"`

	ID              int64      `bun:"id,pk"` // random, see newUserID
	OwnerID         int64      `bun:"owner_id"`
	RecipientID     *int64     `bun:"recipient_id"`
	RecipientEmail  string     `bun:"recipient_email"` // sealed
	RecipientLookup string     `bun:"recipient_lookup"`
	State           string     `bun:"state"`
	Metrics         string     `bun:"metrics"`
	Since           *time.Time `bun:"since"`
	EndsAt          *time.Time `bun:"ends_at"`
	TokenHash       *string    `bun:"token_hash"`
	CreatedAt       time.Time  `bun:"created_at"`
	ExpiresAt       time.Time  `bun:"expires_at"`
	AnsweredAt      *time.Time `bun:"answered_at"`
	ViewedAt        *time.Time `bun:"viewed_at"`
	SignedUpAt      *time.Time `bun:"signed_up_at"`
}

type emailVerificationRow struct {
	bun.BaseModel `bun:"table:email_verifications"`

	TokenHash string    `bun:"token_hash,pk"`
	UserID    int64     `bun:"user_id"`
	Lookup    string    `bun:"email_lookup"` // of the address the link was mailed to
	ExpiresAt time.Time `bun:"expires_at"`
}

// shareContext is the context of a share's sealed e-mail address.
func shareContext(id int64) string { return fmt.Sprintf("share_email:%d", id) }

func utcOrNil(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func (s *Store) shareModel(r shareRow) (models.Share, error) {
	email, err := s.decrypt(r.RecipientEmail, shareContext(r.ID))
	sh := models.Share{ID: r.ID, OwnerID: r.OwnerID, Email: email, State: r.State, Metrics: strings.Split(r.Metrics, ","),
		Since: utcOrNil(r.Since), EndsAt: utcOrNil(r.EndsAt), CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC(),
		AnsweredAt: utcOrNil(r.AnsweredAt), ViewedAt: utcOrNil(r.ViewedAt), SignedUpAt: utcOrNil(r.SignedUpAt)}
	if r.RecipientID != nil {
		sh.RecipientID = *r.RecipientID
	}
	return sh, err
}

func (s *Store) shareModels(rows []shareRow) ([]models.Share, error) {
	out := make([]models.Share, 0, len(rows))
	for _, r := range rows {
		sh, err := s.shareModel(r)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, nil
}

func (s *Store) oneShare(ctx context.Context, where func(*bun.SelectQuery) *bun.SelectQuery) (models.Share, error) {
	var r shareRow
	if err := where(s.db.NewSelect().Model(&r)).Scan(ctx); err != nil {
		return models.Share{}, notFound(err)
	}
	return s.shareModel(r)
}

// shareMetrics is the column of the metrics: known keys only, in their order.
func shareMetrics(keys []string) (string, error) {
	clean, ok := models.NormalizeShareMetrics(keys)
	if !ok {
		return "", fmt.Errorf("%w: a share needs known metrics", store.ErrInvalid)
	}
	return strings.Join(clean, ","), nil
}

func (s *Store) CreateShare(ctx context.Context, sh models.Share, tokenHash string) (models.Share, error) {
	metrics, err := shareMetrics(sh.Metrics)
	if err != nil {
		return models.Share{}, err
	}
	email := models.NormalizeEmail(sh.Email)
	if email == "" {
		return models.Share{}, fmt.Errorf("%w: a share needs an e-mail address", store.ErrInvalid)
	}
	if err := accountOnly(ctx, s.db, sh.OwnerID); err != nil {
		return models.Share{}, err
	}
	t, id := now(), newUserID()
	row := shareRow{ID: id, OwnerID: sh.OwnerID, RecipientEmail: s.encrypt(email, shareContext(id)), RecipientLookup: *s.emailLookup(email),
		State: models.SharePending, Metrics: metrics, Since: utcOrNil(sh.Since), EndsAt: utcOrNil(sh.EndsAt), TokenHash: &tokenHash,
		CreatedAt: t, ExpiresAt: sh.ExpiresAt.UTC()}
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The owner's row serialises their shares, so that the limit holds.
		if err := affected(tx.ExecContext(ctx, "UPDATE users SET id = id WHERE id = ?", sh.OwnerID)); err != nil {
			return err
		}
		if _, err := tx.NewDelete().Model((*shareRow)(nil)).Where("owner_id = ?", sh.OwnerID).Where("recipient_lookup = ?", row.RecipientLookup).
			Where("(state = 'pending' AND expires_at <= ?) OR (state = 'active' AND ends_at <= ?) OR (state = 'declined' AND answered_at <= ?)",
				t, t, t.Add(-store.DeclinedInviteCooldown)).Exec(ctx); err != nil {
			return err
		}
		n, err := tx.NewSelect().Model((*shareRow)(nil)).Where("owner_id = ?", sh.OwnerID).Where("state = 'pending'").Where("expires_at > ?", t).Count(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
			if isUnique(err) {
				return store.ErrExists
			}
			return err
		}
		if n >= store.MaxPendingShares {
			return store.ErrTooManyInvites // rolls the insert back
		}
		return nil
	})
	if err != nil {
		return models.Share{}, err
	}
	return s.shareModel(row)
}

func (s *Store) UpdateShare(ctx context.Context, ownerID, id int64, keys []string, since, endsAt *time.Time) error {
	metrics, err := shareMetrics(keys)
	if err != nil {
		return err
	}
	return affected(s.db.NewUpdate().Model((*shareRow)(nil)).Set("metrics = ?", metrics).Set("since = ?", utcOrNil(since)).Set("ends_at = ?", utcOrNil(endsAt)).
		Where("id = ?", id).Where("owner_id = ?", ownerID).Where("state <> 'declined'").Exec(ctx))
}

func (s *Store) RenewShare(ctx context.Context, ownerID, id int64, tokenHash string, expires time.Time) error {
	return affected(s.db.NewUpdate().Model((*shareRow)(nil)).Set("token_hash = ?", tokenHash).Set("expires_at = ?", expires.UTC()).Set("signed_up_at = NULL").
		Where("id = ?", id).Where("owner_id = ?", ownerID).Where("state = 'pending'").Exec(ctx))
}

func (s *Store) DeleteShare(ctx context.Context, ownerID, id int64) error {
	return affected(s.db.NewDelete().Model((*shareRow)(nil)).Where("id = ?", id).Where("owner_id = ?", ownerID).Where("state <> 'declined'").Exec(ctx))
}

func (s *Store) GetShare(ctx context.Context, ownerID, id int64) (models.Share, error) {
	return s.oneShare(ctx, func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Where("id = ?", id).Where("owner_id = ?", ownerID)
	})
}

func (s *Store) ListShares(ctx context.Context, ownerID int64) ([]models.Share, error) {
	var rows []shareRow
	if err := s.db.NewSelect().Model(&rows).Where("owner_id = ?", ownerID).OrderExpr("created_at DESC, id").Scan(ctx); err != nil {
		return nil, err
	}
	return s.shareModels(rows)
}

// sharesForAddress matches the pending shares for the address of an account, which a profile and an
// account without an address do not have.
const sharesForAddress = "state = 'pending' AND expires_at > ? AND recipient_lookup = (SELECT email_lookup FROM users WHERE id = ? AND profile_household_id IS NULL)"

func (s *Store) ListReceivedShares(ctx context.Context, userID int64) ([]models.Share, error) {
	var rows []shareRow
	t := now()
	if err := s.db.NewSelect().Model(&rows).
		Where("(state = 'active' AND recipient_id = ? AND (ends_at IS NULL OR ends_at > ?)) OR ("+sharesForAddress+")", userID, t, t, userID).
		OrderExpr("created_at DESC, id").Scan(ctx); err != nil {
		return nil, err
	}
	return s.shareModels(rows)
}

func (s *Store) GetReceivedShare(ctx context.Context, userID, id int64) (models.Share, error) {
	return s.oneShare(ctx, func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Where("id = ?", id).Where("recipient_id = ?", userID).Where("state = 'active'").Where("ends_at IS NULL OR ends_at > ?", now())
	})
}

func (s *Store) ShareByToken(ctx context.Context, tokenHash string) (models.Share, error) {
	return s.oneShare(ctx, func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Where("token_hash = ?", tokenHash).Where("state = 'pending'").Where("expires_at > ?", now())
	})
}

func (s *Store) AcceptShare(ctx context.Context, userID, id int64, verified bool) error {
	t := now()
	q := s.db.NewUpdate().Model((*shareRow)(nil)).Set("state = 'active'").Set("recipient_id = ?", userID).Set("answered_at = ?", t).Set("token_hash = NULL").
		Where("id = ?", id).Where(sharesForAddress, t, userID).Where("ends_at IS NULL OR ends_at > ?", t).Where("owner_id <> ?", userID)
	if verified {
		q = q.Where("EXISTS (SELECT 1 FROM users WHERE id = ? AND email_verified_at IS NOT NULL)", userID)
	}
	return affected(q.Exec(ctx))
}

func (s *Store) declineShare(ctx context.Context, where string, args ...any) error {
	return affected(s.db.NewUpdate().Model((*shareRow)(nil)).Set("state = 'declined'").Set("answered_at = ?", now()).Set("token_hash = NULL").Where(where, args...).Exec(ctx))
}

func (s *Store) DeclineShare(ctx context.Context, userID, id int64) error {
	return s.declineShare(ctx, "id = ? AND "+sharesForAddress, id, now(), userID)
}

func (s *Store) DeclineShareByToken(ctx context.Context, tokenHash string) error {
	return s.declineShare(ctx, "token_hash = ? AND state = 'pending' AND expires_at > ?", tokenHash, now())
}

func (s *Store) LeaveShare(ctx context.Context, userID, id int64) error {
	return affected(s.db.NewDelete().Model((*shareRow)(nil)).Where("id = ?", id).Where("recipient_id = ?", userID).Where("state = 'active'").Exec(ctx))
}

func (s *Store) MarkShareSignedUp(ctx context.Context, id int64) error {
	_, err := s.db.NewUpdate().Model((*shareRow)(nil)).Set("signed_up_at = ?", now()).Where("id = ?", id).Exec(ctx)
	return err
}

func (s *Store) MarkShareViewed(ctx context.Context, id int64) error {
	_, err := s.db.NewUpdate().Model((*shareRow)(nil)).Set("viewed_at = ?", now()).Where("id = ?", id).Exec(ctx)
	return err
}

func (s *Store) PurgeShares(ctx context.Context, before time.Time) (int64, error) {
	b := before.UTC()
	return purged(s.db.NewDelete().Model((*shareRow)(nil)).
		Where("(state = 'pending' AND expires_at < ?) OR (state = 'active' AND ends_at < ?) OR (state = 'declined' AND answered_at < ?)", b, b, b).Exec(ctx))
}

// rekeyShares reseals the addresses of the shares and recomputes their lookup, like those of the users.
func (s *Store) rekeyShares(ctx context.Context, tx bun.Tx, dryRun bool, reseal func(kind, value, sealCtx string) (string, error), stats *RekeyStats) error {
	var rows []shareRow
	if err := tx.NewSelect().Model(&rows).OrderExpr("id").Scan(ctx); err != nil {
		return err
	}
	for _, r := range rows {
		enc, err := reseal(fmt.Sprintf("e-mail of share %d", r.ID), r.RecipientEmail, shareContext(r.ID))
		if err != nil {
			return err
		}
		email, err := s.decrypt(r.RecipientEmail, shareContext(r.ID))
		if err != nil {
			return err
		}
		lookup := *s.emailLookup(email)
		if enc == "" && lookup == r.RecipientLookup {
			continue
		}
		q := tx.NewUpdate().Model((*shareRow)(nil)).Set("recipient_lookup = ?", lookup).Where("id = ?", r.ID).Where("recipient_email = ?", r.RecipientEmail)
		if enc != "" {
			stats.Emails++
			q = q.Set("recipient_email = ?", enc)
		}
		if lookup != r.RecipientLookup {
			stats.Lookups++
		}
		if dryRun {
			continue
		}
		if err := exactlyOne(ctx, q, fmt.Sprintf("share %d", r.ID)); err != nil {
			return err
		}
	}
	return nil
}

// ---- proof that an address is somebody's ----

func (s *Store) CreateEmailVerification(ctx context.Context, tokenHash string, userID int64, email string, expires time.Time) error {
	lookup := s.emailLookup(models.NormalizeEmail(email))
	if lookup == nil {
		return store.ErrNotFound
	}
	if err := accountOnly(ctx, s.db, userID); err != nil {
		return err
	}
	_, err := s.db.NewInsert().Model(&emailVerificationRow{TokenHash: tokenHash, UserID: userID, Lookup: *lookup, ExpiresAt: expires.UTC()}).Exec(ctx)
	if isFK(err) {
		return store.ErrNotFound
	}
	return err
}

func (s *Store) ConfirmEmail(ctx context.Context, tokenHash string) (models.User, error) {
	var user userRow
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var v emailVerificationRow
		if err := tx.NewSelect().Model(&v).Where("token_hash = ?", tokenHash).Where("expires_at > ?", now()).Scan(ctx); err != nil {
			return err
		}
		// The user's row first, as UpdateUserProfile takes it: a change of address at this moment has
		// either removed the link already, or clears what is set here.
		if err := affected(tx.NewUpdate().Model((*userRow)(nil)).Set("email_verified_at = ?", now()).Where("id = ?", v.UserID).Where("email_lookup = ?", v.Lookup).Exec(ctx)); err != nil {
			return err
		}
		if err := affected(tx.NewDelete().Model((*emailVerificationRow)(nil)).Where("token_hash = ?", tokenHash).Exec(ctx)); err != nil {
			return err
		}
		if _, err := tx.NewDelete().Model((*emailVerificationRow)(nil)).Where("user_id = ?", v.UserID).Exec(ctx); err != nil {
			return err
		}
		return tx.NewSelect().Model(&user).Where("id = ?", v.UserID).Scan(ctx)
	})
	if err != nil {
		return models.User{}, notFound(err)
	}
	return s.userModel(&user)
}

func (s *Store) SetEmailVerified(ctx context.Context, userID int64, email string) error {
	lookup := s.emailLookup(models.NormalizeEmail(email))
	if lookup == nil {
		return store.ErrNotFound
	}
	return affected(s.db.NewUpdate().Model((*userRow)(nil)).Set("email_verified_at = COALESCE(email_verified_at, ?)", now()).
		Where("id = ?", userID).Where("email_lookup = ?", *lookup).Exec(ctx))
}

func (s *Store) PurgeEmailVerifications(ctx context.Context, before time.Time) (int64, error) {
	return purged(s.db.NewDelete().Model((*emailVerificationRow)(nil)).Where("expires_at < ?", before.UTC()).Exec(ctx))
}
