package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store"
)

func TestEstimateSwitchesAreSavedAndStartOn(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, err := s.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if u.WeightSmoothingOff || u.DexaCalibrationOff {
		t.Fatalf("a new user has a switch off: %+v", u)
	}
	for _, c := range [][2]bool{{true, false}, {false, true}, {false, false}} {
		if err := s.UpdateUserSettings(ctx, u.ID, store.UserSettings{WeightSmoothingOff: c[0], DexaCalibrationOff: c[1]}); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetUser(ctx, u.ID)
		if err != nil || got.WeightSmoothingOff != c[0] || got.DexaCalibrationOff != c[1] {
			t.Fatalf("saved %v: %+v, %v", c, got, err)
		}
	}
}

// A database from before the switches keeps its users with both parts on, and loses the columns
// again on the way down.
func TestMigrationToTheEstimateSwitchesKeepsThemOn(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 15); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO users (id, username, created_at) VALUES (51, 'old', ?)", time.Now().UTC()); err != nil {
		t.Fatalf("insert at version 15: %v", err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	u, err := s.GetUser(ctx, 51)
	if err != nil || u.WeightSmoothingOff || u.DexaCalibrationOff {
		t.Fatalf("after the upgrade: %+v %v", u, err)
	}
	if _, err := s.MigrateTo(ctx, 15); err != nil {
		t.Fatalf("down: %v", err)
	}
	for _, column := range []string{"weight_smoothing_off", "dexa_calibration_off"} {
		if _, err := s.db.ExecContext(ctx, "SELECT "+column+" FROM users"); err == nil {
			t.Fatalf("%s is still there after the way down", column)
		}
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// db copy carries the choice.
func TestCopyCarriesEstimateSwitches(t *testing.T) {
	ctx := context.Background()
	src := openFile(t, filepath.Join(t.TempDir(), "src.db"))
	dst := openFile(t, filepath.Join(t.TempDir(), "dst.db"))
	u, err := src.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.UpdateUserSettings(ctx, u.ID, store.UserSettings{WeightSmoothingOff: true, DexaCalibrationOff: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := dst.GetUser(ctx, u.ID)
	if err != nil || !got.WeightSmoothingOff || !got.DexaCalibrationOff {
		t.Fatalf("after the copy: %+v, %v", got, err)
	}
}
