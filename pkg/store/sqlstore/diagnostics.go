package sqlstore

import (
	"context"
	"hash/fnv"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// diagnosticLockKey is the PostgreSQL advisory-lock namespace for diagnostic writes. Each source
// gets its own key in this namespace, so unrelated workers' rows do not wait for each other.
// SQLite serialises writers itself.
const diagnosticLockKey = int64(7274710) << 32

type diagnosticRow struct {
	bun.BaseModel `bun:"table:diagnostic_events"`

	Service    string    `bun:"service,pk"`
	Provider   string    `bun:"provider,pk"`
	EventID    string    `bun:"id,pk"`
	At         time.Time `bun:"at"`
	Code       string    `bun:"code"`
	DurationMS int64     `bun:"duration_ms"`
}

// AddDiagnostics stores a validated batch for its authenticated source. Events already present
// with the same ID are left untouched, and both expired rows and rows beyond the source's 200
// newest are removed in the same transaction. The clock is explicit so that callers and tests
// share one retention boundary.
func (s *Store) AddDiagnostics(ctx context.Context, source diagnostics.Source, events []diagnostics.Event, now time.Time) error {
	if !source.Valid() || now.IsZero() || len(events) > diagnostics.SourceLimit {
		return store.ErrInvalid
	}
	cutoff := now.UTC().Add(-diagnostics.Retention)
	for _, event := range events {
		if !event.ValidFor(source.Service) || event.At.After(now.Add(diagnostics.MaxClockSkew)) {
			return store.ErrInvalid
		}
	}
	if len(events) == 0 {
		return nil
	}
	rows := make([]diagnosticRow, len(events))
	for i, event := range events {
		rows[i] = diagnosticRow{
			Service:    string(source.Service),
			Provider:   source.Provider,
			EventID:    event.ID,
			At:         event.At.UTC(),
			Code:       string(event.Code),
			DurationMS: event.DurationMS,
		}
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.lockDiagnostics(ctx, tx, source); err != nil {
			return err
		}
		if _, err := tx.NewInsert().Model(&rows).On("CONFLICT (service, provider, id) DO NOTHING").Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().Model((*diagnosticRow)(nil)).Where("at < ?", cutoff).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM diagnostic_events
			WHERE service = ? AND provider = ? AND id NOT IN (
				SELECT id FROM diagnostic_events
				WHERE service = ? AND provider = ?
				ORDER BY at DESC, id DESC LIMIT ?
			)`, string(source.Service), source.Provider, string(source.Service), source.Provider, diagnostics.SourceLimit)
		return err
	})
}

func (s *Store) lockDiagnostics(ctx context.Context, tx bun.Tx, source diagnostics.Source) error {
	if s.driver != DriverPostgres {
		return nil
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(source.Service))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(source.Provider))
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(?)", diagnosticLockKey|int64(h.Sum32()))
	return err
}

// ListDiagnostics returns matching entries newer than the retention window, newest first, with
// at most the requested limit (100 by default and at most 200). Expired rows are omitted even
// before maintenance purges them.
func (s *Store) ListDiagnostics(ctx context.Context, filter diagnostics.Filter, now time.Time) ([]diagnostics.Entry, error) {
	if !filter.Valid() || now.IsZero() {
		return nil, store.ErrInvalid
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = diagnostics.DefaultLimit
	}
	limit = min(limit, diagnostics.SourceLimit)
	var rows []diagnosticRow
	q := s.db.NewSelect().Model(&rows).Where("at >= ?", now.UTC().Add(-diagnostics.Retention)).
		OrderExpr("at DESC, id DESC").Limit(int64(limit))
	if filter.Service != "" {
		q = q.Where("service = ?", string(filter.Service))
	}
	if filter.Provider != "" {
		q = q.Where("provider = ?", filter.Provider)
	}
	if filter.Level != "" {
		q = q.Where("code IN (?)", bun.In(diagnostics.CodesForLevel(filter.Level)))
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]diagnostics.Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, diagnostics.Entry{
			Event: diagnostics.Event{
				ID:         row.EventID,
				At:         row.At.UTC(),
				Code:       diagnostics.Code(row.Code),
				DurationMS: row.DurationMS,
			},
			Source: diagnostics.Source{Service: diagnostics.Service(row.Service), Provider: row.Provider},
		})
	}
	return out, nil
}

// PurgeDiagnostics removes events older than the 24-hour retention window ending at now.
func (s *Store) PurgeDiagnostics(ctx context.Context, now time.Time) error {
	if now.IsZero() {
		return store.ErrInvalid
	}
	_, err := s.db.NewDelete().Model((*diagnosticRow)(nil)).
		Where("at < ?", now.UTC().Add(-diagnostics.Retention)).Exec(ctx)
	return err
}
