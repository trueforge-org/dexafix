package yowstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
)

// Limits of the stored diagnostic fields and of the table.
const (
	// MaxUnsupportedCalls bounds ListUnsupportedCalls and the total number of patterns kept.
	MaxUnsupportedCalls = 500

	maxUnsupportedPath   = 256
	maxUnsupportedMethod = 16
	maxUnsupportedName   = 64
	maxUnsupportedDetail = 4096
)

// UnsupportedCall is one aggregated pattern of a scale request this server does not support. Detail
// is sanitized by the caller and stored in plain text.
type UnsupportedCall struct {
	bun.BaseModel `bun:"table:yow_unsupported_calls"`

	ID              int64 `bun:",pk,autoincrement"`
	Signature       string
	Verified        bool
	Method          string
	Path            string
	Action          string
	Status          int
	Transport       string
	Model           string
	Firmware        int
	ClaimedModel    string
	ClaimedFirmware int
	Detail          string
	FirstSeen       time.Time
	LastSeen        time.Time
	Count           int64
}

func boundString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func normalizeUnsupportedCall(c UnsupportedCall) UnsupportedCall {
	return UnsupportedCall{
		Verified:        c.Verified,
		Method:          boundString(c.Method, maxUnsupportedMethod),
		Path:            boundString(c.Path, maxUnsupportedPath),
		Action:          boundString(c.Action, maxUnsupportedName),
		Status:          c.Status,
		Transport:       boundString(c.Transport, maxUnsupportedName),
		Model:           boundString(c.Model, maxUnsupportedName),
		Firmware:        c.Firmware,
		ClaimedModel:    boundString(c.ClaimedModel, maxUnsupportedName),
		ClaimedFirmware: c.ClaimedFirmware,
		Detail:          boundString(c.Detail, maxUnsupportedDetail),
	}
}

// unsupportedSignature is a stable SHA-256 of the normalized fields that identify a pattern, without
// its count or timestamps.
func unsupportedSignature(c UnsupportedCall) string {
	h := sha256.New()
	writeString := func(s string) { fmt.Fprintf(h, "%d:%s", len(s), s) }
	writeInt := func(n int) { fmt.Fprintf(h, "%d:", n) }
	fmt.Fprintf(h, "%t;", c.Verified)
	writeString(c.Method)
	writeString(c.Path)
	writeString(c.Action)
	writeInt(c.Status)
	writeString(c.Transport)
	writeString(c.Model)
	writeInt(c.Firmware)
	writeString(c.ClaimedModel)
	writeInt(c.ClaimedFirmware)
	writeString(c.Detail)
	return hex.EncodeToString(h.Sum(nil))
}

func (s *SQL) RecordUnsupportedCalls(ctx context.Context, calls []UnsupportedCall, now time.Time, maxVerified, maxUnverified int) (int, error) {
	if len(calls) == 0 {
		return 0, nil
	}
	at := utc(now)
	type batchCall struct {
		call  UnsupportedCall
		count int64
	}
	items := make(map[string]*batchCall, len(calls))
	for _, raw := range calls {
		c := normalizeUnsupportedCall(raw)
		sig := unsupportedSignature(c)
		if item, ok := items[sig]; ok {
			item.count++
			continue
		}
		c.Signature = sig
		items[sig] = &batchCall{call: c, count: 1}
	}
	sigs := make([]string, 0, len(items))
	for sig := range items {
		sigs = append(sigs, sig)
	}
	sort.Strings(sigs)

	stored := 0
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The class caps are counted and then filled, so writers are serialised: SQLite starts a
		// write transaction with BEGIN IMMEDIATE, PostgreSQL takes the table lock.
		if tx.Dialect().Name() == dialect.PG {
			if _, err := tx.ExecContext(ctx, "LOCK TABLE yow_unsupported_calls IN SHARE ROW EXCLUSIVE MODE"); err != nil {
				return err
			}
		}
		counts := map[bool]int64{}
		counted := false
		for _, sig := range sigs {
			item := items[sig]
			c := item.call
			res, err := tx.NewUpdate().Model((*UnsupportedCall)(nil)).
				Set("count = count + ?", item.count).
				Set("last_seen = CASE WHEN last_seen < ? THEN ? ELSE last_seen END", at, at).
				Where("signature = ?", sig).Exec(ctx)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				stored++
				continue
			}
			if !counted {
				for _, verified := range []bool{true, false} {
					n, err := tx.NewSelect().Model((*UnsupportedCall)(nil)).
						Where("verified = ?", verified).Count(ctx)
					if err != nil {
						return err
					}
					counts[verified] = n
				}
				counted = true
			}
			limit := maxUnverified
			if c.Verified {
				limit = maxVerified
			}
			if limit <= 0 || counts[c.Verified] >= int64(limit) {
				continue
			}
			row := UnsupportedCall{
				Signature: sig, Verified: c.Verified, Method: c.Method, Path: c.Path, Action: c.Action,
				Status: c.Status, Transport: c.Transport, Model: c.Model, Firmware: c.Firmware,
				ClaimedModel: c.ClaimedModel, ClaimedFirmware: c.ClaimedFirmware, Detail: c.Detail,
				FirstSeen: at, LastSeen: at, Count: item.count,
			}
			// The unique signature and ON CONFLICT make a racing writer add to the same row, never
			// duplicate it.
			if _, err := tx.NewInsert().Model(&row).
				On("CONFLICT (signature) DO UPDATE").
				Set("count = yow_unsupported_calls.count + EXCLUDED.count").
				Set("last_seen = CASE WHEN EXCLUDED.last_seen > yow_unsupported_calls.last_seen THEN EXCLUDED.last_seen ELSE yow_unsupported_calls.last_seen END").
				Exec(ctx); err != nil {
				return err
			}
			counts[c.Verified]++
			stored++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return stored, nil
}

func (s *SQL) ListUnsupportedCalls(ctx context.Context) ([]UnsupportedCall, error) {
	rows := []UnsupportedCall{}
	if err := s.db.NewSelect().Model(&rows).
		OrderExpr("last_seen DESC, id DESC").Limit(MaxUnsupportedCalls).Scan(ctx); err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].FirstSeen = utc(rows[i].FirstSeen)
		rows[i].LastSeen = utc(rows[i].LastSeen)
	}
	return rows, nil
}

func (s *SQL) ClearUnsupportedCalls(ctx context.Context) error {
	_, err := s.db.NewDelete().Model((*UnsupportedCall)(nil)).Where("1 = 1").Exec(ctx)
	return err
}

func (s *SQL) PurgeUnsupportedCalls(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.NewDelete().Model((*UnsupportedCall)(nil)).Where("last_seen < ?", utc(before)).Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
