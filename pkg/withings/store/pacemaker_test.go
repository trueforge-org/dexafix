package yowstore

import (
	"testing"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

func TestPacemakerMigrationPreservesSlots(t *testing.T) {
	check := func(t *testing.T, s *sqlstore.Store) {
		if _, err := s.MigrateDomainTo(ctx, DomainName, 7); err != nil {
			t.Fatal(err)
		}
		if err := s.ExecForTests(ctx, "INSERT INTO yow_slots (device_id, yow_user_id, user_id, short_name) VALUES (7, 1, 10, 'ANN')"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 8); err != nil {
			t.Fatal(err)
		}
		y := NewSQL(s.DB(), s.Sealer())
		slots, err := y.ListSlots(ctx, 7)
		if err != nil || len(slots) != 1 || slots[0].Pacemaker {
			t.Fatal(slots, err)
		}
		if err := y.UpsertScale(ctx, scale(7, macA)); err != nil {
			t.Fatal(err)
		}
		slots[0].Pacemaker = true
		if err := y.ReplaceSlots(ctx, 7, slots); err != nil {
			t.Fatal(err)
		}
		slots, err = y.ListSlots(ctx, 7)
		if err != nil || len(slots) != 1 || !slots[0].Pacemaker {
			t.Fatal(slots, err)
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 7); err != nil {
			t.Fatal(err)
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 8); err != nil {
			t.Fatal(err)
		}
		slots, err = y.ListSlots(ctx, 7)
		if err != nil || len(slots) != 1 || slots[0].Pacemaker {
			t.Fatal(slots, err)
		}
	}
	t.Run("sqlite", func(t *testing.T) { s, _ := open(t); check(t, s) })
	t.Run("postgres", func(t *testing.T) { check(t, openPostgresAt(t, postgresSchema(t))) })
}
