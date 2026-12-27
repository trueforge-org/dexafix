package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestUnitsAreSavedAndDefaultToEmpty(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, err := s.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if u.WeightUnit != "" || u.HeightUnit != "" {
		t.Fatalf("a new user chose units: %+v", u)
	}
	for _, c := range [][2]string{{"st", "ft"}, {"lb", "cm"}, {"", ""}} {
		if err := s.UpdateUserUnits(ctx, u.ID, c[0], c[1]); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetUser(ctx, u.ID)
		if err != nil || got.WeightUnit != c[0] || got.HeightUnit != c[1] {
			t.Fatalf("saved %v: %q %q, %v", c, got.WeightUnit, got.HeightUnit, err)
		}
	}
}

// A database from before the units keeps its users, who read kg and cm, and loses the columns again
// on the way down.
func TestMigrationToTheUnitsKeepsUsersInMetric(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 14); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO users (id, username, created_at, height_cm) VALUES (51, 'old', ?, 175)", time.Now().UTC()); err != nil {
		t.Fatalf("insert at version 14: %v", err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	u, err := s.GetUser(ctx, 51)
	if err != nil || u.WeightUnit != "" || u.HeightUnit != "" || u.HeightCm == nil || *u.HeightCm != 175 {
		t.Fatalf("after the upgrade: %+v %v", u, err)
	}
	if _, err := s.MigrateTo(ctx, 14); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "SELECT weight_unit FROM users"); err == nil {
		t.Fatal("the column is still there after the way down")
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// db copy carries the choice.
func TestCopyCarriesUnits(t *testing.T) {
	ctx := context.Background()
	src := openFile(t, filepath.Join(t.TempDir(), "src.db"))
	dst := openFile(t, filepath.Join(t.TempDir(), "dst.db"))
	u, err := src.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.UpdateUserUnits(ctx, u.ID, "st", "ft"); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := dst.GetUser(ctx, u.ID)
	if err != nil || got.WeightUnit != "st" || got.HeightUnit != "ft" {
		t.Fatalf("after the copy: %+v, %v", got, err)
	}
}
