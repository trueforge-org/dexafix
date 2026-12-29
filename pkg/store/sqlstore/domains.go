package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strings"

	"github.com/pressly/goose/v3"
	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

// A migration domain is a set of tables with migrations and a version table of their own, kept
// apart from the main schema (the body domain is the built-in one). A module registers its domain
// with the options below; this package knows nothing about what the tables hold. The domain's
// tables may reference the main tables, never the other way round.

// Sealer seals and opens values with the main encryption key, for code in a registered domain. The
// context ties a value to its row (see SealedColumn). Without an encryption key values pass
// through unchanged, like the main store's own columns.
type Sealer interface {
	Seal(context, plaintext string) string
	Open(context, value string) (string, error)
}

// SealedColumn names a column of a domain table that holds values sealed through Sealer, so that
// `db rekey` re-encrypts it. Key lists the columns that identify a row; Context returns the context
// the value was sealed with, from the row's Key columns (int64 or string values).
type SealedColumn struct {
	Table, Column string
	Key           []string
	Context       func(key map[string]any) string
}

// DomainTable is a table of a domain that `db copy` transfers. Tables are copied in the order they
// are given, so list the ones that others reference first. OrderBy makes the paging stable (the key
// columns). Serial names an integer id column filled from a sequence, which a copy to PostgreSQL
// realigns. Columns should be portable (text, integer, timestamps): rows are moved as plain values.
type DomainTable struct {
	Name, OrderBy, Serial string
}

type domain struct {
	name, versionTable string
	fsys               fs.FS
	tables             []DomainTable
	sealed             []SealedColumn
}

// WithMigrationDomain registers a migration domain: fsys holds one folder per driver ("sqlite" and
// "postgres") with the goose migrations, and versionTable is the domain's goose version table
// (not the main one, and different for every domain). Migrate, MigrateDown, MigrationStatus,
// HasPending and the version check run every registered domain after the main schema, before the
// body domain; rolling the main schema back first rolls the domains back, in reverse order.
func WithMigrationDomain(name string, fsys fs.FS, versionTable string) Option {
	return func(c *openConfig) {
		c.domains = append(c.domains, &domain{name: name, fsys: fsys, versionTable: versionTable})
	}
}

// WithDomainTables lists the tables of a registered domain that Copy transfers.
func WithDomainTables(name string, tables ...DomainTable) Option {
	return func(c *openConfig) {
		if d := c.domain(name); d != nil {
			d.tables = append(d.tables, tables...)
		}
	}
}

// WithSealedColumns lists the columns of a registered domain that Rekey re-encrypts.
func WithSealedColumns(name string, cols ...SealedColumn) Option {
	return func(c *openConfig) {
		if d := c.domain(name); d != nil {
			d.sealed = append(d.sealed, cols...)
		}
	}
}

func (c *openConfig) domain(name string) *domain {
	for _, d := range c.domains {
		if d.name == name {
			return d
		}
	}
	return nil
}

// validateDomains checks the registrations once, so that the rest can rely on them.
func (s *Store) validateDomains() error {
	seen := map[string]bool{}
	tables := map[string]bool{"goose_db_version": true, bodyMigrationTable: true}
	for _, d := range s.domains {
		switch {
		case d.name == "" || d.name == "main" || d.name == "body" || seen[d.name]:
			return fmt.Errorf("migration domain %q: the name is empty, reserved or already registered", d.name)
		case d.versionTable == "" || tables[d.versionTable]:
			return fmt.Errorf("migration domain %q: the version table %q is empty or used by another domain", d.name, d.versionTable)
		}
		seen[d.name], tables[d.versionTable] = true, true
		if _, err := s.domainProvider(d, must.Value(fs.Sub(d.fsys, s.driver))); err != nil {
			return fmt.Errorf("migration domain %q: %w", d.name, err)
		}
		for _, c := range d.sealed {
			if len(c.Key) == 0 || c.Context == nil {
				return fmt.Errorf("migration domain %q: the sealed column %s.%s needs a key and a context", d.name, c.Table, c.Column)
			}
		}
	}
	return nil
}

func (s *Store) domainProvider(d *domain, sub fs.FS) (*goose.Provider, error) {
	dialect := goose.DialectSQLite3
	if s.driver == DriverPostgres {
		dialect = goose.DialectPostgres
	}
	return goose.NewProvider(dialect, s.db.DB, sub, goose.WithTableName(d.versionTable))
}

// providerOf cannot fail: validateDomains built it when the store was opened.
func (s *Store) providerOf(d *domain) *goose.Provider {
	return must.Value(s.domainProvider(d, must.Value(fs.Sub(d.fsys, s.driver))))
}

func (s *Store) domainByName(name string) (*domain, error) {
	for _, d := range s.domains {
		if d.name == name {
			return d, nil
		}
	}
	return nil, fmt.Errorf("unknown migration domain %q", name)
}

// MigrationDomains lists the registered domains, in the order they are applied.
func (s *Store) MigrationDomains() []string {
	names := make([]string, 0, len(s.domains))
	for _, d := range s.domains {
		names = append(names, d.name)
	}
	return names
}

// DomainStatus is the migration status of one domain ("main" is the main schema).
type DomainStatus struct {
	Domain     string
	Migrations []*goose.MigrationStatus
}

// MigrationStatusAll lists the migrations of the main schema and of every registered domain.
func (s *Store) MigrationStatusAll(ctx context.Context) ([]DomainStatus, error) {
	main, err := s.MigrationStatus(ctx)
	if err != nil {
		return nil, err
	}
	out := []DomainStatus{{"main", main}}
	for _, d := range s.domains {
		sts, err := s.providerOf(d).Status(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.name, err)
		}
		out = append(out, DomainStatus{d.name, sts})
	}
	return out, nil
}

// MigrateDomainDown rolls back the most recently applied migration of one domain.
func (s *Store) MigrateDomainDown(ctx context.Context, name string) (*goose.MigrationResult, error) {
	d, err := s.domainByName(name)
	if err != nil {
		return nil, err
	}
	return s.providerOf(d).Down(ctx)
}

// MigrateDomainTo migrates one domain up or down to the version (0 = none of its tables).
func (s *Store) MigrateDomainTo(ctx context.Context, name string, version int64) ([]*goose.MigrationResult, error) {
	d, err := s.domainByName(name)
	if err != nil {
		return nil, err
	}
	p := s.providerOf(d)
	cur, err := p.GetDBVersion(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case version > cur:
		return p.UpTo(ctx, version)
	case version < cur:
		return p.DownTo(ctx, version)
	}
	return nil, nil
}

// migrateDomains applies the pending migrations of every domain, in order.
func (s *Store) migrateDomains(ctx context.Context) ([]*goose.MigrationResult, error) {
	var all []*goose.MigrationResult
	for _, d := range s.domains {
		res, err := s.providerOf(d).Up(ctx)
		all = append(all, res...)
		if err != nil {
			return all, fmt.Errorf("migrate %s: %w", d.name, err)
		}
	}
	return all, nil
}

// rollBackDomains undoes every domain, last registered first: their tables may reference the main
// ones, which cannot go before them.
func (s *Store) rollBackDomains(ctx context.Context) error {
	for i := len(s.domains) - 1; i >= 0; i-- {
		d := s.domains[i]
		p := s.providerOf(d)
		if cur, err := p.GetDBVersion(ctx); err != nil {
			return fmt.Errorf("%s: %w", d.name, err)
		} else if cur == 0 {
			continue
		}
		if _, err := p.DownTo(ctx, 0); err != nil {
			return fmt.Errorf("roll back %s: %w", d.name, err)
		}
	}
	return nil
}

// checkDomainVersions refuses a database a newer binary has migrated, in any domain.
func (s *Store) checkDomainVersions(ctx context.Context) error {
	for _, d := range s.domains {
		p := s.providerOf(d)
		cur, err := p.GetDBVersion(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", d.name, err)
		}
		if latest := latestVersion(p); cur > latest {
			return fmt.Errorf("the %s database schema version %d is newer than this binary supports (%d): upgrade DexaFix", d.name, cur, latest)
		}
	}
	return nil
}

func (s *Store) domainsHavePending(ctx context.Context) (bool, error) {
	for _, d := range s.domains {
		if pending, err := s.providerOf(d).HasPending(ctx); err != nil || pending {
			return pending, err
		}
	}
	return false, nil
}

// ---- sealing ----

type storeSealer struct{ s *Store }

func (z storeSealer) Seal(context, plaintext string) string { return z.s.encrypt(plaintext, context) }
func (z storeSealer) Open(context, value string) (string, error) {
	return z.s.decrypt(value, context)
}

// Sealer returns the main key's sealer for the code of a registered domain.
func (s *Store) Sealer() Sealer { return storeSealer{s} }

// rekeyDomains re-encrypts the sealed columns of every domain inside the main transaction. reseal is
// Rekey's own, so that the counting and the error text are the same.
func (s *Store) rekeyDomains(ctx context.Context, tx bun.Tx, dryRun bool, reseal func(kind, value, sealCtx string) (string, error), stats *RekeyStats) error {
	for _, d := range s.domains {
		for _, c := range d.sealed {
			for offset := int64(0); ; offset += rekeyPage {
				var rows []map[string]any
				q := tx.NewSelect().TableExpr("?", bun.Safe(c.Table)).ColumnExpr("?", bun.Ident(c.Column))
				order := make([]string, 0, len(c.Key))
				for _, k := range c.Key {
					q = q.ColumnExpr("?", bun.Ident(k))
					order = append(order, k)
				}
				if err := q.OrderExpr(strings.Join(order, ", ")).Limit(rekeyPage).Offset(offset).Scan(ctx, &rows); err != nil {
					return fmt.Errorf("%s.%s: %w", c.Table, c.Column, err)
				}
				for _, r := range rows {
					old := asText(r[c.Column])
					enc, err := reseal(fmt.Sprintf("%s.%s of %s", c.Table, c.Column, d.name), old, c.Context(r))
					if err != nil {
						return err
					}
					if enc == "" {
						continue
					}
					stats.Domains++
					if dryRun {
						continue
					}
					sqlText := "UPDATE " + c.Table + " SET " + c.Column + " = ? WHERE " + c.Column + " = ?"
					args := []any{enc, old}
					for _, k := range c.Key {
						sqlText += " AND " + k + " = ?"
						args = append(args, r[k])
					}
					res, err := tx.ExecContext(ctx, sqlText, args...)
					if err != nil {
						return err
					}
					if n, _ := res.RowsAffected(); n != 1 {
						return fmt.Errorf("a row of %s changed while the keys were being replaced: stop every process that uses this database and run it again", c.Table)
					}
				}
				if len(rows) < rekeyPage {
					break
				}
			}
		}
	}
	return nil
}

// asText reads a column as text: a NULL is "", which Rekey leaves alone.
func asText(v any) string {
	s, _ := v.(string)
	return s
}

// domainRekeyTables is what lockForRekey locks for the domains.
func (s *Store) domainRekeyTables() []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range s.domains {
		for _, c := range d.sealed {
			if !seen[c.Table] {
				seen[c.Table] = true
				out = append(out, c.Table)
			}
		}
	}
	return out
}

// ---- copy ----

// copyDomainsCheck checks that both stores have the same domains and that the target's are empty.
func copyDomainsCheck(ctx context.Context, src, dst *Store) error {
	if len(src.domains) != len(dst.domains) {
		return errors.New("the databases have different migration domains registered")
	}
	for i, d := range src.domains {
		if dst.domains[i].name != d.name {
			return errors.New("the databases have different migration domains registered")
		}
		sv, err := src.providerOf(d).GetDBVersion(ctx)
		if err != nil {
			return fmt.Errorf("source %s: %w", d.name, err)
		}
		dv, err := dst.providerOf(dst.domains[i]).GetDBVersion(ctx)
		if err != nil {
			return fmt.Errorf("target %s: %w", d.name, err)
		}
		if sv != dv {
			return fmt.Errorf("%s schema versions differ (source %d, target %d): run `dexafix db migrate up` on both", d.name, sv, dv)
		}
		for _, t := range dst.domains[i].tables {
			n, err := dst.db.NewSelect().TableExpr("?", bun.Safe(t.Name)).Count(ctx)
			if err != nil {
				return fmt.Errorf("target: %w", err)
			}
			if n > 0 {
				return errors.New("target database is not empty")
			}
		}
	}
	return nil
}

// copyDomains moves the rows of every domain table, as plain values, and realigns sequences.
func copyDomains(ctx context.Context, src bun.IDB, dst *Store, tx bun.Tx) (int, error) {
	grand := 0
	for _, d := range dst.domains {
		for _, t := range d.tables {
			total := 0
			for offset := int64(0); ; offset += copyBatch {
				var rows []map[string]any
				if err := src.NewSelect().TableExpr("?", bun.Safe(t.Name)).ColumnExpr("*").OrderExpr(t.OrderBy).
					Limit(copyBatch).Offset(offset).Scan(ctx, &rows); err != nil {
					return 0, fmt.Errorf("%s: %w", t.Name, err)
				}
				if len(rows) == 0 {
					break
				}
				if err := insertMaps(ctx, tx, t.Name, rows, dst.driver == DriverPostgres); err != nil {
					return 0, fmt.Errorf("%s: %w", t.Name, err)
				}
				total += len(rows)
				if len(rows) < copyBatch {
					break
				}
			}
			grand += total
			if dst.driver == DriverPostgres && t.Serial != "" {
				q := fmt.Sprintf(`SELECT setval(pg_get_serial_sequence('%[1]s', '%[2]s'), COALESCE(MAX(%[2]s), 1), MAX(%[2]s) IS NOT NULL) FROM %[1]s`, t.Name, t.Serial)
				if _, err := tx.ExecContext(ctx, q); err != nil {
					return 0, fmt.Errorf("reset sequence %s: %w", t.Name, err)
				}
			}
		}
	}
	return grand, nil
}

// insertMaps inserts rows that all have the same columns, in statements small enough for the
// parameter limit of the drivers.
func insertMaps(ctx context.Context, tx bun.Tx, table string, rows []map[string]any, postgres bool) error {
	cols := make([]string, 0, len(rows[0]))
	for c := range rows[0] {
		cols = append(cols, c)
	}
	sort.Strings(cols)
	boolCols := map[string]bool{}
	if postgres {
		var names []string
		if err := tx.NewRaw("SELECT column_name FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND data_type = ?", table, "boolean").Scan(ctx, &names); err != nil {
			return err
		}
		for _, n := range names {
			boolCols[n] = true
		}
	}
	idents := make([]string, len(cols))
	for i, c := range cols {
		idents[i] = c
	}
	one := "(" + strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ") + ")"
	per := max(1, 30000/len(cols))
	for from := 0; from < len(rows); from += per {
		chunk := rows[from:min(from+per, len(rows))]
		args := make([]any, 0, len(chunk)*len(cols))
		marks := make([]string, len(chunk))
		for i, r := range chunk {
			marks[i] = one
			for _, c := range cols {
				v := r[c]
				if boolCols[c] {
					switch n := v.(type) {
					case int64:
						v = n != 0
					case int:
						v = n != 0
					case []byte:
						v = string(n) == "1" || strings.EqualFold(string(n), "true")
					}
				}
				args = append(args, v)
			}
		}
		q := "INSERT INTO " + table + " (" + strings.Join(idents, ", ") + ") VALUES " + strings.Join(marks, ", ")
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return nil
}

// DomainFoldersAgree reports whether a domain's "sqlite" and "postgres" folders hold the same
// migration files (and some). A module's own test calls it on the FS it registers, the same check
// TestMigrationParity makes for the main schema.
func DomainFoldersAgree(fsys fs.FS) error {
	names := func(dir string) (out []string, err error) {
		entries, err := fs.ReadDir(fsys, dir)
		for _, e := range entries {
			out = append(out, e.Name())
		}
		return out, err
	}
	a, err := names(DriverSQLite)
	if err != nil {
		return err
	}
	b, err := names(DriverPostgres)
	if err != nil {
		return err
	}
	if len(a) == 0 || !slices.Equal(a, b) {
		return fmt.Errorf("migration files differ: sqlite=%v postgres=%v", a, b)
	}
	return nil
}
