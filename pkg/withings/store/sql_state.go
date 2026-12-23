package yowstore

import (
	"context"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
)

type codeRow struct {
	bun.BaseModel `bun:"table:yow_login_codes"`

	AddrKey  string    `bun:"addr_key"`
	Code     string    `bun:"code,pk"`
	IssuedAt time.Time `bun:"issued_at"`
}

type sessionRow struct {
	bun.BaseModel `bun:"table:yow_sessions"`

	TokenHash string    `bun:"token_hash,pk"`
	DeviceID  int64     `bun:"device_id"`
	AddrKey   string    `bun:"addr_key"`
	ExpiresAt time.Time `bun:"expires_at"`
}

func (s *SQL) IssueCode(ctx context.Context, addrKey, code string, now time.Time, ttl time.Duration, perAddr int) error {
	cutoff := utc(now.Add(-ttl))
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The caps are counted and then filled, so issuing is serialised: SQLite has one writer (the
		// delete below takes it first), PostgreSQL needs the table lock. Readers are not blocked.
		if tx.Dialect().Name() == dialect.PG {
			if _, err := tx.ExecContext(ctx, "LOCK TABLE yow_login_codes IN SHARE ROW EXCLUSIVE MODE"); err != nil {
				return err
			}
		}
		// Expired codes go here, so that the table never holds more than the live ones.
		if _, err := tx.NewDelete().Model((*codeRow)(nil)).Where("issued_at <= ?", cutoff).Exec(ctx); err != nil {
			return err
		}
		var n struct{ Dup, Mine, Total int64 }
		if err := tx.NewSelect().Model((*codeRow)(nil)).
			ColumnExpr("COALESCE(SUM(CASE WHEN code = ? THEN 1 ELSE 0 END), 0) AS dup", code).
			ColumnExpr("COALESCE(SUM(CASE WHEN addr_key = ? THEN 1 ELSE 0 END), 0) AS mine", addrKey).
			ColumnExpr("COUNT(*) AS total").Scan(ctx, &n); err != nil {
			return err
		}
		switch {
		case n.Dup > 0:
			return ErrDuplicate
		case n.Mine >= int64(perAddr):
			return ErrTooManyCodes
		case n.Total >= PoolCap:
			// Drop the oldest code of the busiest address (ties: the one whose oldest code is oldest).
			busiest := tx.NewSelect().Model((*codeRow)(nil)).Column("addr_key").
				GroupExpr("addr_key").OrderExpr("COUNT(*) DESC, MIN(issued_at) ASC").Limit(1)
			oldest := tx.NewSelect().Model((*codeRow)(nil)).Column("code").
				Where("addr_key = (?)", busiest).OrderExpr("issued_at ASC, code ASC").Limit(1)
			if _, err := tx.NewDelete().Model((*codeRow)(nil)).Where("code = (?)", oldest).Exec(ctx); err != nil {
				return err
			}
		}
		_, err := tx.NewInsert().Model(&codeRow{AddrKey: addrKey, Code: code, IssuedAt: utc(now)}).Exec(ctx)
		return err
	})
}

func (s *SQL) LiveCodes(ctx context.Context, now time.Time, ttl time.Duration) ([]Code, error) {
	var rows []codeRow
	if err := s.db.NewSelect().Model(&rows).Where("issued_at > ?", utc(now.Add(-ttl))).
		OrderExpr("issued_at DESC, code DESC").Limit(PoolCap).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]Code, len(rows))
	for i, r := range rows {
		out[i] = Code{AddrKey: r.AddrKey, Code: r.Code, IssuedAt: utc(r.IssuedAt)}
	}
	return out, nil
}

func (s *SQL) ConsumeCode(ctx context.Context, code string, now time.Time, ttl time.Duration) error {
	return one(s.db.NewDelete().Model((*codeRow)(nil)).Where("code = ?", code).Where("issued_at > ?", utc(now.Add(-ttl))).Exec(ctx))
}

func (s *SQL) CreateSession(ctx context.Context, sess Session, now time.Time) error {
	if !sess.ExpiresAt.After(now) {
		return ErrExpired
	}
	_, err := s.db.NewInsert().Model(&sessionRow{TokenHash: sess.TokenHash, DeviceID: sess.DeviceID, AddrKey: sess.AddrKey, ExpiresAt: utc(sess.ExpiresAt)}).Exec(ctx)
	return err
}

func (s *SQL) Session(ctx context.Context, tokenHash string, now time.Time) (Session, error) {
	var r sessionRow
	if err := s.db.NewSelect().Model(&r).Where("token_hash = ?", tokenHash).Where("expires_at > ?", utc(now)).Scan(ctx); err != nil {
		return Session{}, notFound(err)
	}
	return Session{TokenHash: r.TokenHash, DeviceID: r.DeviceID, AddrKey: r.AddrKey, ExpiresAt: utc(r.ExpiresAt)}, nil
}

func (s *SQL) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("token_hash = ?", tokenHash).Exec(ctx)
	return err
}

func (s *SQL) DeleteDeviceSessions(ctx context.Context, deviceID int64) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("device_id = ?", deviceID).Exec(ctx)
	return err
}

func (s *SQL) PurgeExpired(ctx context.Context, now time.Time, codeTTL time.Duration) (int64, error) {
	var total int64
	for _, q := range []*bun.DeleteQuery{
		s.db.NewDelete().Model((*codeRow)(nil)).Where("issued_at <= ?", utc(now.Add(-codeTTL))),
		s.db.NewDelete().Model((*sessionRow)(nil)).Where("expires_at <= ?", utc(now)),
	} {
		res, err := q.Exec(ctx)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}
