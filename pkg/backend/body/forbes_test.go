package bodybackend

import (
	"context"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestTheEstimatesAlwaysUseTheForbesPrior(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	alice := r.sub(0)
	var rs []models.ScaleReading
	for i := 0; i < 120; i++ { // 6 kg lost over four months, the scale's fat-free share falling with it
		w := 84 - 0.05*float64(i)
		rs = append(rs, models.ScaleReading{MeasuredAt: day(i).Add(time.Hour), WeightKg: fl(w), FatFreeMassKg: fl(w * (0.8 - 0.0002*float64(i)))})
	}
	if _, err := r.client.UpsertReadings(ctx, alice, rs); err != nil {
		t.Fatal(err)
	}
	got, err := r.client.Estimates(ctx, alice, "")
	if err != nil {
		t.Fatal(err)
	}
	if s := got.Result.Smoother; s == nil || s.ForbesStrength == nil {
		t.Fatalf("the smoother did not report the strength of the prior: %+v", s)
	}
}
