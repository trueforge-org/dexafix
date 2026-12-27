package bodybackend

import (
	"context"
	"errors"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// Only the made-up data of a review user goes: its source, and the scans marked as made up.
func TestDeleteReviewDataRemovesOnlyMadeUpData(t *testing.T) {
	r, _ := newFaultRig(t)
	ctx, id, w := context.Background(), r.users[0].ID, 80.0
	st := r.st.(*sqlstore.Store)
	for _, src := range []string{models.SourceReview, models.SourceManual} {
		if _, err := st.UpsertScaleReadings(ctx, id, []models.ScaleReading{{MeasuredAt: day(1), Source: src, WeightKg: &w}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, facility := range []string{models.ReviewScanFacility, "a clinic"} {
		if err := st.CreateDexaScan(ctx, &models.DexaScan{UserID: id, MeasuredAt: day(1), WeightKg: &w, Facility: facility}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.client.DeleteReviewData(ctx, id); err != nil {
		t.Fatal(err)
	}
	rs, _ := st.ListScaleReadings(ctx, id)
	scans, _ := st.ListDexaScans(ctx, id)
	if len(rs) != 1 || rs[0].Source != models.SourceManual || len(scans) != 1 || scans[0].Facility != "a clinic" {
		t.Fatal(rs, scans)
	}
}

func TestDeleteReviewDataReportsFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		method string
		err    error
		ok     bool
	}{
		"removing the source":     {"DeleteBodyDataFromSource", errors.New("boom"), false},
		"listing the scans":       {"ListDexaScans", errors.New("boom"), false},
		"removing a scan":         {"DeleteDexaScan", errors.New("boom"), false},
		"a scan that was removed": {"DeleteDexaScan", store.ErrNotFound, true},
	} {
		t.Run(name, func(t *testing.T) {
			r, fs := newFaultRig(t)
			ctx, id := context.Background(), r.users[0].ID
			st := r.st.(*sqlstore.Store)
			if err := st.CreateDexaScan(ctx, &models.DexaScan{UserID: id, MeasuredAt: day(1), Facility: models.ReviewScanFacility}); err != nil {
				t.Fatal(err)
			}
			fs.failWith(tc.method, tc.err)
			err := r.client.DeleteReviewData(ctx, id)
			if (err == nil) != tc.ok {
				t.Fatal(err)
			}
		})
	}
	// Only the admin scope may.
	r, _ := newFaultRig(t)
	if a := r.send(t, "DELETE", "/review-data", bodyapi.ScopeWrite, false, ""); a.status != 403 {
		t.Fatal(a.status)
	}
}
