package yowstore

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// A database from before the body types keeps its slots, without one, and can be written to.
func TestSlotsFromBeforeTheBodyTypeAreKept(t *testing.T) {
	old := fstest.MapFS{"postgres": &fstest.MapFile{Mode: fs.ModeDir}}
	first := "sqlite/00001_init.sql"
	b, err := fs.ReadFile(Migrations(), first)
	if err != nil {
		t.Fatal(err)
	}
	old[first] = &fstest.MapFile{Data: b}
	path := "file:" + filepath.Join(t.TempDir(), "y.db")
	s, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, path, sqlstore.WithMigrationDomain(DomainName, old, VersionTable))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, "INSERT INTO yow_slots (device_id, yow_user_id, user_id, short_name) VALUES (7, 1, 10, 'ANN')"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	_, y := openAt(t, path[len("file:"):], cipherOf(t, 1))
	got, err := y.ListSlots(ctx, 7)
	if err != nil || len(got) != 1 || got[0].ShortName != "ANN" || got[0].BodyType != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := y.UpsertScale(ctx, scale(7, macA)); err != nil {
		t.Fatal(err)
	}
	got[0].BodyType = "standard"
	if err := y.ReplaceSlots(ctx, 7, got); err != nil {
		t.Fatal(err)
	}
}

// Only the DexaFix bridge remains: migration 00007 ends YOW's pairings and invitations and drops the
// kind. Going down brings the column back with the remaining rows as ours.
func TestOnlyDexaFixBridgesSurviveTheEndOfTheKinds(t *testing.T) {
	check := func(t *testing.T, reopen func(t *testing.T) *sqlstore.Store) {
		s := reopen(t)
		if _, err := s.MigrateDomainTo(ctx, DomainName, 6); err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct {
			id, kind string
			user     int
		}{{"old", "yow", 1}, {"own", "dexafix", 3}} {
			if err := s.ExecForTests(ctx, "INSERT INTO yow_bridges (helper_id, credential_hash, user_id, household_id, created_at, expires_at, kind)"+
				" VALUES (?, ?, ?, 2, ?, ?, ?)", row.id, "c"+row.id, row.user, t0, t0.Add(time.Hour), row.kind); err != nil {
				t.Fatal(err)
			}
			if err := s.ExecForTests(ctx, "INSERT INTO yow_bridge_invitations (token_hash, user_id, household_id, expires_at, kind)"+
				" VALUES (?, ?, 2, ?, ?)", "t"+row.id, row.user, t0.Add(time.Hour), row.kind); err != nil {
				t.Fatal(err)
			}
		}
		// kinds counts the rows of a table that have the kind, which fails when the column is gone.
		kinds := func(table, kind string) (n int, err error) {
			err = s.DB().NewSelect().TableExpr(table).ColumnExpr("COUNT(*)").Where("kind = ?", kind).Scan(ctx, &n)
			return n, err
		}
		rows := func(table string) (n int) {
			t.Helper()
			if err := s.DB().NewSelect().TableExpr(table).ColumnExpr("COUNT(*)").Scan(ctx, &n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 7); err != nil {
			t.Fatal(err)
		}
		for _, table := range []string{"yow_bridges", "yow_bridge_invitations"} {
			if rows(table) != 1 {
				t.Fatalf("%s: %d rows", table, rows(table))
			}
			if _, err := kinds(table, "dexafix"); err == nil {
				t.Fatalf("%s still has the kind column", table)
			}
		}
		y := NewSQL(s.DB(), s.Sealer())
		if b, err := y.BridgeByCredential(ctx, "cown", t0); err != nil || b.HelperID != "own" || b.UserID != 3 {
			t.Fatalf("%+v %v", b, err)
		}
		if _, err := y.BridgeByCredential(ctx, "cold", t0); !errors.Is(err, ErrNotFound) {
			t.Fatalf("YOW's pairing: %v", err)
		}

		if _, err := s.MigrateDomainTo(ctx, DomainName, 6); err != nil {
			t.Fatal(err)
		}
		for _, table := range []string{"yow_bridges", "yow_bridge_invitations"} {
			if n, err := kinds(table, "dexafix"); err != nil || n != 1 {
				t.Fatalf("%s after down: %d %v", table, n, err)
			}
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 7); err != nil {
			t.Fatal(err)
		}
		if inv, err := y.ConsumeInvitation(ctx, "town", t0); err != nil || inv.UserID != 3 || inv.HouseholdID != 2 {
			t.Fatalf("%+v %v", inv, err)
		}
		if _, err := y.ConsumeInvitation(ctx, "told", t0); !errors.Is(err, ErrNotFound) {
			t.Fatalf("YOW's invitation: %v", err)
		}
	}
	t.Run("sqlite", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "y.db")
		check(t, func(t *testing.T) *sqlstore.Store { s, _ := openAt(t, path, cipherOf(t, 1)); return s })
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := postgresSchema(t)
		check(t, func(t *testing.T) *sqlstore.Store { return openPostgresAt(t, dsn) })
	})
}
