package sqlstore

import (
	"context"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// An imported reading follows its fat method, whatever the column holds, unless a person gave the
// athlete mode; a later delivery of the same reading keeps that.
func TestTheAthleteModeFollowsTheFatMethodUnlessAPersonGaveIt(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	four, three := 4, 3
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	mk := func(ext string, fm int, athlete, set bool) models.ScaleReading {
		return models.ScaleReading{MeasuredAt: at, Source: "withings", ExternalID: &ext, Meta: &models.ValueMeta{FM: &fm}, AthleteMode: athlete, AthleteSet: set}
	}
	check := func(what string, want map[string]bool) {
		t.Helper()
		rs, err := s.ListScaleReadings(ctx, 1)
		if err != nil || len(rs) != len(want) {
			t.Fatal(what, rs, err)
		}
		for _, r := range rs {
			if r.AthleteMode != want[*r.ExternalID] {
				t.Errorf("%s, %s: athlete %v", what, *r.ExternalID, r.AthleteMode)
			}
		}
	}
	if _, err := s.UpsertScaleReadings(ctx, 1, []models.ScaleReading{mk("a", four, false, false), mk("b", four, false, true), mk("c", three, true, false)}); err != nil {
		t.Fatal(err)
	}
	check("imported", map[string]bool{"a": true, "b": false, "c": false})
	// The same readings again, as an import delivers them; "a" changed its method.
	if _, err := s.UpsertScaleReadings(ctx, 1, []models.ScaleReading{mk("a", three, false, false), mk("b", four, true, false), mk("c", four, false, false)}); err != nil {
		t.Fatal(err)
	}
	check("imported again", map[string]bool{"a": false, "b": false, "c": true})
	rs, _ := s.ListScaleReadings(ctx, 1)
	for _, r := range rs {
		if r.AthleteSet != (*r.ExternalID == "b") {
			t.Errorf("%s: set %v", *r.ExternalID, r.AthleteSet)
		}
	}
}
