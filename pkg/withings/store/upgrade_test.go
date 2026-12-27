package yowstore

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	bridgerecord "github.com/trueforge-org/dexafix/pkg/yow/bridge/record"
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

// Pairings and invitations from before there were two kinds of bridge are YOW's, after the migration
// down and up again.
func TestBridgesFromBeforeTheKindAreYOWs(t *testing.T) {
	check := func(t *testing.T, reopen func(t *testing.T) *sqlstore.Store) {
		s := reopen(t)
		// Down past the challenge of invitations, then past the kind.
		for range 2 {
			if _, err := s.MigrateDomainDown(ctx, DomainName); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.ExecForTests(ctx, "INSERT INTO yow_bridges (helper_id, credential_hash, user_id, household_id, created_at, expires_at)"+
			" VALUES ('h', 'c', 1, 2, ?, ?)", t0, t0.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := s.ExecForTests(ctx, "INSERT INTO yow_bridge_invitations (token_hash, user_id, household_id, expires_at)"+
			" VALUES ('t', 1, 2, ?)", t0.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		s.Close()
		s = reopen(t)
		y := NewSQL(s.DB(), s.Sealer())
		b, err := y.BridgeByCredential(ctx, "c", t0)
		if err != nil || b.Kind != bridgerecord.KindYOW {
			t.Fatalf("%+v %v", b, err)
		}
		if _, err := y.ConsumeInvitation(ctx, "t", bridgerecord.KindDexaFix, "", t0); !errors.Is(err, ErrNotFound) {
			t.Fatalf("the door of another kind: %v", err)
		}
		if inv, err := y.ConsumeInvitation(ctx, "t", bridgerecord.KindYOW, "", t0); err != nil || inv.Kind != bridgerecord.KindYOW {
			t.Fatalf("%+v %v", inv, err)
		}
		// And the kind of a new one is kept.
		if err := y.CreateBridge(ctx, Bridge{HelperID: "own", CredentialHash: "d", UserID: 3, Kind: bridgerecord.KindDexaFix, ExpiresAt: t0.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if b, err := y.BridgeByCredential(ctx, "d", t0); err != nil || b.Kind != bridgerecord.KindDexaFix {
			t.Fatalf("%+v %v", b, err)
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
