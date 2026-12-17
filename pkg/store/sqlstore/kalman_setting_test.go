package sqlstore

import (
	"context"
	"testing"
)

// A database from before the smoother became the only method loses the administrator's switch for
// it, and the settings generation moves so that the other processes read the settings again. The
// other settings stay.
func TestMigrationToTheSmootherAsTheOnlyMethodDeletesItsSetting(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"estimates.kalman_smoother", "estimates.error_covariates"} {
		if _, err := s.db.ExecContext(ctx, "INSERT INTO app_settings (name, value, updated_at) VALUES (?, '1', CURRENT_TIMESTAMP)", name); err != nil {
			t.Fatalf("insert %s at version 11: %v", name, err)
		}
	}
	before, err := s.SettingsGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateTo(ctx, 12); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	count := func(name string) int {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM app_settings WHERE name = ?", name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("estimates.kalman_smoother") != 0 || count("estimates.error_covariates") != 1 {
		t.Fatalf("after the upgrade: smoother rows %d, covariates rows %d", count("estimates.kalman_smoother"), count("estimates.error_covariates"))
	}
	if after, err := s.SettingsGeneration(ctx); err != nil || after != before+1 {
		t.Fatalf("generation %d -> %d, %v", before, after, err)
	}
	if _, err := s.MigrateTo(ctx, 11); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := s.MigrateTo(ctx, 12); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// A database from before the correction for the time of day and the Forbes prior were always on
// loses the administrator's switches for them, and the settings generation moves so that the
// other processes read the settings again. The other settings stay.
func TestMigrationToTheAlwaysOnEstimateAdditionsDeletesTheirSettings(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"estimates.error_covariates", "estimates.forbes_prior", "audit.retention_days"} {
		if _, err := s.db.ExecContext(ctx, "INSERT INTO app_settings (name, value, updated_at) VALUES (?, '1', CURRENT_TIMESTAMP)", name); err != nil {
			t.Fatalf("insert %s at version 12: %v", name, err)
		}
	}
	before, err := s.SettingsGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	count := func(name string) int {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM app_settings WHERE name = ?", name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("estimates.error_covariates") != 0 || count("estimates.forbes_prior") != 0 || count("audit.retention_days") != 1 {
		t.Fatalf("after the upgrade: covariates rows %d, Forbes rows %d, audit rows %d", count("estimates.error_covariates"), count("estimates.forbes_prior"), count("audit.retention_days"))
	}
	if after, err := s.SettingsGeneration(ctx); err != nil || after != before+1 {
		t.Fatalf("generation %d -> %d, %v", before, after, err)
	}
	if _, err := s.MigrateTo(ctx, 12); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
