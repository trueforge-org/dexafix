package yowstore

import (
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

func TestScaleObservationsUpgradePageAndKeepRowsWithoutDeletedFinders(t *testing.T) {
	test := func(t *testing.T, s *sqlstore.Store, y *SQL) {
		t.Helper()
		if _, err := s.MigrateDomainTo(ctx, DomainName, 5); err != nil {
			t.Fatal(err)
		}
		u, err := s.CreateUser(ctx, "finder")
		if err != nil {
			t.Fatal(err)
		}
		if err := y.UpsertScale(ctx, scale(7, macA)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 5); err != nil {
			t.Fatal(err)
		}
		if got, err := y.ScaleByMAC(ctx, macA); err != nil || got.DeviceID != 7 {
			t.Fatalf("existing scale lost on upgrade: %+v, %v", got, err)
		}
		unsupported := false
		version := uint32(0)
		for range observationPageSize + 1 {
			if err := y.AddScaleObservation(ctx, ScaleObservation{ObservedAt: t0, FinderID: &u.ID,
				Model: "WBS06", MAC: macA, Rescue: &version, Supported: &unsupported}); err != nil {
				t.Fatal(err)
			}
		}
		rows, cursor, err := y.ScaleObservations(ctx, 0)
		if err != nil || len(rows) != observationPageSize || cursor == 0 {
			t.Fatalf("first page: %d rows, cursor %d, error %v", len(rows), cursor, err)
		}
		for i, row := range rows {
			if row.Finder != "finder" || row.MAC != macA || !row.ObservedAt.Equal(t0) || row.Rescue == nil || *row.Rescue != 0 ||
				row.Supported == nil || *row.Supported || row.Firmware != nil || (i > 0 && rows[i-1].ID <= row.ID) {
				t.Fatalf("incorrect row %d: %+v", i, row)
			}
		}
		admin, err := s.CreateUser(ctx, "admin")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetUserRole(ctx, admin.ID, models.RoleAdmin); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteUser(ctx, u.ID); err != nil {
			t.Fatal(err)
		}
		older, next, err := y.ScaleObservations(ctx, cursor)
		if err != nil || len(older) != 1 || next != 0 || older[0].ID >= cursor || older[0].FinderID != nil || older[0].Finder != "" {
			t.Fatalf("older page: %+v, cursor %d, error %v", older, next, err)
		}
	}
	t.Run("sqlite", func(t *testing.T) { s, y := open(t); test(t, s, y) })
	t.Run("postgres", func(t *testing.T) { s, y := openPostgres(t); test(t, s, y) })
}
