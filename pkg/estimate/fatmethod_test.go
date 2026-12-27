package estimate

import (
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestReadingsWithFivePointsAddedAreAGroupOfTheirOwn(t *testing.T) {
	five := 5
	r := models.ScaleReading{Source: "withings", Method: models.MethodScale, Meta: &models.ValueMeta{FM: &five}}
	plain, plus := group{method: models.MethodScale}, groupOf(r)
	if plus != (group{method: models.MethodScale, plus5: true}) {
		t.Fatalf("%+v", plus)
	}
	athlete := group{method: models.MethodScale, athlete: true}
	if !plain.before(plus) || plus.before(plain) || !plus.before(athlete) || athlete.before(plus) {
		t.Error("normal before athlete, standard before plus 5")
	}
	rk := newRanker(Options{})
	if !rk.better(plain, plus) || rk.better(plus, plain) {
		t.Error("the standard group is preferred")
	}

	d := func(n int) time.Time { return time.Date(2026, 1, n, 8, 0, 0, 0, time.UTC) }
	w, fat := 80.0, 20.0
	var rs []models.ScaleReading
	for n := 1; n <= 10; n++ {
		x := models.ScaleReading{MeasuredAt: d(n), Source: "withings", Method: models.MethodScale, WeightKg: &w, FatRatioPct: &fat}
		if n > 5 {
			x.Meta = r.Meta
		}
		rs = append(rs, x)
	}
	ffm, weight := 62.0, 80.0
	res := Compute([]models.DexaScan{{MeasuredAt: d(3), FatFreeMassKg: &ffm, WeightKg: &weight}, {MeasuredAt: d(8), FatFreeMassKg: &ffm, WeightKg: &weight}},
		rs, Options{Location: time.UTC, Today: d(10)})
	if len(res.Calibrations) != 2 || res.Calibrations[0].FatPlus5 || !res.Calibrations[1].FatPlus5 {
		t.Fatalf("%+v", res.Calibrations)
	}
	if res.Smoother == nil || len(res.Smoother.Groups) != 2 || res.Smoother.Groups[0].FatPlus5 || !res.Smoother.Groups[1].FatPlus5 {
		t.Fatalf("%+v", res.Smoother)
	}
}

// Each fat method has formulas of its own: the model never fits two together.
func TestTheWithingsModelFitsEachFatMethodApart(t *testing.T) {
	intp := func(n int) *int { return &n }
	var pts []WithingsPoint
	add := func(month time.Month, n int, fm *int, slope float64) {
		for i := range n {
			tbw := 40 + float64(i%7)
			pts = append(pts, WithingsPoint{At: time.Date(2026, month, i+1, 8, 0, 0, 0, time.UTC), Device: "Body+", Algo: "0.0.0.3", FM: fm,
				WeightKg: 80, TBWKg: tbw, FFMKg: slope * tbw, FMKg: 80 - slope*tbw})
		}
	}
	add(1, 20, intp(3), 1.37)
	add(2, 8, intp(131), 1.37)
	add(3, 12, intp(4), 1.45)
	add(4, 6, intp(5), 1.30)
	add(5, 2, nil, 1.37)
	got := FitWithingsModel(pts)
	if got.Overall == nil || got.Overall.N != 30 || got.Overall.ResidualSD > 1e-6 {
		t.Fatalf("overall: %+v", got.Overall)
	}
	if len(got.Modes) != 2 || got.Modes[0].Mode != "athlete" || got.Modes[0].Readings != 12 || got.Modes[1].Mode != "standard_plus_5" ||
		got.Modes[0].Fit == nil || got.Modes[0].Fit.ResidualSD > 1e-6 {
		t.Fatalf("modes: %+v", got.Modes)
	}
	if len(got.Combinations) != 3 {
		t.Fatalf("combinations: %+v", got.Combinations)
	}
	march := got.Months[2]
	if march.Variants[0].Mode != "athlete" || march.Fit == nil || march.Fit.ResidualSD > 1e-6 {
		t.Fatalf("march: %+v", march)
	}
	found := false
	for _, b := range got.Boundaries {
		for _, e := range b.Evidence {
			found = found || b.Month == "2026-03" && e == "fat method standard → athlete"
		}
	}
	if !found {
		t.Fatalf("boundaries: %+v", got.Boundaries)
	}
	if parts := splitByMode(nil); len(parts) != 1 || parts[0] != nil {
		t.Fatalf("no points: %+v", parts)
	}
}
