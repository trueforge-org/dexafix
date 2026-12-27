package sqlstore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// A review user and an administrator exclude each other, in either order.
func TestAReviewUserIsNeverAnAdministrator(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	root, err := s.CreateUser(ctx, "root")
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.CreateUser(ctx, "apple")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetUserReview(ctx, root.ID, true); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("an administrator: %v", err)
	}
	if err := s.SetUserReview(ctx, 999, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("nobody: %v", err)
	}
	if err := s.SetUserReview(ctx, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUserRole(ctx, u.ID, models.RoleAdmin); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("promoting a review user: %v", err)
	}
	if got, err := s.GetUser(ctx, u.ID); err != nil || !got.ReviewUser || got.IsAdmin() {
		t.Fatal(got, err)
	}
	if err := s.SetUserReview(ctx, u.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUserRole(ctx, u.ID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
}

// Removing the data of one source leaves the others, and the scans.
func TestDeleteBodyDataFromOneSource(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, err := s.CreateUser(ctx, "apple")
	if err != nil {
		t.Fatal(err)
	}
	w, at := 80.0, time.Date(2026, 1, 2, 8, 0, 0, 0, time.UTC)
	for _, src := range []string{models.SourceReview, "script"} {
		ext := "1"
		if _, err := s.UpsertScaleReadings(ctx, u.ID, []models.ScaleReading{{MeasuredAt: at, Source: src, ExternalID: &ext, WeightKg: &w}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{{MeasuredAt: at, Source: src, ExternalID: "1", Method: models.MethodDevice, Kind: models.KindOther, Values: map[string]float64{"heart_pulse_bpm": 60}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.UpsertSeries(ctx, u.ID, []models.Series{{MeasuredAt: at, Source: src, Kind: models.SeriesECG, ExternalID: "1"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateDexaScan(ctx, &models.DexaScan{UserID: u.ID, MeasuredAt: at, WeightKg: &w}); err != nil {
		t.Fatal(err)
	}
	before, err := s.BodyVersion(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBodyDataFromSource(ctx, u.ID, models.SourceReview); err != nil {
		t.Fatal(err)
	}
	rs, _ := s.ListScaleReadings(ctx, u.ID)
	ms, _ := s.ListMeasurements(ctx, u.ID)
	ids, _ := s.SeriesExternalIDs(ctx, u.ID, models.SourceReview, models.SeriesECG)
	kept, _ := s.SeriesExternalIDs(ctx, u.ID, "script", models.SeriesECG)
	scans, _ := s.ListDexaScans(ctx, u.ID)
	after, _ := s.BodyVersion(ctx, u.ID)
	if len(rs) != 1 || rs[0].Source != "script" || len(ms) != 1 || ms[0].Source != "script" || len(ids) != 0 || len(kept) != 1 || len(scans) != 1 || after <= before {
		t.Fatal(rs, ms, ids, kept, scans, before, after)
	}
}

func TestReviewStoreMethodsReportADatabaseFailure(t *testing.T) {
	seed := func(t *testing.T, s *Store) int64 {
		t.Helper()
		if _, err := s.CreateUser(context.Background(), "root"); err != nil {
			t.Fatal(err)
		}
		u, err := s.CreateUser(context.Background(), "apple")
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	failEveryStatement(t, nil, seed, func(ctx context.Context, s *Store, id int64) error { return s.SetUserReview(ctx, id, true) })
	failEveryStatement(t, nil, seed, func(ctx context.Context, s *Store, id int64) error {
		err := s.SetUserReview(ctx, 1, true) // the administrator: refused after looking
		if errors.Is(err, store.ErrInvalid) {
			return nil
		}
		return err
	})
	failEveryStatement(t, nil, seed, func(ctx context.Context, s *Store, id int64) error {
		return s.DeleteBodyDataFromSource(ctx, id, models.SourceReview)
	})
}
