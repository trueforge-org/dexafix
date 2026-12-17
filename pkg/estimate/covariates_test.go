package estimate

import (
	"math"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// eveningWorld is 90 days of an 80 kg body with 64 kg fat-free mass, read at 07:00 and at 19:00; the
// evening reading says eveningDrop less of the share (a meal and the day's water).
func eveningWorld(eveningDrop float64) []models.ScaleReading {
	var rs []models.ScaleReading
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 90; i++ {
		for _, h := range []int{7, 19} {
			share := 0.8
			if h == 19 {
				share -= eveningDrop
			}
			rs = append(rs, models.ScaleReading{
				MeasuredAt: start.AddDate(0, 0, i).Add(time.Duration(h) * time.Hour),
				WeightKg:   f(80), FatFreeMassKg: f(80 * share),
			})
		}
	}
	return rs
}

func ffmAt(rs []models.ScaleReading, i int) float64 { return *rs[i].FatFreeMassKg }

func TestCovariatesMoveEveningReadingsToTheMorningConditions(t *testing.T) {
	rs := eveningWorld(0.02)
	got := adjustForCovariates(rs, nil, nil)
	for _, i := range []int{20, 21, 100, 101} { // 07:00, 19:00, 07:00, 19:00
		if math.Abs(ffmAt(got, i)-64) > 0.6 {
			t.Errorf("reading %d: fat-free mass %.2f, want about 64", i, ffmAt(got, i))
		}
	}
	if !near(ffmAt(rs, 21), 80*0.78) {
		t.Error("the input was changed")
	}
}

func TestCovariatesLeaveAGroupWithTooFewReadingsAlone(t *testing.T) {
	rs := eveningWorld(0.02)[:CovariateMinReadings-1]
	got := adjustForCovariates(rs, nil, nil)
	if &got[0] != &rs[0] {
		t.Error("readings of a group below the minimum were copied")
	}
	// readings too far apart to have neighbours cannot be fitted either
	var sparse []models.ScaleReading
	for i := 0; i < CovariateMinReadings; i++ {
		sparse = append(sparse, models.ScaleReading{MeasuredAt: d(1, 1).AddDate(0, 0, 10*i).Add(7 * time.Hour), WeightKg: f(80), FatFreeMassKg: f(64)})
	}
	got = adjustForCovariates(sparse, nil, nil)
	for i := range got {
		if ffmAt(got, i) != 64 {
			t.Fatalf("sparse reading %d changed to %v", i, ffmAt(got, i))
		}
	}
}

func TestCovariatesSkipReadingsWithoutAWeightOrFatFreeMass(t *testing.T) {
	rs := eveningWorld(0.02)
	rs = append(rs, models.ScaleReading{MeasuredAt: d(1, 1).Add(9 * time.Hour), HydrationKg: f(40)}, models.ScaleReading{MeasuredAt: d(1, 1).Add(10 * time.Hour), WeightKg: f(80)})
	got := adjustForCovariates(rs, nil, nil)
	n := len(got)
	if got[n-2].FatFreeMassKg != nil || got[n-1].FatFreeMassKg != nil {
		t.Error("a reading without what the fit needs was given a fat-free mass")
	}
	if math.Abs(ffmAt(got, 21)-64) > 0.6 {
		t.Errorf("the others are not corrected: %.2f", ffmAt(got, 21))
	}
}

func TestCovariatesChangeNothingWhenThereIsNothingToExplain(t *testing.T) {
	got := adjustForCovariates(eveningWorld(0), nil, nil)
	for i := range got {
		if math.Abs(ffmAt(got, i)-64) > 1e-9 {
			t.Fatalf("reading %d: %v, want 64", i, ffmAt(got, i))
		}
	}
}

func TestCovariatesAreNotSteeredByOneWildReading(t *testing.T) {
	clean := adjustForCovariates(eveningWorld(0.02), nil, nil)
	rs := eveningWorld(0.02)
	rs[50].FatFreeMassKg = f(80 * 0.2) // a reading of something else on the scale
	got := adjustForCovariates(rs, nil, nil)
	for _, i := range []int{20, 21, 100, 101, 150} {
		if math.Abs(ffmAt(got, i)-ffmAt(clean, i)) > 0.3 {
			t.Errorf("reading %d moved from %.2f to %.2f by one wild reading", i, ffmAt(clean, i), ffmAt(got, i))
		}
	}
}

func TestCovariatesUseTheWaterWhenItIsThere(t *testing.T) {
	// The share follows the hydration fraction: 0.8 + 2 × (fraction − 0.55); the fraction wanders.
	var rs []models.ScaleReading
	water := map[int64]float64{}
	spread := func(rs []models.ScaleReading) float64 {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, r := range rs {
			lo, hi = math.Min(lo, *r.FatFreeMassKg), math.Max(hi, *r.FatFreeMassKg)
		}
		return hi - lo
	}
	for i := 0; i < 120; i++ {
		frac := 0.55 + 0.02*math.Sin(float64(i)*1.7)
		at := d(1, 1).AddDate(0, 0, i/2).Add(time.Duration(7+12*(i%2)) * time.Hour)
		rs = append(rs, models.ScaleReading{MeasuredAt: at, WeightKg: f(80), HydrationKg: f(80 * frac), FatFreeMassKg: f(80 * (0.8 + 2*(frac-0.55)))})
		water[at.Unix()] = 80 * frac * (0.4 + 0.05*math.Cos(float64(i)))
	}
	got := adjustForCovariates(rs, water, nil)
	if before, after := spread(rs), spread(got); after > before/2 {
		t.Errorf("the spread of the fat-free mass went from %.2f to %.2f kg, want less than half", before, after)
	}
}

func TestCovariatesNeedAMorningToRefer(t *testing.T) {
	var rs []models.ScaleReading
	for i := 0; i < 80; i++ { // all readings in the night, with a weekend effect
		share := 0.8
		if at := d(1, 1).AddDate(0, 0, i); at.Weekday() == time.Saturday || at.Weekday() == time.Sunday {
			share = 0.79
		}
		rs = append(rs, models.ScaleReading{MeasuredAt: d(1, 1).AddDate(0, 0, i).Add(2 * time.Hour), WeightKg: f(80), FatFreeMassKg: f(80 * share)})
	}
	got := adjustForCovariates(rs, nil, time.UTC)
	for i := range got {
		if math.Abs(ffmAt(got, i)-64) > 0.3 {
			t.Fatalf("reading %d: %.2f, want about 64", i, ffmAt(got, i))
		}
	}
}

func TestComputeAppliesTheCovariatesUnlessLeftOut(t *testing.T) {
	rs := eveningWorld(0.02)
	// a last day with an evening reading only
	rs = append(rs, models.ScaleReading{MeasuredAt: d(1, 1).AddDate(0, 0, 91).Add(19 * time.Hour), WeightKg: f(80), FatFreeMassKg: f(80 * 0.78)})
	last := d(1, 1).AddDate(0, 0, 91)
	plain := find(t, Compute(nil, rs, Options{noCovariates: true}), last).Values["fat_free_mass_kg"].V
	adjusted := find(t, Compute(nil, rs, Options{}), last).Values["fat_free_mass_kg"].V
	// the day's 7-day window holds three mornings (64 kg) and this evening: 63.6 kg without the
	// covariates, and 64 kg with the evening moved to the morning's conditions
	if plain > 63.7 || adjusted < 63.9 {
		t.Errorf("fat-free mass of an evening-only day: %.2f without, %.2f with the covariates; want below 63.7 and above 63.9", plain, adjusted)
	}
}

func TestWaterByTimeKeepsOnlyExtracellularWater(t *testing.T) {
	at := d(1, 1).Add(7 * time.Hour)
	got := waterByTime([]models.Measurement{
		{MeasuredAt: at, Values: map[string]float64{"extracellular_water_kg": 20, "hydration_kg": 45}},
		{MeasuredAt: at.Add(time.Hour), Values: map[string]float64{"hydration_kg": 45}},
	})
	if len(got) != 1 || got[at.Unix()] != 20 {
		t.Errorf("water: %v", got)
	}
}
