package matstore

import (
	"context"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
)

type codeRow struct {
	bun.BaseModel `bun:"table:wsm02_once"`

	AddrKey  string    `bun:"addr_key"`
	Code     string    `bun:"code,pk"`
	IssuedAt time.Time `bun:"issued_at"`
}

type sessionRow struct {
	bun.BaseModel `bun:"table:wsm02_sessions"`

	TokenHash string    `bun:"token_hash,pk"`
	DeviceID  int64     `bun:"device_id"`
	AddrKey   string    `bun:"addr_key"`
	IssuedAt  time.Time `bun:"issued_at"`
	ExpiresAt time.Time `bun:"expires_at"`
}

func (s *SQL) IssueCode(ctx context.Context, addrKey, code string, now time.Time) error {
	cutoff := utc(now.Add(-CodeTTL))
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The caps are counted and then filled, so issuing is serialised: SQLite has one writer (the
		// delete below takes it first), PostgreSQL needs the table lock. Readers are not blocked.
		if tx.Dialect().Name() == dialect.PG {
			if _, err := tx.ExecContext(ctx, "LOCK TABLE wsm02_once IN SHARE ROW EXCLUSIVE MODE"); err != nil {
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
		case n.Mine >= MaxCodesPerAddr:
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

func (s *SQL) LiveCodes(ctx context.Context, now time.Time) ([]Code, error) {
	var rows []codeRow
	if err := s.db.NewSelect().Model(&rows).Where("issued_at > ?", utc(now.Add(-CodeTTL))).
		OrderExpr("issued_at DESC, code DESC").Limit(PoolCap).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]Code, len(rows))
	for i, r := range rows {
		out[i] = Code{AddrKey: r.AddrKey, Code: r.Code, IssuedAt: utc(r.IssuedAt)}
	}
	return out, nil
}

func (s *SQL) ConsumeCode(ctx context.Context, code string, now time.Time) error {
	return one(s.db.NewDelete().Model((*codeRow)(nil)).Where("code = ?", code).Where("issued_at > ?", utc(now.Add(-CodeTTL))).Exec(ctx))
}

func (s *SQL) CreateSession(ctx context.Context, sess Session, now time.Time) error {
	if !sess.ExpiresAt.After(now) {
		return ErrExpired
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if tx.Dialect().Name() == dialect.PG {
			if _, err := tx.ExecContext(ctx, "LOCK TABLE wsm02_sessions IN SHARE ROW EXCLUSIVE MODE"); err != nil {
				return err
			}
		}
		// Expired sessions do not count against the device.
		if _, err := tx.NewDelete().Model((*sessionRow)(nil)).Where("expires_at <= ?", utc(now)).Exec(ctx); err != nil {
			return err
		}
		var n struct {
			N int64 `bun:"n"`
		}
		if err := tx.NewSelect().Model((*sessionRow)(nil)).ColumnExpr("COUNT(*) AS n").
			Where("device_id = ?", sess.DeviceID).Scan(ctx, &n); err != nil {
			return err
		}
		if n.N >= MaxSessionsPerDevice {
			excess := n.N - (MaxSessionsPerDevice - 1)
			if _, err := tx.ExecContext(ctx, "DELETE FROM wsm02_sessions WHERE token_hash IN ("+
				"SELECT token_hash FROM wsm02_sessions WHERE device_id = ? ORDER BY issued_at ASC, token_hash ASC LIMIT ?)",
				sess.DeviceID, excess); err != nil {
				return err
			}
		}
		_, err := tx.NewInsert().Model(&sessionRow{TokenHash: sess.TokenHash, DeviceID: sess.DeviceID,
			AddrKey: sess.AddrKey, IssuedAt: utc(now), ExpiresAt: utc(sess.ExpiresAt)}).Exec(ctx)
		return err
	})
}

func (s *SQL) Session(ctx context.Context, tokenHash string, now time.Time) (Session, error) {
	var r sessionRow
	if err := s.db.NewSelect().Model(&r).Where("token_hash = ?", tokenHash).Where("expires_at > ?", utc(now)).Scan(ctx); err != nil {
		return Session{}, notFound(err)
	}
	return Session{TokenHash: r.TokenHash, DeviceID: r.DeviceID, AddrKey: r.AddrKey,
		IssuedAt: utc(r.IssuedAt), ExpiresAt: utc(r.ExpiresAt)}, nil
}

func (s *SQL) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("token_hash = ?", tokenHash).Exec(ctx)
	return err
}

func (s *SQL) DeleteDeviceSessions(ctx context.Context, deviceID int64) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("device_id = ?", deviceID).Exec(ctx)
	return err
}

func (s *SQL) Purge(ctx context.Context, now time.Time, batch int) (int64, error) {
	var total int64
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"DELETE FROM wsm02_once WHERE code IN (SELECT code FROM wsm02_once WHERE issued_at <= ? ORDER BY issued_at ASC LIMIT ?)",
			[]any{utc(now.Add(-CodeTTL)), batch}},
		{"DELETE FROM wsm02_sessions WHERE token_hash IN (SELECT token_hash FROM wsm02_sessions WHERE expires_at <= ? ORDER BY expires_at ASC LIMIT ?)",
			[]any{utc(now), batch}},
	} {
		res, err := s.db.ExecContext(ctx, q.sql, q.args...)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}
