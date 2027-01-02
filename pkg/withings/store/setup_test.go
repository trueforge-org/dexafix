package yowstore

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

func TestSetupSettingsMigrationHasBothDialects(t *testing.T) {
	if err := sqlstore.DomainFoldersAgree(Migrations()); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"sqlite", "postgres"} {
		if _, err := fs.Stat(Migrations(), dir+"/00010_scale_setup.sql"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSetupSettingsMigrationAndStorage(t *testing.T) {
	const settings = `{"IMT":0,"F":2,"G":98100}`
	check := func(t *testing.T, s *sqlstore.Store) {
		if _, err := s.MigrateDomainTo(ctx, DomainName, 9); err != nil {
			t.Fatal(err)
		}
		if err := s.ExecForTests(ctx, "INSERT INTO yow_scales (device_id, mac, model) VALUES (7, ?, 'WBS05')", macA); err != nil {
			t.Fatal(err)
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 10); err != nil {
			t.Fatal(err)
		}
		y := NewSQL(s.DB(), s.Sealer())
		got, err := y.ScaleByDevice(ctx, 7)
		if err != nil || got.Model != "WBS05" || got.SetupSettings != "" {
			t.Fatalf("after migration: %+v %v", got, err)
		}
		if err := y.SetSetupSettings(ctx, 7, settings); err != nil {
			t.Fatal(err)
		}
		got, err = y.ScaleByDevice(ctx, 7)
		if err != nil || got.SetupSettings != settings {
			t.Fatalf("stored setup: %+v %v", got, err)
		}
		if byMAC, err := y.ScaleByMAC(ctx, macA); err != nil || byMAC.SetupSettings != settings {
			t.Fatalf("ScaleByMAC: %+v %v", byMAC, err)
		}
		list, err := y.ListScales(ctx)
		if err != nil || len(list) != 1 || list[0].SetupSettings != settings {
			t.Fatalf("list: %+v %v", list, err)
		}
		// A scale upsert keeps the setup override.
		sc := scale(7, macA)
		sc.Model = "WBS04"
		if err := y.UpsertScale(ctx, sc); err != nil {
			t.Fatal(err)
		}
		got, err = y.ScaleByDevice(ctx, 7)
		if err != nil || got.Model != "WBS04" || got.SetupSettings != settings {
			t.Fatalf("after upsert: %+v %v", got, err)
		}
		if err := y.SetSetupSettings(ctx, 99, "x"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown scale: %v", err)
		}
		// Clearing the override stores the empty default.
		if err := y.SetSetupSettings(ctx, 7, ""); err != nil {
			t.Fatal(err)
		}
		if got, err = y.ScaleByDevice(ctx, 7); err != nil || got.SetupSettings != "" {
			t.Fatalf("cleared: %+v %v", got, err)
		}
		// Going down drops the column and keeps the row; going up adds it empty.
		if err := y.SetSetupSettings(ctx, 7, settings); err != nil {
			t.Fatal(err)
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 9); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := s.DB().NewSelect().TableExpr("yow_scales").ColumnExpr("COUNT(*)").Where("setup_settings = ?", "").Scan(ctx, &n); err == nil {
			t.Fatal("setup_settings column is still there after down")
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 10); err != nil {
			t.Fatal(err)
		}
		got, err = y.ScaleByDevice(ctx, 7)
		if err != nil || got.Model != "WBS04" || got.SetupSettings != "" {
			t.Fatalf("after down and up: %+v %v", got, err)
		}
	}
	t.Run("sqlite", func(t *testing.T) {
		s, _ := open(t)
		check(t, s)
	})
	t.Run("postgres", func(t *testing.T) {
		check(t, openPostgresAt(t, postgresSchema(t)))
	})
}
