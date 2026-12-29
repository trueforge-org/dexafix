package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/pressly/goose/v3"
	"github.com/rs/zerolog/log"
	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// BodyStore is the body domain: a user's scale readings and DEXA scans, and the counter of their
// changes. It has its own migrations (migrations/body, with a version table of its own), its own
// key check and a cipher of its own, so it can live in a database of its own, in the process of the
// body service. Inside a Store it shares the connection pool of the main database.
type BodyStore struct {
	db       *bun.DB
	driver   string
	maxConns int
	cipher   *Cipher // the body domain's cipher; nil leaves new values unencrypted
	ownsDB   bool    // Close closes the pool (OpenBody); inside a Store the Store does
}

var _ store.BodyStore = (*BodyStore)(nil)

// Ping checks that the database answers.
func (b *BodyStore) Ping(ctx context.Context) error { return b.db.PingContext(ctx) }

// bodyMigrationTable is the goose version table of the body domain, so that its migrations and the
// main database's count separately even in one database.
const bodyMigrationTable = "goose_body_version"

// checkBody is the body_meta row holding the key check value, like checkSetting for the main database.
const checkBody = "crypto.check"

// OpenBody opens a database that holds only the body domain, for the body service. The cipher
// option (WithCipher) is a master key: the body key derives from it, so a body process may share
// the key file of the main backend, or have one of its own. WithoutMigrate and RequireMigrated work
// as for Open.
func OpenBody(ctx context.Context, driver, dsn string, opts ...Option) (*BodyStore, error) {
	cfg := openConfig{}
	for _, o := range opts {
		o(&cfg)
	}
	db, maxConns, err := connect(ctx, driver, dsn)
	if err != nil {
		return nil, err
	}
	b := &BodyStore{db: db, driver: driver, maxConns: maxConns, ownsDB: true}
	if cfg.cipher != nil {
		b.cipher = cfg.cipher.bodyCipher()
	}
	switch cfg.migrate {
	case migrateUp:
		if _, err := b.Migrate(ctx); err != nil {
			b.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
	case migrateRequire:
		pending, err := b.HasPending(ctx)
		if err == nil && pending {
			err = errors.New("the body database has pending migrations: enable --auto-migrate")
		}
		if err != nil {
			b.Close()
			return nil, err
		}
	}
	if cfg.cipher != nil && cfg.migrate != migrateSkip {
		write, err := b.verifyKey(ctx)
		if err != nil {
			b.Close()
			return nil, err
		}
		if write != nil {
			if err := write(); err != nil {
				b.Close()
				return nil, err
			}
		}
		if err := b.encryptExisting(ctx); err != nil {
			b.Close()
			return nil, fmt.Errorf("encrypt existing data: %w", err)
		}
	}
	if cfg.migrate != migrateSkip {
		if err := b.upgradeMeasurements(ctx); err != nil {
			b.Close()
			return nil, fmt.Errorf("upgrade measurements: %w", err)
		}
	}
	return b, nil
}

// Close closes the connection pool when this store opened it. Inside a Store it does nothing: the
// Store closes the pool.
func (b *BodyStore) Close() error {
	if b.ownsDB {
		return b.db.Close()
	}
	return nil
}

// MaxConns is the size of the connection pool.
func (b *BodyStore) MaxConns() int { return b.maxConns }

// ---- migrations ----

// provider cannot fail, see Store.provider.
func (b *BodyStore) provider() *goose.Provider {
	sub := must.Value(fs.Sub(migrationsFS, "migrations/body/"+b.driver))
	dialect := goose.DialectSQLite3
	if b.driver == DriverPostgres {
		dialect = goose.DialectPostgres
	}
	return must.Value(goose.NewProvider(dialect, b.db.DB, sub, goose.WithTableName(bodyMigrationTable)))
}

// Migrate applies the pending migrations of the body domain.
func (b *BodyStore) Migrate(ctx context.Context) ([]*goose.MigrationResult, error) {
	p := b.provider()
	cur, err := p.GetDBVersion(ctx)
	if err != nil {
		return nil, err
	}
	if latest := latestVersion(p); cur > latest {
		return nil, fmt.Errorf("the body database schema version %d is newer than this binary supports (%d): upgrade DexaFix", cur, latest)
	}
	return p.Up(ctx)
}

// HasPending reports whether the body domain has unapplied migrations.
func (b *BodyStore) HasPending(ctx context.Context) (bool, error) {
	return b.provider().HasPending(ctx)
}

// SchemaVersion is the applied migration version of the body domain (0 = none).
func (b *BodyStore) SchemaVersion(ctx context.Context) (int64, error) {
	return b.provider().GetDBVersion(ctx)
}

// ---- key check, encryption of plaintext rows, rotation ----

// firstEncryptedBody finds one encrypted row of the body domain and the context that seals it.
func firstEncryptedBody(ctx context.Context, db queryer) (value, sealCtx string, found bool, err error) {
	var (
		scale     []scaleRow
		dexa      []dexaRow
		meas      []measurementRow
		devs      []deviceRow
		ser       []seriesRow
		unat      []unattributedRow
		sleepHrs  []sleepHourRow
		sleepRecs []sleepRecordRow
		sleepClps []sleepClipRow
	)
	if err = db.NewSelect().Model(&scale).Where("data LIKE ?", encPrefix+"%").Limit(1).Scan(ctx); err != nil {
		return
	}
	if len(scale) > 0 {
		return scale[0].Data, scaleContext(scale[0].UserID, scale[0].RowUID), true, nil
	}
	if err = db.NewSelect().Model(&dexa).Where("data LIKE ?", encPrefix+"%").Limit(1).Scan(ctx); err != nil {
		return
	}
	if len(dexa) > 0 {
		return dexa[0].Data, dexaContext(dexa[0].UserID, dexa[0].RowUID), true, nil
	}
	if err = db.NewSelect().Model(&meas).Where("data LIKE ?", encPrefix+"%").Limit(1).Scan(ctx); err != nil {
		return
	}
	if len(meas) > 0 {
		return meas[0].Data, measurementContext(meas[0].UserID, meas[0].RowUID), true, nil
	}
	if err = db.NewSelect().Model(&devs).Where("data LIKE ?", encPrefix+"%").Limit(1).Scan(ctx); err != nil {
		return
	}
	if len(devs) > 0 {
		return devs[0].Data, deviceContext(devs[0].UserID, devs[0].RowUID), true, nil
	}
	if err = db.NewSelect().Model(&ser).Where("data LIKE ?", encPrefix+"%").Limit(1).Scan(ctx); err != nil {
		return
	}
	if len(ser) > 0 {
		return ser[0].Data, seriesContext(ser[0].UserID, ser[0].RowUID), true, nil
	}
	if err = db.NewSelect().Model(&unat).Where("data LIKE ?", encPrefix+"%").Limit(1).Scan(ctx); err != nil {
		return
	}
	if len(unat) > 0 {
		return unat[0].Data, unattributedContext(unat[0].ScaleRef, unat[0].RowUID), true, nil
	}
	if err = db.NewSelect().Model(&sleepHrs).Where("data LIKE ?", encPrefix+"%").Limit(1).Scan(ctx); err != nil {
		return
	}
	if len(sleepHrs) > 0 {
		return sleepHrs[0].Data, sleepHourContext(sleepHrs[0].UserID, sleepHrs[0].RowUID), true, nil
	}
	if err = db.NewSelect().Model(&sleepRecs).Where("data LIKE ?", encPrefix+"%").Limit(1).Scan(ctx); err != nil {
		return
	}
	if len(sleepRecs) > 0 {
		return sleepRecs[0].Data, sleepRecordContext(sleepRecs[0].UserID, sleepRecs[0].RowUID), true, nil
	}
	if err = db.NewSelect().Model(&sleepClps).Where("data LIKE ?", encPrefix+"%").Limit(1).Scan(ctx); err != nil {
		return
	}
	if len(sleepClps) > 0 {
		return sleepClps[0].Data, sleepClipContext(sleepClps[0].UserID, sleepClps[0].RowUID), true, nil
	}
	return "", "", false, nil
}

// errWrongBodyKey explains a body key that does not match the body data.
const errWrongBodyKey = "the body encryption key does not match this database: the key file is missing, the wrong file, " +
	"or a different key created the readings and scans. Restore the original key; to switch to a new key keep the " +
	"old one as a previous key and run `dexafix db rekey` for the body data"

// verifyKey makes sure the configured key belongs to this body data: it compares the check value in
// body_meta, writes it on first use (only when no encrypted row exists that could belong to another
// key), and for a database that has none opens one of the rows. Like the main store's, it only
// decides; the caller writes the check it returns once every domain has accepted the key.
func (b *BodyStore) verifyKey(ctx context.Context) (write func() error, err error) {
	var row bodyMetaRow
	err = b.db.NewSelect().Model(&row).Where("name = ?", checkBody).Scan(ctx)
	switch {
	case err == nil:
		e := b.cipher.matchCheck(row.Value)
		if e == nil {
			return nil, errors.New(errWrongBodyKey)
		}
		if e != b.cipher.current {
			log.Warn().Str("key", e.id).Msg("the readings and scans are still encrypted with a previous key: run `dexafix db rekey`")
		}
		return nil, nil
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	value, vctx, found, err := firstEncryptedBody(ctx, b.db)
	if err != nil {
		return nil, err
	}
	if found {
		_, e, err := b.cipher.open(value, vctx)
		if err != nil {
			return nil, fmt.Errorf("%s (%w)", errWrongBodyKey, err)
		}
		if e != b.cipher.current {
			log.Warn().Str("key", e.id).Msg("the readings and scans are still encrypted with a previous key: run `dexafix db rekey`")
			return nil, nil
		}
	}
	return func() error { return b.writeCheck(ctx, b.db) }, nil
}

func (b *BodyStore) writeCheck(ctx context.Context, db execer) error {
	row := bodyMetaRow{Name: checkBody, Value: b.cipher.current.check, UpdatedAt: now()}
	_, err := db.NewInsert().Model(&row).
		On("CONFLICT (name) DO UPDATE").
		Set("value = EXCLUDED.value").
		// The date marks when this key was introduced: writing the same check again keeps it.
		Set("updated_at = CASE WHEN body_meta_row.value = EXCLUDED.value THEN body_meta_row.updated_at ELSE EXCLUDED.updated_at END").
		Exec(ctx)
	return err
}

// HasEncryptedValues reports whether the body data holds encrypted rows.
func (b *BodyStore) HasEncryptedValues(ctx context.Context) (bool, error) {
	_, _, found, err := firstEncryptedBody(ctx, b.db)
	if err != nil && isMissingTable(err) {
		return false, nil
	}
	return found, err
}

// encryptExisting encrypts rows written while there was no key. It runs in one transaction and
// skips rows that are already encrypted, so it is safe on every start.
func (b *BodyStore) encryptExisting(ctx context.Context) error {
	return b.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		needs := func(v string) bool { return v != "" && !strings.HasPrefix(v, encPrefix) }
		var scales []scaleRow
		if err := tx.NewSelect().Model(&scales).Scan(ctx); err != nil {
			return err
		}
		for _, r := range scales {
			if !needs(r.Data) {
				continue
			}
			enc := b.cipher.seal(r.Data, scaleContext(r.UserID, r.RowUID))
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*scaleRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Where("data = ?", r.Data), fmt.Sprintf("scale reading %d", r.ID)); err != nil {
				return err
			}
		}
		var dexas []dexaRow
		if err := tx.NewSelect().Model(&dexas).Scan(ctx); err != nil {
			return err
		}
		for _, r := range dexas {
			if !needs(r.Data) {
				continue
			}
			enc := b.cipher.seal(r.Data, dexaContext(r.UserID, r.RowUID))
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*dexaRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Where("data = ?", r.Data), fmt.Sprintf("dexa scan %d", r.ID)); err != nil {
				return err
			}
		}
		var meas []measurementRow
		if err := tx.NewSelect().Model(&meas).Scan(ctx); err != nil {
			return err
		}
		for _, r := range meas {
			if !needs(r.Data) {
				continue
			}
			enc := b.cipher.seal(r.Data, measurementContext(r.UserID, r.RowUID))
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*measurementRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Where("data = ?", r.Data), fmt.Sprintf("measurement %d", r.ID)); err != nil {
				return err
			}
		}
		var devs []deviceRow
		if err := tx.NewSelect().Model(&devs).Scan(ctx); err != nil {
			return err
		}
		for _, r := range devs {
			if !needs(r.Data) {
				continue
			}
			enc := b.cipher.seal(r.Data, deviceContext(r.UserID, r.RowUID))
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*deviceRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Where("data = ?", r.Data), fmt.Sprintf("device %d", r.ID)); err != nil {
				return err
			}
		}
		var ser []seriesRow
		if err := tx.NewSelect().Model(&ser).Scan(ctx); err != nil {
			return err
		}
		for _, r := range ser {
			if !needs(r.Data) {
				continue
			}
			enc := b.cipher.seal(r.Data, seriesContext(r.UserID, r.RowUID))
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*seriesRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Where("data = ?", r.Data), fmt.Sprintf("series %d", r.ID)); err != nil {
				return err
			}
		}
		var unat []unattributedRow
		if err := tx.NewSelect().Model(&unat).Scan(ctx); err != nil {
			return err
		}
		for _, r := range unat {
			if !needs(r.Data) {
				continue
			}
			enc := b.cipher.seal(r.Data, unattributedContext(r.ScaleRef, r.RowUID))
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*unattributedRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Where("data = ?", r.Data), fmt.Sprintf("unattributed reading %d", r.ID)); err != nil {
				return err
			}
		}
		var sleepHrs []sleepHourRow
		if err := tx.NewSelect().Model(&sleepHrs).Scan(ctx); err != nil {
			return err
		}
		for _, r := range sleepHrs {
			if !needs(r.Data) {
				continue
			}
			enc := b.cipher.seal(r.Data, sleepHourContext(r.UserID, r.RowUID))
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*sleepHourRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Where("data = ?", r.Data), fmt.Sprintf("sleep hour %d", r.ID)); err != nil {
				return err
			}
		}
		var sleepRecs []sleepRecordRow
		if err := tx.NewSelect().Model(&sleepRecs).Scan(ctx); err != nil {
			return err
		}
		for _, r := range sleepRecs {
			if !needs(r.Data) {
				continue
			}
			enc := b.cipher.seal(r.Data, sleepRecordContext(r.UserID, r.RowUID))
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*sleepRecordRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Where("data = ?", r.Data), fmt.Sprintf("sleep record %d", r.ID)); err != nil {
				return err
			}
		}
		var sleepClips []sleepClipRow
		if err := tx.NewSelect().Model(&sleepClips).Scan(ctx); err != nil {
			return err
		}
		for _, r := range sleepClips {
			if !needs(r.Data) {
				continue
			}
			enc := b.cipher.seal(r.Data, sleepClipContext(r.UserID, r.RowUID))
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*sleepClipRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Where("data = ?", r.Data), fmt.Sprintf("sleep clip %d", r.ID)); err != nil {
				return err
			}
		}
		return nil
	})
}

// BodyRekeyStats counts what Rekey changed (or, in a dry run, would change) in the body data.
type BodyRekeyStats struct {
	Changed int // rows re-encrypted
	Current int // rows already under the current key
}

// Rekey re-encrypts every row with the current body key and writes the new check value, in one
// transaction: it completes or leaves the data untouched. Rows already under the current key are
// skipped, so a run can be repeated. With dryRun nothing is written.
func (b *BodyStore) Rekey(ctx context.Context, dryRun bool) (BodyRekeyStats, error) {
	var stats BodyRekeyStats
	if b.cipher == nil {
		return stats, errors.New("rekey needs an encryption key")
	}
	err := b.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		stats = BodyRekeyStats{}
		if !dryRun { // writers wait on PostgreSQL; every update below also checks what it read
			if err := lockForRekey(ctx, tx, b.driver, "scale_readings", "dexa_scans", "measurements", "devices", "series", "unattributed_readings", "sleep_hours", "sleep_records", "sleep_clips"); err != nil {
				return err
			}
		}
		// The context (user and row_uid) stays the same, so only the data column changes.
		reseal := func(kind, value, sealCtx string) (string, error) {
			if value == "" {
				return "", nil
			}
			if !strings.HasPrefix(value, encPrefix) { // never sealed: sealed now (see Store.Rekey)
				return b.cipher.seal(value, sealCtx), nil
			}
			plain, e, err := b.cipher.open(value, sealCtx)
			if err != nil {
				return "", fmt.Errorf("%s: %w", kind, err)
			}
			if e == b.cipher.current && strings.HasPrefix(value, encV2) {
				stats.Current++
				return "", nil
			}
			return b.cipher.seal(plain, sealCtx), nil
		}
		var scales []scaleRow
		if err := tx.NewSelect().Model(&scales).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range scales {
			enc, err := reseal(fmt.Sprintf("scale reading %d", r.ID), r.Data, scaleContext(r.UserID, r.RowUID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Changed++
			if dryRun {
				continue
			}
			if _, err := tx.NewUpdate().Model((*scaleRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
		}
		var dexas []dexaRow
		if err := tx.NewSelect().Model(&dexas).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range dexas {
			enc, err := reseal(fmt.Sprintf("dexa scan %d", r.ID), r.Data, dexaContext(r.UserID, r.RowUID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Changed++
			if dryRun {
				continue
			}
			if _, err := tx.NewUpdate().Model((*dexaRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
		}
		var meas []measurementRow
		if err := tx.NewSelect().Model(&meas).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range meas {
			enc, err := reseal(fmt.Sprintf("measurement %d", r.ID), r.Data, measurementContext(r.UserID, r.RowUID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Changed++
			if dryRun {
				continue
			}
			if _, err := tx.NewUpdate().Model((*measurementRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
		}
		var devs []deviceRow
		if err := tx.NewSelect().Model(&devs).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range devs {
			enc, err := reseal(fmt.Sprintf("device %d", r.ID), r.Data, deviceContext(r.UserID, r.RowUID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Changed++
			if dryRun {
				continue
			}
			if _, err := tx.NewUpdate().Model((*deviceRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
		}
		var ser []seriesRow
		if err := tx.NewSelect().Model(&ser).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range ser {
			enc, err := reseal(fmt.Sprintf("series %d", r.ID), r.Data, seriesContext(r.UserID, r.RowUID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Changed++
			if dryRun {
				continue
			}
			if _, err := tx.NewUpdate().Model((*seriesRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
		}
		var unat []unattributedRow
		if err := tx.NewSelect().Model(&unat).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range unat {
			enc, err := reseal(fmt.Sprintf("unattributed reading %d", r.ID), r.Data, unattributedContext(r.ScaleRef, r.RowUID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Changed++
			if dryRun {
				continue
			}
			if _, err := tx.NewUpdate().Model((*unattributedRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
		}
		var sleepHrs []sleepHourRow
		if err := tx.NewSelect().Model(&sleepHrs).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range sleepHrs {
			enc, err := reseal(fmt.Sprintf("sleep hour %d", r.ID), r.Data, sleepHourContext(r.UserID, r.RowUID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Changed++
			if dryRun {
				continue
			}
			if _, err := tx.NewUpdate().Model((*sleepHourRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
		}
		var sleepRecs []sleepRecordRow
		if err := tx.NewSelect().Model(&sleepRecs).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range sleepRecs {
			enc, err := reseal(fmt.Sprintf("sleep record %d", r.ID), r.Data, sleepRecordContext(r.UserID, r.RowUID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Changed++
			if dryRun {
				continue
			}
			if _, err := tx.NewUpdate().Model((*sleepRecordRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
		}
		var sleepClips []sleepClipRow
		if err := tx.NewSelect().Model(&sleepClips).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range sleepClips {
			enc, err := reseal(fmt.Sprintf("sleep clip %d", r.ID), r.Data, sleepClipContext(r.UserID, r.RowUID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Changed++
			if dryRun {
				continue
			}
			if _, err := tx.NewUpdate().Model((*sleepClipRow)(nil)).Set("data = ?", enc).Where("id = ?", r.ID).Exec(ctx); err != nil {
				return err
			}
		}
		if dryRun {
			return nil
		}
		return b.writeCheck(ctx, tx)
	})
	if err != nil {
		return BodyRekeyStats{}, err
	}
	return stats, nil
}
