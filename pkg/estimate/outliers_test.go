package estimate

import (
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// week is seven days of 80 kg, 20 % fat readings at 07:00 in January, with the day's changes applied.
func week(change func(day int, r *models.ScaleReading)) []models.ScaleReading {
	var rs []models.ScaleReading
	for i := 1; i <= 7; i++ {
		r := models.ScaleReading{MeasuredAt: d(1, i).Add(7 * time.Hour), WeightKg: f(80), FatRatioPct: f(20)}
		if change != nil {
			change(i, &r)
		}
		rs = append(rs, r)
	}
	return rs
}

func weightOn(t *testing.T, rs []models.ScaleReading, o Options, day int) float64 {
	t.Helper()
	return find(t, Compute(nil, rs, o), d(1, day)).Values["weight_kg"].V
}

func TestAGuestOnTheScaleIsLeftOut(t *testing.T) {
	rs := week(func(i int, r *models.ScaleReading) {
		if i == 4 {
			r.WeightKg = f(40) // a child steps on the scale
		}
	})
	if got := weightOn(t, rs, Options{}, 4); !near(got, 80) { // filled from the days around it
		t.Errorf("weight of the day with the guest: %v, want 80", got)
	}
	if got := weightOn(t, rs, Options{KeepOutliers: true}, 4); !near(got, (6*80+40)/7.0) {
		t.Errorf("with outliers kept the guest is part of the series: %v", got)
	}
}

func TestAFatShareFarFromTheNeighboursIsLeftOut(t *testing.T) {
	rs := week(func(i int, r *models.ScaleReading) {
		if i == 3 {
			r.FatRatioPct = f(45) // someone else's body composition at the same weight
		}
	})
	got := find(t, Compute(nil, rs, Options{}), d(1, 3)).Values["fat_ratio_pct"].V
	if !near(got, 20) {
		t.Errorf("body fat %% of the day: %v, want 20", got)
	}
}

func TestARealChangeAndAFewReadingsAreKept(t *testing.T) {
	// 2 kg more on the last day is below the floor.
	rs := week(func(i int, r *models.ScaleReading) {
		if i == 7 {
			r.WeightKg = f(82)
		}
	})
	if got := weightOn(t, rs, Options{}, 7); !near(got, 80.5) { // the mean of days 4 to 7, with the 82 kg in it
		t.Errorf("a 2 kg change is kept: %v", got)
	}
	// Three readings: too few neighbours to judge any of them.
	few := week(nil)[:3]
	few[1].WeightKg = f(40)
	if got := weightOn(t, few, Options{}, 2); !near(got, (80+40+80)/3.0) {
		t.Errorf("with too few neighbours the reading stays: %v", got)
	}
}

func TestOutlierDetectionHandlesGroupsAndMissingValues(t *testing.T) {
	rs := week(nil)
	rs = append(rs, models.ScaleReading{MeasuredAt: d(1, 4).Add(8 * time.Hour), FatRatioPct: f(20)})                 // no weight
	rs = append(rs, models.ScaleReading{MeasuredAt: d(1, 4).Add(9 * time.Hour), WeightKg: f(40), AthleteMode: true}) // alone in its group
	if got := dropOutliers(rs); len(got) != len(rs) {
		t.Errorf("readings kept: %d of %d", len(got), len(rs))
	}
	if got := dropOutliers(nil); len(got) != 0 {
		t.Errorf("nothing in, %d out", len(got))
	}
}
