package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// RekeyStats counts what Rekey changed (or, in a dry run, would change). Current counts values
// that were already sealed with the current key and are left alone.
type RekeyStats struct {
	Emails       int // e-mail addresses of users and shares re-encrypted
	BirthDates   int // user birth dates re-encrypted
	Sexes        int // user sexes re-encrypted
	Integrations int
	Settings     int
	Providers    int
	TOTP         int // two-step verification secrets re-encrypted
	Jobs         int // queued or running worker jobs re-encrypted
	Domains      int // sealed columns of registered migration domains re-encrypted
	Devices      int // sealed values of shared devices re-encrypted
	Body         int // scale readings and DEXA scans re-encrypted
	Lookups      int // e-mail lookup hashes recomputed
	Current      int // encrypted values already under the current key
}

// Changed is the number of values that were or would be rewritten.
func (r RekeyStats) Changed() int {
	return r.Emails + r.BirthDates + r.Sexes + r.Integrations + r.Settings + r.Providers + r.TOTP + r.Jobs + r.Devices + r.Domains + r.Body + r.Lookups
}

// Rekey re-encrypts every encrypted value with the current key, recomputes the e-mail lookup
// hashes (they derive from the key) and writes the new key check value, all in one transaction: it
// completes or leaves the database untouched. Values already sealed with the current key are
// skipped, so a run can be repeated. Any value that no configured key can open fails the whole run.
// With dryRun nothing is written and the result reports what would change.
func (s *Store) Rekey(ctx context.Context, dryRun bool) (RekeyStats, error) {
	var stats RekeyStats
	if s.cipher == nil {
		return stats, errors.New("rekey needs an encryption key")
	}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		stats = RekeyStats{}
		// A server that still runs would write between the reads below and the updates. On PostgreSQL
		// the tables are locked against writers (reads go on) for the whole run; on every database
		// each update also checks that the row still holds the value that was read.
		if !dryRun {
			if err := lockForRekey(ctx, tx, s.driver, append([]string{"users", "user_integrations", "app_settings", "auth_providers", "user_totp", "worker_jobs", "unattributed_refs", "relay_messages", "data_shares"}, s.domainRekeyTables()...)...); err != nil {
				return err
			}
		}

		// reseal returns the value sealed with the current key, or "" when it is already there. A value
		// that was never sealed (written before a key was set) is sealed now: reading still accepts
		// it, and this is how a database moves to all-encrypted.
		reseal := func(kind, value, sealCtx string) (string, error) {
			if value == "" {
				return "", nil
			}
			if !strings.HasPrefix(value, encPrefix) {
				return s.cipher.seal(value, sealCtx), nil
			}
			plain, e, err := s.cipher.open(value, sealCtx)
			if err != nil {
				return "", fmt.Errorf("%s: %w", kind, err)
			}
			if e == s.cipher.current && strings.HasPrefix(value, encV2) {
				stats.Current++
				return "", nil
			}
			return s.cipher.seal(plain, sealCtx), nil
		}

		var integrations []integrationRow
		if err := tx.NewSelect().Model(&integrations).Scan(ctx); err != nil {
			return err
		}
		for _, r := range integrations {
			enc, err := reseal(fmt.Sprintf("integration of user %d (%s)", r.UserID, r.Provider), r.Data, integrationContext(r.UserID, r.Provider))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Integrations++
			if dryRun {
				continue
			}
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*integrationRow)(nil)).Set("data = ?", enc).
				Where("user_id = ?", r.UserID).Where("provider = ?", r.Provider).Where("data = ?", r.Data), "an integration"); err != nil {
				return err
			}
		}

		var settings []settingRow
		if err := tx.NewSelect().Model(&settings).Scan(ctx); err != nil {
			return err
		}
		for _, r := range settings {
			if r.Name == checkSetting {
				continue
			}
			enc, err := reseal("setting "+r.Name, r.Value, settingContext(r.Name))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Settings++
			if dryRun {
				continue
			}
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*settingRow)(nil)).Set("value = ?", enc).Where("name = ?", r.Name).Where("value = ?", r.Value), "setting "+r.Name); err != nil {
				return err
			}
		}

		var providers []providerRow
		if err := tx.NewSelect().Model(&providers).Scan(ctx); err != nil {
			return err
		}
		for _, r := range providers {
			enc, err := reseal("sign-in provider "+r.Slug, r.ClientSecret, providerContext(r.Slug))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Providers++
			if dryRun {
				continue
			}
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*providerRow)(nil)).Set("client_secret = ?", enc).Where("slug = ?", r.Slug).Where("client_secret = ?", r.ClientSecret), "provider "+r.Slug); err != nil {
				return err
			}
		}

		var totps []totpRow
		if err := tx.NewSelect().Model(&totps).OrderExpr("user_id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range totps {
			enc, err := reseal(fmt.Sprintf("two-step verification secret of user %d", r.UserID), r.Secret, totpContext(r.UserID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.TOTP++
			if dryRun {
				continue
			}
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*totpRow)(nil)).Set("secret = ?", enc).Where("user_id = ?", r.UserID).Where("secret = ?", r.Secret), "a two-step secret"); err != nil {
				return err
			}
		}

		// Ended jobs have no payload left and their result is only a summary, but all are resealed.
		// The history can be long: read it in pages by id rather than all at once.
		var lastJob int64
		for {
			var jobs []jobRow
			if err := tx.NewSelect().Model(&jobs).Where("id > ?", lastJob).OrderExpr("id").Limit(rekeyPage).Scan(ctx); err != nil {
				return err
			}
			if len(jobs) == 0 {
				break
			}
			lastJob = jobs[len(jobs)-1].ID
			for _, r := range jobs {
				payload, err := reseal("payload of job "+r.PublicID, r.Payload, jobPayloadContext(r.PublicID))
				if err != nil {
					return err
				}
				result, err := reseal("result of job "+r.PublicID, r.Result, jobResultContext(r.PublicID))
				if err != nil {
					return err
				}
				if payload == "" && result == "" {
					continue
				}
				stats.Jobs++
				if dryRun {
					continue
				}
				q := tx.NewUpdate().Model((*jobRow)(nil)).Where("id = ?", r.ID).Where("payload = ?", r.Payload).Where("result = ?", r.Result)
				if payload != "" {
					q = q.Set("payload = ?", payload)
				}
				if result != "" {
					q = q.Set("result = ?", result)
				}
				if err := exactlyOne(ctx, q, "job "+r.PublicID); err != nil {
					return err
				}
			}
		}

		var users []userRow
		if err := tx.NewSelect().Model(&users).OrderExpr("id").Scan(ctx); err != nil {
			return err
		}
		for _, r := range users {
			if r.Email == "" {
				continue
			}
			kind := fmt.Sprintf("e-mail of user %d", r.ID)
			enc, err := reseal(kind, r.Email, emailContext(r.ID))
			if err != nil {
				return err
			}
			email, _ := s.decrypt(r.Email, emailContext(r.ID)) // reseal opened it just now
			lookup := s.emailLookup(models.NormalizeEmail(email))
			lookupChanged := lookup != nil && (r.EmailLookup == nil || *r.EmailLookup != *lookup)
			if enc == "" && !lookupChanged {
				continue
			}
			if enc != "" {
				stats.Emails++
			}
			if lookupChanged {
				stats.Lookups++
			}
			if dryRun {
				continue
			}
			q := tx.NewUpdate().Model((*userRow)(nil)).Where("id = ?", r.ID).Where("email = ?", r.Email)
			if enc != "" {
				q = q.Set("email = ?", enc)
			}
			if lookupChanged {
				q = q.Set("email_lookup = ?", lookup)
			}
			if err := exactlyOne(ctx, q, fmt.Sprintf("user %d", r.ID)); err != nil {
				return err
			}
		}

		if err := s.rekeyShares(ctx, tx, dryRun, reseal, &stats); err != nil {
			return err
		}

		for _, r := range users {
			enc, err := reseal(fmt.Sprintf("birth date of user %d", r.ID), r.BirthDate, birthDateContext(r.ID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.BirthDates++
			if dryRun {
				continue
			}
			q := tx.NewUpdate().Model((*userRow)(nil)).Set("birth_date = ?", enc).Where("id = ?", r.ID).Where("birth_date = ?", r.BirthDate)
			if err := exactlyOne(ctx, q, fmt.Sprintf("user %d", r.ID)); err != nil {
				return err
			}
		}

		for _, r := range users {
			enc, err := reseal(fmt.Sprintf("sex of user %d", r.ID), r.Sex, sexContext(r.ID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Sexes++
			if dryRun {
				continue
			}
			q := tx.NewUpdate().Model((*userRow)(nil)).Set("sex = ?", enc).Where("id = ?", r.ID).Where("sex = ?", r.Sex)
			if err := exactlyOne(ctx, q, fmt.Sprintf("user %d", r.ID)); err != nil {
				return err
			}
		}

		if err := s.rekeyDevices(ctx, tx, dryRun, reseal, &stats); err != nil {
			return err
		}
		if err := s.rekeyDomains(ctx, tx, dryRun, reseal, &stats); err != nil {
			return err
		}

		if dryRun {
			return nil
		}
		return s.writeCheck(ctx, tx)
	})
	if err != nil {
		return RekeyStats{}, err
	}
	// The body domain is a transaction of its own (it can live in another database). Each part
	// completes or changes nothing and can be repeated, so a run that stops between them is resumed
	// by running it again, with the previous key still configured.
	if s.BodyStore != nil {
		b, err := s.BodyStore.Rekey(ctx, dryRun)
		if err != nil {
			return RekeyStats{}, err
		}
		stats.Body, stats.Current = b.Changed, stats.Current+b.Current
	}
	return stats, nil
}

// rekeyPage is how many rows of a long table are read at once.
const rekeyPage = 500

// lockForRekey locks the tables against writers until the transaction ends (PostgreSQL only: SQLite
// takes the one write lock with its first update, and the checks in exactlyOne cover the rest).
func lockForRekey(ctx context.Context, tx bun.Tx, driver string, tables ...string) error {
	if driver != DriverPostgres {
		return nil
	}
	_, err := tx.ExecContext(ctx, "LOCK TABLE "+strings.Join(tables, ", ")+" IN SHARE ROW EXCLUSIVE MODE")
	return err
}

// exactlyOne runs an update that is keyed on the value that was read and fails when it changed no
// row: somebody wrote the row after it was read, and putting the old data back would undo that
// (for a refresh token that works once, it would lose it). The message says what to do.
func exactlyOne(ctx context.Context, q *bun.UpdateQuery, what string) error {
	res, err := q.Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("%s changed while the keys were being replaced: stop every process that uses this database and run it again", what)
	}
	return nil
}

// rekeyDevices re-encrypts the sealed values of the shared devices: the candidates of the pointers to
// readings that wait for an owner, and the payloads of the relay.
func (s *Store) rekeyDevices(ctx context.Context, tx bun.Tx, dryRun bool, reseal func(kind, value, sealCtx string) (string, error), stats *RekeyStats) error {
	var refs []unattributedRefRow
	if err := tx.NewSelect().Model(&refs).OrderExpr("id").Scan(ctx); err != nil {
		return err
	}
	for _, r := range refs {
		enc, err := reseal(fmt.Sprintf("candidates of unattributed reading %d", r.ID), r.Candidates, unattributedRefContext(r.ID))
		if err != nil {
			return err
		}
		if enc == "" {
			continue
		}
		stats.Devices++
		if dryRun {
			continue
		}
		if err := exactlyOne(ctx, tx.NewUpdate().Model((*unattributedRefRow)(nil)).Set("candidates = ?", enc).Where("id = ?", r.ID).Where("candidates = ?", r.Candidates), fmt.Sprintf("unattributed reading %d", r.ID)); err != nil {
			return err
		}
	}
	var last int64
	for {
		var msgs []relayRow
		if err := tx.NewSelect().Model(&msgs).Where("id > ?", last).OrderExpr("id").Limit(rekeyPage).Scan(ctx); err != nil {
			return err
		}
		if len(msgs) == 0 {
			return nil
		}
		last = msgs[len(msgs)-1].ID
		for _, r := range msgs {
			enc, err := reseal(fmt.Sprintf("relay message %d", r.ID), r.Payload, relayContext(r.ID))
			if err != nil {
				return err
			}
			if enc == "" {
				continue
			}
			stats.Devices++
			if dryRun {
				continue
			}
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*relayRow)(nil)).Set("payload = ?", enc).Where("id = ?", r.ID).Where("payload = ?", r.Payload), fmt.Sprintf("relay message %d", r.ID)); err != nil {
				return err
			}
		}
	}
}
