package estimate

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func f(v float64) *float64 { return &v }

func d(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }

func scaleW(t time.Time, w float64) models.ScaleReading {
	return models.ScaleReading{MeasuredAt: t.Add(8 * time.Hour), WeightKg: f(w), Method: models.MethodScale}
}

// scaleF is a scale reading of body fat % only: no weight, so no fat-free mass either.
func scaleF(t time.Time, v float64) models.ScaleReading {
	return models.ScaleReading{MeasuredAt: t.Add(8 * time.Hour), FatRatioPct: f(v), Method: models.MethodScale}
}

// scaleM is a scale reading of fat-free mass, the field that DEXA scans calibrate.
func scaleM(t time.Time, v float64) models.ScaleReading {
	return models.ScaleReading{MeasuredAt: t.Add(8 * time.Hour), FatFreeMassKg: f(v), Method: models.MethodScale}
}

func TestWeightIsNotCorrected(t *testing.T) {
	rs := []models.ScaleReading{scaleW(d(1, 1), 82), scaleW(d(1, 2), 82)}
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), WeightKg: f(80)}}, rs, Options{})
	if len(r.Calibrations) != 0 {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	if got := find(t, r, d(1, 1)).Values["weight_kg"]; got.Origin != OriginDexa || !near(got.V, 80) {
		t.Errorf("DEXA day: %+v", got)
	}
	if got := find(t, r, d(1, 2)).Values["weight_kg"]; got.Corrected || !near(got.V, 82) {
		t.Errorf("next day: %+v", got)
	}
}

func find(t *testing.T, r Result, date time.Time) DayEstimate {
	t.Helper()
	for _, e := range r.Days {
		if e.Date.Equal(date) {
			return e
		}
	}
	t.Fatalf("no estimate for %v", date)
	return DayEstimate{}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestTheMorningReadingOfADayIsUsedNotTheAverage(t *testing.T) {
	rs := []models.ScaleReading{
		{MeasuredAt: d(1, 5).Add(20 * time.Hour), WeightKg: f(82)},
		{MeasuredAt: d(1, 5).Add(7 * time.Hour), WeightKg: f(80), FatRatioPct: f(20)},
		{MeasuredAt: d(1, 5).Add(2 * time.Hour), WeightKg: f(79.5)}, // before 04:00: not the morning's
	}
	r := Compute(nil, rs, Options{})
	if len(r.Days) != 1 {
		t.Fatalf("days: %d", len(r.Days))
	}
	v := r.Days[0].Values
	if !near(v["weight_kg"].V, 80) || v["weight_kg"].Origin != OriginMeasured {
		t.Fatalf("%+v", v)
	}
	// the morning reading has a fat-free mass (80 kg at 20 %); fat mass and body fat % follow from it
	if !near(v["fat_free_mass_kg"].V, 64) || !near(v["fat_mass_kg"].V, 16) || !near(v["fat_ratio_pct"].V, 20) {
		t.Fatalf("%+v", v)
	}
	if v["weight_kg"].Method != models.MethodScale || v["weight_kg"].Raw == nil || !near(*v["weight_kg"].Raw, 80) {
		t.Fatalf("%+v", v["weight_kg"])
	}
	if _, ok := v["hydration_kg"]; ok {
		t.Fatal("unexpected field")
	}
}

func TestInputsAreNotModified(t *testing.T) {
	rs := []models.ScaleReading{scaleW(d(1, 1), 80), scaleW(d(1, 4), 83)}
	scans := []models.DexaScan{{ID: 1, MeasuredAt: d(1, 2), WeightKg: f(78)}}
	rsCopy := append([]models.ScaleReading(nil), rs...)
	scansCopy := append([]models.DexaScan(nil), scans...)
	Compute(scans, rs, Options{Today: d(1, 10)})
	if !reflect.DeepEqual(rs, rsCopy) || !reflect.DeepEqual(scans, scansCopy) {
		t.Fatal("inputs were modified")
	}
}

func TestMostAccurateMethodWinsPerField(t *testing.T) {
	rs := []models.ScaleReading{
		{MeasuredAt: d(1, 1).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(82), FatRatioPct: f(20)},
		{MeasuredAt: d(1, 1).Add(9 * time.Hour), Method: models.MethodCaliper, FatRatioPct: f(15)},
	}
	v := find(t, Compute(nil, rs, Options{}), d(1, 1)).Values
	if got := v["fat_ratio_pct"]; !near(got.V, 15) || got.Method != models.MethodCaliper {
		t.Errorf("fat: %+v", got)
	}
	// caliper has no weight, so the scale still provides it
	if got := v["weight_kg"]; !near(got.V, 82) || got.Method != models.MethodScale {
		t.Errorf("weight: %+v", got)
	}
}

func TestCustomRanking(t *testing.T) {
	rs := []models.ScaleReading{
		{MeasuredAt: d(1, 1).Add(8 * time.Hour), Method: models.MethodScale, FatRatioPct: f(20)},
		{MeasuredAt: d(1, 1).Add(9 * time.Hour), Method: models.MethodVisualAI, FatRatioPct: f(18)},
	}
	got := find(t, Compute(nil, rs, Options{Ranking: []string{models.MethodVisualAI}}), d(1, 1)).Values["fat_ratio_pct"]
	if !near(got.V, 18) || got.Method != models.MethodVisualAI {
		t.Fatalf("%+v", got)
	}
}

func TestSameMethodTieFollowsAthleteDefault(t *testing.T) {
	rs := []models.ScaleReading{
		{MeasuredAt: d(1, 1).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(80)},
		{MeasuredAt: d(1, 1).Add(9 * time.Hour), Method: models.MethodScale, AthleteMode: true, WeightKg: f(82)},
	}
	if got := find(t, Compute(nil, rs, Options{AthleteDefault: true}), d(1, 1)).Values["weight_kg"]; !near(got.V, 82) || !got.AthleteMode {
		t.Errorf("athlete default: %+v", got)
	}
	if got := find(t, Compute(nil, rs, Options{}), d(1, 1)).Values["weight_kg"]; !near(got.V, 80) || got.AthleteMode {
		t.Errorf("normal default: %+v", got)
	}
}

func TestFillsGapsAndHoldsLastValueUntilToday(t *testing.T) {
	rs := []models.ScaleReading{scaleW(d(1, 1), 80), scaleW(d(1, 5), 84)}
	r := Compute(nil, rs, Options{Today: d(1, 8)})
	if len(r.Days) != 8 {
		t.Fatalf("days: %d", len(r.Days))
	}
	for _, c := range []struct {
		day int
		org Origin
	}{
		{1, OriginMeasured}, {2, OriginInterpolated}, {3, OriginInterpolated}, {4, OriginInterpolated},
		{5, OriginMeasured}, {6, OriginHeld}, {7, OriginHeld}, {8, OriginHeld},
	} {
		got := find(t, r, d(1, c.day)).Values["weight_kg"]
		if got.Origin != c.org {
			t.Errorf("day %d: origin %s want %s", c.day, got.Origin, c.org)
		}
		if (c.org == OriginMeasured) != (got.Raw != nil) {
			t.Errorf("day %d: raw %v", c.day, got.Raw)
		}
	}
	if got := find(t, r, d(1, 8)).Values["weight_kg"]; !near(got.V, 84) {
		t.Errorf("held value: %+v", got)
	}
}

func TestAverageUsesOnlyRealReadings(t *testing.T) {
	// days 4..6 are interpolated towards 100 and must not pull the window of day 3 upwards
	rs := []models.ScaleReading{scaleW(d(1, 1), 80), scaleW(d(1, 2), 82), scaleW(d(1, 3), 84), scaleW(d(1, 20), 100)}
	if got := find(t, Compute(nil, rs, Options{}), d(1, 3)).Values["weight_kg"]; !near(got.V, 82) {
		t.Fatalf("%+v", got)
	}
}

func TestTooFewReadingsKeepTheReading(t *testing.T) {
	rs := []models.ScaleReading{scaleW(d(1, 1), 80), scaleW(d(1, 3), 90), scaleW(d(1, 20), 70)}
	r := Compute(nil, rs, Options{})
	if got := find(t, r, d(1, 3)).Values["weight_kg"]; !near(got.V, 90) {
		t.Fatalf("two readings in the window must not be averaged: %+v", got)
	}
	if got := find(t, r, d(1, 2)).Values["weight_kg"]; !near(got.V, 85) || got.Origin != OriginInterpolated {
		t.Fatalf("%+v", got)
	}
}

func TestInterpolatesBetweenAverages(t *testing.T) {
	var rs []models.ScaleReading
	for _, i := range []int{1, 2, 3} {
		rs = append(rs, scaleW(d(1, i), 80))
	}
	for _, i := range []int{15, 16, 17} {
		rs = append(rs, scaleW(d(1, i), 90))
	}
	r := Compute(nil, rs, Options{})
	// days without a reading are a straight line between day 3 (80) and day 15 (90)
	for _, c := range []struct {
		day  int
		want float64
	}{{4, 80 + 10.0/12}, {9, 85}, {14, 90 - 10.0/12}} {
		if got := find(t, r, d(1, c.day)).Values["weight_kg"]; !near(got.V, c.want) || got.Origin != OriginInterpolated {
			t.Errorf("day %d: got %+v want %v", c.day, got, c.want)
		}
	}
}

func TestGapDaysAreAStraightLineBetweenMeasuredDays(t *testing.T) {
	rs := []models.ScaleReading{
		scaleW(d(12, 10), 76.06), scaleW(d(12, 11), 75.96), scaleW(d(12, 14), 75.80), scaleW(d(12, 15), 76.03),
	}
	r := Compute(nil, rs, Options{Today: d(12, 15)})
	for _, c := range []struct {
		day  int
		want float64
		org  Origin
	}{
		{11, 75.94, OriginMeasured}, {12, 75.94 - 0.01/3, OriginInterpolated},
		{13, 75.94 - 0.02/3, OriginInterpolated}, {14, 75.93, OriginMeasured},
	} {
		if got := find(t, r, d(12, c.day)).Values["weight_kg"]; !near(got.V, c.want) || got.Origin != c.org {
			t.Errorf("day %d: got %+v want %v %s", c.day, got, c.want, c.org)
		}
	}
}

func TestDaysAfterTheLastReadingHoldThatDaysValue(t *testing.T) {
	var rs []models.ScaleReading
	for i, w := range []float64{80, 81, 82, 83} {
		rs = append(rs, scaleW(d(1, i+1), w))
	}
	r := Compute(nil, rs, Options{Today: d(1, 6)})
	last := find(t, r, d(1, 4)).Values["weight_kg"]
	for _, day := range []int{5, 6} {
		if got := find(t, r, d(1, day)).Values["weight_kg"]; !near(got.V, last.V) || got.Origin != OriginHeld {
			t.Errorf("day %d: got %+v want %v", day, got, last.V)
		}
	}
}

func TestHoldsTheLastAverage(t *testing.T) {
	rs := []models.ScaleReading{scaleW(d(1, 1), 80), scaleW(d(1, 2), 81), scaleW(d(1, 3), 82)}
	got := find(t, Compute(nil, rs, Options{Today: d(1, 10)}), d(1, 10)).Values["weight_kg"]
	if !near(got.V, 81) || got.Origin != OriginHeld {
		t.Fatalf("%+v", got)
	}
}

func TestSparseReadingsInterpolateLinearly(t *testing.T) {
	var rs []models.ScaleReading
	for i := 1; i <= 21; i += 4 {
		rs = append(rs, scaleW(d(1, i), 70+float64(i-1)/4))
	}
	r := Compute(nil, rs, Options{})
	for i := 5; i <= 17; i++ {
		got := find(t, r, d(1, i)).Values["weight_kg"].V
		if want := 70 + float64(i-1)/4; !near(got, want) {
			t.Errorf("day %d: got %v want %v", i, got, want)
		}
	}
}

func TestPeaksAreSmoothedNotCapped(t *testing.T) {
	var rs []models.ScaleReading
	for i := 1; i <= 7; i++ {
		w := 80.0
		if i == 4 {
			w = 90 // a +10 kg spike would have been clamped to +1 kg before
		}
		rs = append(rs, scaleW(d(1, i), w))
	}
	got := find(t, Compute(nil, rs, Options{KeepOutliers: true}), d(1, 4)).Values["weight_kg"]
	if !near(got.V, 570.0/7) {
		t.Fatalf("centred 7-day mean: %+v", got)
	}
	if got.Raw == nil || !near(*got.Raw, 90) {
		t.Fatalf("raw reading must stay visible: %+v", got.Raw)
	}
}

func TestBlendBetweenCalibrations(t *testing.T) {
	scans := []models.DexaScan{
		{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(76)},  // series 80 -> factor 0.95
		{ID: 2, MeasuredAt: d(1, 11), FatFreeMassKg: f(84)}, // series 80 -> factor 1.05
	}
	var rs []models.ScaleReading
	for t0 := time.Date(2025, 12, 28, 0, 0, 0, 0, time.UTC); !t0.After(d(1, 16)); t0 = t0.Add(24 * time.Hour) {
		rs = append(rs, scaleM(t0, 80))
	}
	r := Compute(scans, rs, Options{})
	if len(r.Calibrations) != 2 || !near(r.Calibrations[0].Factors[ffmKey], 0.95) || !near(r.Calibrations[1].Factors[ffmKey], 1.05) {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	// every day's reading is corrected with that day's blended factor first, and only then are the
	// 7 days around a day averaged: so the value is the mean of the corrected days, not 80 times
	// the factor of the day itself
	factor := func(day time.Time) float64 {
		switch {
		case !day.After(d(1, 1)):
			return 0.95
		case !day.Before(d(1, 11)):
			return 1.05
		}
		w := weight(float64(day.Sub(d(1, 1))) / float64(d(1, 11).Sub(d(1, 1))))
		return (1-w)*0.95 + w*1.05
	}
	for _, c := range []struct {
		date time.Time
		want float64
	}{
		{time.Date(2025, 12, 28, 0, 0, 0, 0, time.UTC), 80 * 0.95}, // before the first calibration: its factor
		{d(1, 3), 0},
		{d(1, 6), 0},
		{d(1, 9), 0},
		{d(1, 16), 80 * 1.05}, // after the last calibration
	} {
		want := c.want
		if want == 0 {
			sum := 0.0
			for k := -WindowDays; k <= WindowDays; k++ {
				sum += 80 * factor(c.date.AddDate(0, 0, k))
			}
			want = sum / (2*WindowDays + 1)
		}
		got := find(t, r, c.date).Values[ffmKey]
		if !near(got.V, want) || !got.Corrected {
			t.Errorf("%v: got %+v want %v corrected", c.date, got, want)
		}
	}
	// the blend itself: halfway between the scans the factor is the plain average of the two
	if !near(factor(d(1, 6)), 1.0) {
		t.Errorf("midpoint factor %v", factor(d(1, 6)))
	}
	for _, c := range []struct {
		date time.Time
		want float64
	}{{d(1, 1), 76}, {d(1, 11), 84}} {
		if got := find(t, r, c.date).Values[ffmKey]; got.Origin != OriginDexa || !near(got.V, c.want) {
			t.Errorf("%v: %+v", c.date, got)
		}
	}
	// smoothstep: 25% into the gap is closer to the first factor than a linear blend would be
	if !(weight(0.25) < 0.25 && weight(0.75) > 0.75 && near(weight(0.5), 0.5)) {
		t.Fatal("weight curve is not smoothstep")
	}
}

func TestAthleteAndNormalReadingsAreCalibratedSeparately(t *testing.T) {
	var rs []models.ScaleReading
	for i := 1; i <= 9; i++ { // normal mode period
		rs = append(rs, scaleM(d(1, i), 80))
	}
	for i := 12; i <= 20; i++ { // athlete mode period
		r := scaleM(d(1, i), 82)
		r.AthleteMode = true
		rs = append(rs, r)
	}
	scans := []models.DexaScan{
		{ID: 1, MeasuredAt: d(1, 4), FatFreeMassKg: f(76)},    // normal group: factor 0.95
		{ID: 2, MeasuredAt: d(1, 16), FatFreeMassKg: f(90.2)}, // athlete group: factor 1.1
	}
	r := Compute(scans, rs, Options{})
	if len(r.Calibrations) != 2 {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	if c := r.Calibrations[0]; c.AthleteMode || !near(c.Factors[ffmKey], 0.95) {
		t.Errorf("normal calibration: %+v", c)
	}
	if c := r.Calibrations[1]; !c.AthleteMode || !near(c.Factors[ffmKey], 1.1) {
		t.Errorf("athlete calibration: %+v", c)
	}
	if got := find(t, r, d(1, 6)).Values[ffmKey]; !near(got.V, 76) || got.AthleteMode {
		t.Errorf("normal day: %+v", got)
	}
	if got := find(t, r, d(1, 18)).Values[ffmKey]; !near(got.V, 90.2) || !got.AthleteMode {
		t.Errorf("athlete day: %+v", got)
	}
}

func TestFactorUsesTheActualReadingNotTheSmoothedSeries(t *testing.T) {
	var rs []models.ScaleReading
	for i := 1; i <= 7; i++ {
		m := 80.0
		if i == 4 {
			m = 90
		}
		rs = append(rs, scaleM(d(1, i), m))
	}
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 4), FatFreeMassKg: f(99)}}, rs, Options{})
	if len(r.Calibrations) != 1 || !near(r.Calibrations[0].Factors[ffmKey], 1.1) {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	// the factor is still applied to the smoothed series: days 2..7 average 490/6
	if got := find(t, r, d(1, 5)).Values[ffmKey]; !got.Corrected || !near(got.V, 490.0/6*1.1) {
		t.Fatalf("%+v", got)
	}
}

func TestNoCalibrationWithoutReadingOnScanDay(t *testing.T) {
	rs := []models.ScaleReading{scaleM(d(1, 1), 80), scaleM(d(1, 3), 80)}
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 2), FatFreeMassKg: f(78)}}, rs, Options{})
	if len(r.Calibrations) != 0 {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	if got := find(t, r, d(1, 3)).Values[ffmKey]; got.Corrected || !near(got.V, 80) {
		t.Fatalf("%+v", got)
	}
}

func TestEveryGroupMeasuredOnScanDayGetsItsOwnFactor(t *testing.T) {
	athlete := func(day time.Time, m float64) models.ScaleReading {
		r := scaleM(day, m)
		r.AthleteMode = true
		return r
	}
	rs := []models.ScaleReading{
		scaleM(d(1, 1), 80), athlete(d(1, 1), 90),
		scaleM(d(1, 11), 80), // the athlete group has no reading on the second scan day
		athlete(d(1, 21), 90),
	}
	scans := []models.DexaScan{
		{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(72)},
		{ID: 2, MeasuredAt: d(1, 11), FatFreeMassKg: f(88)},
	}
	r := Compute(scans, rs, Options{})
	if len(r.Calibrations) != 3 {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	for i, c := range []struct {
		date    time.Time
		athlete bool
		want    float64
	}{{d(1, 1), false, 0.9}, {d(1, 1), true, 0.8}, {d(1, 11), false, 1.1}} {
		got := r.Calibrations[i]
		if !got.Date.Equal(c.date) || got.AthleteMode != c.athlete || !near(got.Factors[ffmKey], c.want) || len(got.Offsets) != 0 {
			t.Errorf("calibration %d: %+v", i, got)
		}
	}
}

func TestDexaBeforeFirstReadingMeansNoCalibration(t *testing.T) {
	scans := []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(80)}}
	r := Compute(scans, []models.ScaleReading{scaleM(d(1, 20), 85)}, Options{})
	if len(r.Calibrations) != 0 {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	if got := find(t, r, d(1, 20)).Values[ffmKey]; got.Corrected || !near(got.V, 85) {
		t.Fatalf("%+v", got)
	}
	if got := find(t, r, d(1, 1)).Values[ffmKey]; got.Origin != OriginDexa {
		t.Fatalf("%+v", got)
	}
}

func TestDexaDayFillsScaleOnlyFields(t *testing.T) {
	scans := []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), WeightKg: f(80)}}
	rs := []models.ScaleReading{{MeasuredAt: d(1, 1).Add(8 * time.Hour), WeightKg: f(82), HydrationKg: f(30)}}
	v := find(t, Compute(scans, rs, Options{}), d(1, 1)).Values
	if v["weight_kg"].Origin != OriginDexa || !near(v["weight_kg"].V, 80) {
		t.Fatalf("%+v", v["weight_kg"])
	}
	if v["hydration_kg"].Origin != OriginMeasured || !near(v["hydration_kg"].V, 30) || v["hydration_kg"].Corrected {
		t.Fatalf("%+v", v["hydration_kg"])
	}
}

func bodyComp(day time.Time, weightKg, fatPct float64) models.ScaleReading {
	return models.ScaleReading{
		MeasuredAt: day.Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(weightKg), FatRatioPct: f(fatPct),
		FatMassKg: f(weightKg * fatPct / 100), FatFreeMassKg: f(weightKg * (100 - fatPct) / 100),
	}
}

func TestMassesFollowCorrectedFatFreeMass(t *testing.T) {
	rs := []models.ScaleReading{bodyComp(d(1, 1), 100, 20), bodyComp(d(1, 2), 100, 20)}
	rs[0].BoneMassKg, rs[1].BoneMassKg = f(3), f(3)
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(82), BoneMassKg: f(2.5)}}, rs, Options{})
	// the scale reads 80 kg of fat-free mass where DEXA says 82; bone mass has no factor
	if len(r.Calibrations) != 1 || len(r.Calibrations[0].Factors) != 1 || !near(r.Calibrations[0].Factors[ffmKey], 1.025) {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	next := find(t, r, d(1, 2)).Values
	// only the fat-free mass is marked corrected; the values calculated from it are not
	for _, c := range []struct {
		key  string
		want float64
		corr bool
	}{
		{"fat_free_mass_kg", 82, true}, {"fat_mass_kg", 18, false}, {"fat_ratio_pct", 18, false},
		{"bone_mass_kg", 2.5, false}, {"weight_kg", 100, false},
	} {
		if got := next[c.key]; !near(got.V, c.want) || got.Corrected != c.corr {
			t.Errorf("%s: %+v", c.key, got)
		}
	}
	// the scan only gave the fat-free mass, so on its own day the other two are calculated from it
	scanDay := find(t, r, d(1, 1)).Values
	if got := scanDay["fat_mass_kg"]; !near(got.V, 18) || got.Corrected || got.Origin != OriginMeasured {
		t.Errorf("scan day fat mass: %+v", got)
	}
	if got := scanDay["fat_ratio_pct"]; !near(got.V, 18) || got.Corrected || got.Origin != OriginMeasured {
		t.Errorf("scan day body fat: %+v", got)
	}
}

func TestDexaMassWinsOnItsOwnDay(t *testing.T) {
	rs := []models.ScaleReading{bodyComp(d(1, 1), 100, 20)}
	scans := []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatRatioPct: f(18), FatMassKg: f(17)}}
	v := find(t, Compute(scans, rs, Options{}), d(1, 1)).Values
	if got := v["fat_mass_kg"]; !near(got.V, 17) || got.Origin != OriginDexa || got.Corrected {
		t.Fatalf("%+v", got)
	}
	// the fat-free mass is then the weight minus that fat mass, and the DEXA body fat % is kept
	if got := v["fat_free_mass_kg"]; !near(got.V, 83) || got.Origin != OriginMeasured {
		t.Fatalf("%+v", got)
	}
	if got := v["fat_ratio_pct"]; !near(got.V, 18) || got.Origin != OriginDexa {
		t.Fatalf("%+v", got)
	}
}

func TestMassesAreNotCorrectedWithoutCalibration(t *testing.T) {
	rs := []models.ScaleReading{bodyComp(d(1, 1), 100, 20)}
	if got := find(t, Compute(nil, rs, Options{}), d(1, 1)).Values["fat_mass_kg"]; !near(got.V, 20) || got.Corrected {
		t.Fatalf("%+v", got)
	}
}

func TestScanWithoutFatFreeMassUsesWeightAndFatMass(t *testing.T) {
	rs := []models.ScaleReading{bodyComp(d(1, 1), 100, 20), bodyComp(d(1, 2), 100, 20)}
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), WeightKg: f(100), FatMassKg: f(18)}}, rs, Options{})
	if len(r.Calibrations) != 1 || !near(r.Calibrations[0].Factors[ffmKey], 1.025) {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	if got := find(t, r, d(1, 2)).Values["fat_ratio_pct"]; !near(got.V, 18) {
		t.Fatalf("%+v", got)
	}
}

func TestScanFatFreeMassComesFromTheBestInputItHas(t *testing.T) {
	rs := []models.ScaleReading{scaleM(d(1, 1), 50)}
	for _, c := range []struct {
		name string
		scan models.DexaScan
		want float64 // the factor; 0 for none
	}{
		{"its own fat-free mass", models.DexaScan{FatFreeMassKg: f(60), LeanMassKg: f(1), BoneMassKg: f(1)}, 1.2},
		{"lean mass plus bone mass", models.DexaScan{LeanMassKg: f(57), BoneMassKg: f(3), WeightKg: f(80), FatMassKg: f(1)}, 1.2},
		{"weight minus fat mass", models.DexaScan{WeightKg: f(80), FatMassKg: f(20), FatRatioPct: f(1)}, 1.2},
		{"weight times the lean share", models.DexaScan{WeightKg: f(75), FatRatioPct: f(20)}, 1.2},
		{"lean mass alone is not enough", models.DexaScan{LeanMassKg: f(57)}, 0},
		{"fat mass without weight", models.DexaScan{FatMassKg: f(20)}, 0},
		{"body fat % without weight", models.DexaScan{FatRatioPct: f(20)}, 0},
		{"no fat-free mass above zero", models.DexaScan{FatFreeMassKg: f(0)}, 0},
	} {
		c.scan.ID, c.scan.MeasuredAt = 1, d(1, 1)
		r := Compute([]models.DexaScan{c.scan}, rs, Options{})
		switch {
		case c.want == 0 && len(r.Calibrations) != 0:
			t.Errorf("%s: %+v", c.name, r.Calibrations)
		case c.want != 0 && (len(r.Calibrations) != 1 || !near(r.Calibrations[0].Factors[ffmKey], c.want)):
			t.Errorf("%s: %+v", c.name, r.Calibrations)
		}
	}
}

// The scale's weight is the basis: the factor compares the fat-free share of the weight of the scan
// with the scale's, so a weight difference between the two devices does not end up in the fat mass.
func TestFactorComparesSharesOfTheWeightWhenBothDevicesHaveOne(t *testing.T) {
	reading := func(day int, w, ffm *float64) models.ScaleReading {
		return models.ScaleReading{MeasuredAt: d(1, day).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: w, FatFreeMassKg: ffm}
	}
	for _, c := range []struct {
		name string
		rs   []models.ScaleReading
		scan models.DexaScan
		want float64
	}{
		{"DEXA is 2 kg heavier at the same share: no correction", []models.ScaleReading{reading(1, f(100), f(80))},
			models.DexaScan{WeightKg: f(102), FatFreeMassKg: f(81.6)}, 1},
		{"the share is 2.5 % higher", []models.ScaleReading{reading(1, f(100), f(80))},
			models.DexaScan{WeightKg: f(100), FatFreeMassKg: f(82)}, 1.025},
		{"the scan weight is its fat-free plus fat mass", []models.ScaleReading{reading(1, f(100), f(80))},
			models.DexaScan{FatFreeMassKg: f(81.6), FatMassKg: f(20.4)}, 1},
		{"a scan without a weight: the plain ratio", []models.ScaleReading{reading(1, f(100), f(80))},
			models.DexaScan{FatFreeMassKg: f(82)}, 1.025},
		{"a reading without a weight: the plain ratio", []models.ScaleReading{reading(1, nil, f(80))},
			models.DexaScan{WeightKg: f(102), FatFreeMassKg: f(82)}, 1.025},
		{"a reading with a weight of 0: the plain ratio", []models.ScaleReading{reading(1, f(0), f(80))},
			models.DexaScan{WeightKg: f(102), FatFreeMassKg: f(82)}, 1.025},
	} {
		c.scan.ID, c.scan.MeasuredAt = 1, d(1, 1)
		r := Compute([]models.DexaScan{c.scan}, c.rs, Options{})
		if len(r.Calibrations) != 1 || !near(r.Calibrations[0].Factors[ffmKey], c.want) {
			t.Errorf("%s: %+v, want %v", c.name, r.Calibrations, c.want)
		}
	}
}

func TestACaliperReadingIsComparedAtTheWeightOfTheDay(t *testing.T) {
	rs := []models.ScaleReading{
		{MeasuredAt: d(1, 1).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(100), FatFreeMassKg: f(80)},
		{MeasuredAt: d(1, 1).Add(9 * time.Hour), Method: models.MethodCaliper, FatRatioPct: f(20)}, // 80 kg of 100
	}
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), WeightKg: f(102), FatFreeMassKg: f(81.6)}}, rs, Options{})
	if len(r.Calibrations) != 2 || r.Calibrations[0].Method != models.MethodCaliper {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
	for _, c := range r.Calibrations {
		if !near(c.Factors[ffmKey], 1) {
			t.Errorf("%s: %+v", c.Method, c)
		}
	}
}

// A real export: the scale was 0.67 kg lighter than DEXA on the scan day. Correcting the fat-free
// mass by the plain ratio would have put that difference into the fat mass (10.1 % where DEXA says
// 11.0 %); the share gives DEXA's body fat back, at the scale's weight.
func TestTheScalesWeightIsTheBasisAndTheBodyFatIsDEXAs(t *testing.T) {
	rs := []models.ScaleReading{bodyComp(d(1, 1), 65.93, 8.27), bodyComp(d(1, 2), 65.93, 8.27)}
	scan := models.DexaScan{ID: 1, MeasuredAt: d(1, 1), WeightKg: f(66.6), FatFreeMassKg: f(59.29), FatMassKg: f(7.314), FatRatioPct: f(11)}
	r := Compute([]models.DexaScan{scan}, rs, Options{})
	v := find(t, r, d(1, 2)).Values
	if got := v["weight_kg"]; !near(got.V, 65.93) || got.Corrected {
		t.Errorf("weight: %+v", got)
	}
	if got := v["fat_ratio_pct"]; !near(got.V, (1-59.29/66.6)*100) || got.Corrected {
		t.Errorf("body fat: %+v", got)
	}
	if got := v[ffmKey]; !got.Corrected || !near(got.V+v["fat_mass_kg"].V, 65.93) {
		t.Errorf("fat-free mass: %+v", got)
	}
}

func TestAReadingWithoutFatFreeMassGivesNoFactorWhenItIsZero(t *testing.T) {
	rs := []models.ScaleReading{scaleM(d(1, 1), 0)}
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(60)}}, rs, Options{})
	if len(r.Calibrations) != 0 {
		t.Fatalf("a reading of 0 cannot be scaled: %+v", r.Calibrations)
	}
}

func TestFatFreeMassIsCalculatedWithoutItsOwnReading(t *testing.T) {
	rs := []models.ScaleReading{
		{MeasuredAt: d(1, 1).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(100), FatRatioPct: f(20)},
		{MeasuredAt: d(1, 2).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(100), FatRatioPct: f(20)},
	}
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(82)}}, rs, Options{})
	got := find(t, r, d(1, 2)).Values[ffmKey]
	if !near(got.V, 82) || !got.Corrected || got.Origin != OriginMeasured || got.Method != models.MethodScale {
		t.Fatalf("%+v", got)
	}
	if got.Raw == nil || !near(*got.Raw, 80) {
		t.Fatalf("the raw reading is what the scale said: %+v", got.Raw)
	}
}

func TestFatAndFatFreeMassAddUpToWeight(t *testing.T) {
	reading := func(ffm, fatMass, fatPct *float64) models.ScaleReading {
		return models.ScaleReading{
			MeasuredAt: d(1, 1).Add(8 * time.Hour), Method: models.MethodScale,
			WeightKg: f(100), FatRatioPct: fatPct, FatMassKg: fatMass, FatFreeMassKg: ffm,
		}
	}
	for _, c := range []struct {
		name            string
		reading         models.ScaleReading
		scans           []models.DexaScan
		fatMass, free   float64
		fatPct          float64
		freeCorrectedOn bool
	}{
		{"the fat-free mass leads", reading(f(85), f(19), f(20)), nil, 15, 85, 15, false}, // 19 + 85 != 100
		{"no fat-free mass: the fat mass", reading(nil, f(19), f(20)), nil, 19, 81, 19, false},
		{"no fat-free mass or fat mass: the body fat %", reading(nil, nil, f(20)), nil, 20, 80, 20, false},
		{"DEXA fat-free mass on its own day", reading(f(85), f(19), f(20)), []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(93.5)}}, 6.5, 93.5, 6.5, false},
		{"DEXA fat mass on its own day", reading(f(85), f(19), f(20)), []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatMassKg: f(17)}}, 17, 83, 17, false},
	} {
		v := find(t, Compute(c.scans, []models.ScaleReading{c.reading}, Options{}), d(1, 1)).Values
		if got := v["fat_mass_kg"]; !near(got.V, c.fatMass) || got.Corrected {
			t.Errorf("%s: fat mass %+v", c.name, got)
		}
		if got := v["fat_free_mass_kg"]; !near(got.V, c.free) || got.Corrected != c.freeCorrectedOn {
			t.Errorf("%s: fat-free mass %+v", c.name, got)
		}
		if got := v["fat_ratio_pct"]; !near(got.V, c.fatPct) || got.Corrected {
			t.Errorf("%s: body fat %+v", c.name, got)
		}
	}
}

func TestFatFreeMassStaysBetweenZeroAndTheWeight(t *testing.T) {
	// the factor takes the 70 kg reading to 90 kg, more than the 80 kg weight
	rs := []models.ScaleReading{
		{MeasuredAt: d(1, 1).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(80), FatFreeMassKg: f(70)},
		{MeasuredAt: d(1, 2).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(80), FatFreeMassKg: f(70)},
	}
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(90)}}, rs, Options{})
	v := find(t, r, d(1, 2)).Values
	if v[ffmKey].V != 80 || v["fat_mass_kg"].V != 0 || v["fat_ratio_pct"].V != 0 {
		t.Errorf("above the weight: %+v", v)
	}
	// a scale that says its fat mass is more than the weight: the fat-free mass is not negative
	rs = []models.ScaleReading{{MeasuredAt: d(1, 3).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(80), FatMassKg: f(90)}}
	v = find(t, Compute(nil, rs, Options{}), d(1, 3)).Values
	if v[ffmKey].V != 0 || v["fat_mass_kg"].V != 80 || v["fat_ratio_pct"].V != 100 {
		t.Errorf("negative fat-free mass: %+v", v)
	}
}

func TestADayWithoutAnyWeightKeepsTheScalesBodyFat(t *testing.T) {
	r := Compute(nil, []models.ScaleReading{scaleF(d(1, 1), 22)}, Options{})
	v := find(t, r, d(1, 1)).Values
	if !near(v["fat_ratio_pct"].V, 22) || len(v) != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestADayWithoutFatFreeMassStartsFromItsFatMassOrBodyFat(t *testing.T) {
	// weights on both sides, and on the day between them a reading without a weight and so without a
	// fat-free mass: the day's weight is the line between the two
	for _, c := range []struct {
		name          string
		reading       models.ScaleReading
		fatMass, free float64
		fatPct        float64
	}{
		{"a fat mass", models.ScaleReading{FatMassKg: f(16)}, 16, 64, 20},
		{"a body fat %", models.ScaleReading{FatRatioPct: f(25)}, 20, 60, 25},
	} {
		c.reading.MeasuredAt, c.reading.Method = d(1, 2).Add(8*time.Hour), models.MethodScale
		rs := []models.ScaleReading{scaleW(d(1, 1), 80), c.reading, scaleW(d(1, 3), 80)}
		v := find(t, Compute(nil, rs, Options{}), d(1, 2)).Values
		if !near(v["weight_kg"].V, 80) || !near(v["fat_mass_kg"].V, c.fatMass) || !near(v[ffmKey].V, c.free) || !near(v["fat_ratio_pct"].V, c.fatPct) {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
}

func TestAWeightOfZeroGivesNoBodyFatPercentage(t *testing.T) {
	rs := []models.ScaleReading{{MeasuredAt: d(1, 1).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(0), FatFreeMassKg: f(0)}}
	v := find(t, Compute(nil, rs, Options{}), d(1, 1)).Values
	if got, ok := v["fat_ratio_pct"]; ok {
		t.Fatalf("%+v", got)
	}
}

func TestACaliperBodyFatUsesTheWeightOfTheScaleThatDay(t *testing.T) {
	rs := []models.ScaleReading{
		{MeasuredAt: d(1, 1).Add(8 * time.Hour), Method: models.MethodScale, WeightKg: f(80), FatRatioPct: f(20)},
		{MeasuredAt: d(1, 1).Add(9 * time.Hour), Method: models.MethodCaliper, FatRatioPct: f(15)},
	}
	v := find(t, Compute(nil, rs, Options{}), d(1, 1)).Values
	if got := v["fat_ratio_pct"]; !near(got.V, 15) || got.Method != models.MethodCaliper {
		t.Errorf("body fat: %+v", got)
	}
	if got := v[ffmKey]; !near(got.V, 68) || got.Method != models.MethodCaliper {
		t.Errorf("fat-free mass: %+v", got)
	}
}

func TestFirstFactorAppliesBackToFirstReading(t *testing.T) {
	athlete := scaleM(d(1, 1), 30)
	athlete.AthleteMode = true
	rs := []models.ScaleReading{scaleM(d(1, 2), 20), scaleM(d(1, 10), 20), athlete}
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 10), FatFreeMassKg: f(18)}}, rs, Options{})
	if got := find(t, r, d(1, 2)).Values[ffmKey]; !got.Corrected || !near(got.V, 18) {
		t.Errorf("before the first scan: %+v", got)
	}
	// the athlete group has no calibration of its own, so it stays as measured
	if got := find(t, r, d(1, 1)).Values[ffmKey]; got.Corrected || !near(got.V, 30) {
		t.Errorf("group without calibration: %+v", got)
	}
}

func TestLeanMassIsFatFreeMinusBone(t *testing.T) {
	reading := func(day int) models.ScaleReading {
		r := bodyComp(d(1, day), 100, 20)
		r.BoneMassKg, r.MuscleMassKg = f(3), f(70) // the scale's muscle mass is not used
		return r
	}
	rs := []models.ScaleReading{reading(1), reading(2)}
	for _, c := range []struct {
		name      string
		scans     []models.DexaScan
		day       int
		want      float64
		corrected bool
		origin    Origin
	}{
		{"no calibration", nil, 2, 77, false, OriginMeasured},
		{"corrected fat-free mass and bone", []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(82), BoneMassKg: f(2.5)}}, 2, 79.5, false, OriginMeasured},
		{"only bone from the scan", []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), BoneMassKg: f(2.5)}}, 2, 77.5, false, OriginMeasured},
		{"DEXA lean mass on its own day", []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), LeanMassKg: f(75)}}, 1, 75, false, OriginDexa},
	} {
		got := find(t, Compute(c.scans, rs, Options{}), d(1, c.day)).Values["lean_mass_kg"]
		if !near(got.V, c.want) || got.Corrected != c.corrected || got.Origin != c.origin {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestBoneMassComesFromTheScansNotTheScale(t *testing.T) {
	// The scale's bone mass follows its fat-free mass (here it swings from 3.0 to 3.6 kg).
	reading := func(day int, bone float64) models.ScaleReading {
		r := bodyComp(d(1, day), 100, 20)
		r.BoneMassKg = f(bone)
		return r
	}
	rs := []models.ScaleReading{reading(1, 3.0), reading(3, 3.6), reading(5, 3.0), reading(9, 3.3)}
	scan := func(id int64, day int, bone float64) models.DexaScan {
		return models.DexaScan{ID: id, MeasuredAt: d(1, day), BoneMassKg: f(bone)}
	}
	for _, c := range []struct {
		name   string
		scans  []models.DexaScan
		day    int
		want   float64
		origin Origin
		corr   bool
	}{
		{"no scan: the scale's 7-day average", nil, 3, 3.2, OriginMeasured, false},
		{"a scan without bone does not anchor it", []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatRatioPct: f(18)}}, 3, 3.2, OriginMeasured, false},
		{"scan day", []models.DexaScan{scan(1, 2, 2.8)}, 2, 2.8, OriginDexa, false},
		{"held after the only scan", []models.DexaScan{scan(1, 2, 2.8)}, 3, 2.8, OriginHeld, false},
		{"held before the only scan", []models.DexaScan{scan(1, 4, 2.8)}, 1, 2.8, OriginHeld, false},
		{"line between two scans", []models.DexaScan{scan(1, 1, 2.8), scan(2, 5, 3.2)}, 2, 2.9, OriginInterpolated, false},
		{"the scale reading on that day is ignored", []models.DexaScan{scan(1, 1, 2.8), scan(2, 5, 3.2)}, 3, 3.0, OriginInterpolated, false},
		{"held after the last scan", []models.DexaScan{scan(1, 1, 2.8), scan(2, 5, 3.2)}, 9, 3.2, OriginHeld, false},
	} {
		r := Compute(c.scans, rs, Options{})
		got := find(t, r, d(1, c.day)).Values["bone_mass_kg"]
		if !near(got.V, c.want) || got.Origin != c.origin || got.Corrected != c.corr {
			t.Errorf("%s: %+v", c.name, got)
		}
		for _, cal := range r.Calibrations {
			if _, ok := cal.Offsets["bone_mass_kg"]; ok {
				t.Errorf("%s: bone mass has an offset: %+v", c.name, cal)
			}
		}
	}
}

func TestLeanMassFollowsFatFreeMassOneForOneAfterABoneScan(t *testing.T) {
	// The scale's FFM goes up by 5 kg, its bone mass with it; the scan's bone stays at 3 kg.
	a, b := bodyComp(d(1, 1), 100, 20), bodyComp(d(1, 2), 105, 20)
	a.BoneMassKg, b.BoneMassKg = f(3.9), f(4.1)
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), BoneMassKg: f(3)}}, []models.ScaleReading{a, b}, Options{})
	lean := func(day int) float64 { return find(t, r, d(1, day)).Values["lean_mass_kg"].V }
	if !near(lean(1), 77) || !near(lean(2), 81) {
		t.Fatalf("lean mass: %v then %v", lean(1), lean(2))
	}
}

func TestLeanMassNeedsBoneMass(t *testing.T) {
	v := find(t, Compute(nil, []models.ScaleReading{bodyComp(d(1, 1), 100, 20)}, Options{}), d(1, 1)).Values
	if got, ok := v["lean_mass_kg"]; ok {
		t.Fatalf("%+v", got)
	}
}

func TestBodyIndicesUseHeight(t *testing.T) {
	r := bodyComp(d(1, 1), 100, 20)
	r.BoneMassKg = f(3)
	rs := []models.ScaleReading{r}
	v := find(t, Compute(nil, rs, Options{HeightCm: f(200)}), d(1, 1)).Values
	// Height-adjusted FFMI: 20 + 6.1 × (1.8 − 2) = 18.78.
	for key, want := range map[string]float64{"bmi": 25, "fmi": 5, "lmi": 19.25, "ffmi": 18.78} {
		if got := v[key]; !near(got.V, want) || got.Corrected {
			t.Errorf("%s: %+v", key, got)
		}
	}
	v = find(t, Compute(nil, rs, Options{}), d(1, 1)).Values
	for _, key := range []string{"bmi", "fmi", "lmi", "ffmi", "physique_score"} {
		if got, ok := v[key]; ok {
			t.Errorf("%s without height: %+v", key, got)
		}
	}
}

func TestPhysiqueScoreFollowsTheFormula(t *testing.T) {
	// score takes the height-adjusted FFMI, FFMI + 6.1 × (1.8 − h), as the formula does.
	score := func(ffmi, h, bf float64) float64 {
		return ffmi * math.Exp(-1.5*((bf/(1-bf))-(0.12/0.88)))
	}
	for _, tc := range []struct {
		name         string
		height       float64
		weight, fat  float64 // fat is body fat %
		want         float64
		withoutScore bool
	}{
		{name: "180 cm and 12.5% body fat", height: 180, weight: 80, fat: 12.5, want: score(70/3.24+6.1*(1.8-1.8), 1.8, 0.125)},
		{name: "200 cm and 20% body fat", height: 200, weight: 100, fat: 20, want: score(20+6.1*(1.8-2), 2, 0.2)},
		{name: "12% body fat adds nothing to the bracket", height: 180, weight: 80, fat: 12, want: 70.4 / 3.24},
		{name: "100% body fat has no answer", height: 180, weight: 80, fat: 100, withoutScore: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := bodyComp(d(1, 1), tc.weight, tc.fat)
			v := find(t, Compute(nil, []models.ScaleReading{r}, Options{HeightCm: f(tc.height)}), d(1, 1)).Values
			got, ok := v["physique_score"]
			if tc.withoutScore {
				if ok {
					t.Fatalf("expected no score: %+v", got)
				}
				return
			}
			if !ok || math.Abs(got.V-tc.want) > 1e-6*math.Abs(tc.want) || got.Corrected {
				t.Fatalf("got %+v, want %v", got, tc.want)
			}
			if got.V > 35 {
				t.Errorf("a physique score above 35 is not expected: %v", got.V)
			}
		})
	}
	t.Run("left out without body fat", func(t *testing.T) {
		vals := map[string]Value{"ffmi": {V: 20}}
		derivePhysiqueScore(vals, f(180))
		if _, ok := vals["physique_score"]; ok {
			t.Fatalf("%+v", vals)
		}
	})
	t.Run("never marked corrected", func(t *testing.T) {
		for _, fat := range []Value{{V: 10, Corrected: true}, {V: 10, Origin: OriginDexa}} {
			vals := map[string]Value{"ffmi": {V: 20}, "fat_ratio_pct": fat}
			derivePhysiqueScore(vals, f(180))
			if got := vals["physique_score"]; got.Corrected {
				t.Fatalf("%+v", got)
			}
		}
	})
}

func TestAndroidGynoidRatioComesFromDexaAndIsHeld(t *testing.T) {
	var rs []models.ScaleReading
	for i := 1; i <= 8; i++ {
		rs = append(rs, scaleW(d(1, i), 80))
	}
	scans := []models.DexaScan{
		{ID: 1, MeasuredAt: d(1, 3), AndroidFatPct: f(30), GynoidFatPct: f(40)},
		{ID: 2, MeasuredAt: d(1, 6), AndroidFatPct: f(30)}, // no gynoid value: no ratio for this scan
	}
	r := Compute(scans, rs, Options{})
	if got, ok := find(t, r, d(1, 2)).Values["ag_ratio"]; ok {
		t.Errorf("before the first scan: %+v", got)
	}
	if got := find(t, r, d(1, 3)).Values["ag_ratio"]; !near(got.V, 0.75) || got.Origin != OriginDexa {
		t.Errorf("scan day: %+v", got)
	}
	for _, day := range []int{4, 6, 8} {
		if got := find(t, r, d(1, day)).Values["ag_ratio"]; !near(got.V, 0.75) || got.Origin != OriginHeld {
			t.Errorf("day %d: %+v", day, got)
		}
	}
}

func TestBodyIndicesUseEstimatedValues(t *testing.T) {
	reading := func(day int) models.ScaleReading {
		r := bodyComp(d(1, day), 100, 20)
		r.BoneMassKg = f(3)
		return r
	}
	scans := []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(82), BoneMassKg: f(2.5)}}
	v := find(t, Compute(scans, []models.ScaleReading{reading(1), reading(2)}, Options{HeightCm: f(200)}), d(1, 2)).Values
	// calculated from the corrected values, and not marked themselves
	for _, c := range []struct {
		key  string
		want float64
	}{{"bmi", 25}, {"fmi", 4.5}, {"lmi", 19.875}} {
		if got := v[c.key]; !near(got.V, c.want) || got.Corrected {
			t.Errorf("%s: %+v", c.key, got)
		}
	}
}

// A window that mixes methods applies each reading's own method factor, not the factor of one
// group to the whole average.
func TestMixedMethodWindowUsesEachGroupsFactor(t *testing.T) {
	cal := func(m string, v float64) models.ScaleReading {
		r := scaleM(d(1, 1), v)
		r.Method = m
		return r
	}
	rs := []models.ScaleReading{cal(models.MethodScale, 20), cal(models.MethodCaliper, 24)}
	for _, day := range []int{8, 9} {
		rs = append(rs, scaleM(d(1, day), 20))
	}
	for _, day := range []int{11, 12} {
		r := scaleM(d(1, day), 24)
		r.Method = models.MethodCaliper
		rs = append(rs, r)
	}
	// DEXA says 25: the scale reads 20 (factor 1.25) and the calipers 24 (factor 25/24)
	r := Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(25)}}, rs, Options{})
	got := find(t, r, d(1, 10)).Values[ffmKey]
	if !got.Corrected || !near(got.V, 25) {
		t.Errorf("mixed window: %+v, want 25 (every reading corrected on its own, then averaged: mean 22 x one factor would not give it)", got)
	}
	// a group without a calibration in the window stays as it was, and the window is still marked
	tape := scaleM(d(1, 10), 30)
	tape.Method = models.MethodTape
	rs = append(rs, tape)
	got = find(t, Compute([]models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), FatFreeMassKg: f(25)}}, rs, Options{}), d(1, 10)).Values[ffmKey]
	if !got.Corrected || !near(got.V, 26) {
		t.Errorf("window with an uncalibrated group: %+v, want 26", got)
	}
}

func TestScaleReadingsAreReadAsFatFreeMassWhateverTheyHave(t *testing.T) {
	for _, c := range []struct {
		name string
		r    models.ScaleReading
		want float64
		none bool
	}{
		{"its own", models.ScaleReading{FatFreeMassKg: f(60), WeightKg: f(80), FatMassKg: f(1)}, 60, false},
		{"weight minus fat mass", models.ScaleReading{WeightKg: f(80), FatMassKg: f(20), FatRatioPct: f(1)}, 60, false},
		{"weight times the lean share", models.ScaleReading{WeightKg: f(80), FatRatioPct: f(25)}, 60, false},
		{"a fat mass without a weight", models.ScaleReading{FatMassKg: f(20)}, 0, true},
		{"a body fat % without a weight", models.ScaleReading{FatRatioPct: f(25)}, 0, true},
	} {
		got := scaleGet(&c.r, ffmKey, nil)
		if c.none != (got == nil) || (got != nil && !near(*got, c.want)) {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	day := 80.0
	if got := scaleGet(&models.ScaleReading{FatRatioPct: f(25)}, ffmKey, &day); got == nil || !near(*got, 60) {
		t.Errorf("with the day's weight: %v", got)
	}
}

func TestScanWithFatFreeMassCalibratesWithoutWeight(t *testing.T) {
	rs := []models.ScaleReading{scaleM(d(1, 1), 50)}
	scan := models.DexaScan{ID: 1, MeasuredAt: d(1, 1), FatMassKg: f(20), FatFreeMassKg: f(60)}
	r := Compute([]models.DexaScan{scan}, rs, Options{})
	if len(r.Calibrations) != 1 || !near(r.Calibrations[0].Factors[ffmKey], 1.2) {
		t.Fatalf("calibrations: %+v", r.Calibrations)
	}
}

// A morning weigh-in in UTC+10 is on the previous UTC day; it must still land on the local day
// and be calibrated against the scan of that local day.
func TestReadingsFollowTheUsersTimeZone(t *testing.T) {
	sydney, err := time.LoadLocation("Australia/Sydney")
	if err != nil {
		t.Skip("no tz data")
	}
	// 07:00 on 2 Feb in Sydney (UTC+11) is 20:00 on 1 Feb UTC.
	at := time.Date(2026, 2, 2, 7, 0, 0, 0, sydney)
	rs := []models.ScaleReading{{MeasuredAt: at, FatFreeMassKg: f(40), Method: models.MethodScale}}
	scan := models.DexaScan{ID: 1, MeasuredAt: d(2, 2), FatFreeMassKg: f(50)}

	utc := Compute([]models.DexaScan{scan}, rs, Options{})
	if len(utc.Calibrations) != 0 {
		t.Fatalf("in UTC the reading is on 1 Feb and cannot calibrate the 2 Feb scan: %+v", utc.Calibrations)
	}
	local := Compute([]models.DexaScan{scan}, rs, Options{Location: sydney})
	if len(local.Calibrations) != 1 || !near(local.Calibrations[0].Factors[ffmKey], 1.25) {
		t.Fatalf("local day calibration: %+v", local.Calibrations)
	}
	if got := find(t, local, d(2, 2)).Values[ffmKey]; got.Origin != OriginDexa {
		t.Errorf("scan day: %+v", got)
	}
}

func TestTodayFollowsTheUsersTimeZone(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("no tz data")
	}
	rs := []models.ScaleReading{scaleW(d(1, 1), 80)}
	now := time.Date(2026, 1, 3, 20, 0, 0, 0, time.UTC) // already 4 Jan in Tokyo
	r := Compute(nil, rs, Options{Today: now, Location: tokyo})
	if len(r.Days) == 0 || !r.Days[0].Date.Equal(d(1, 4)) {
		t.Fatalf("newest day: %+v", r.Days)
	}
}

// A fat mass calculated from weight and fat-free mass must not keep the scale's own fat mass reading
// as its "raw" value.
func TestCalculatedMassDoesNotKeepTheScalesRawReading(t *testing.T) {
	r := models.ScaleReading{MeasuredAt: d(1, 1).Add(8 * time.Hour), WeightKg: f(80), FatFreeMassKg: f(64), FatMassKg: f(99), Method: models.MethodScale}
	got := find(t, Compute(nil, []models.ScaleReading{r}, Options{}), d(1, 1)).Values["fat_mass_kg"]
	if !near(got.V, 16) || got.Raw != nil {
		t.Errorf("fat mass: %+v, want 16 without a raw value", got)
	}
}

func TestWithinDays(t *testing.T) {
	mk := func(n int) []DayEstimate { // newest first, one per day
		var ds []DayEstimate
		for i := 0; i < n; i++ {
			ds = append(ds, DayEstimate{Date: time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -i)})
		}
		return ds
	}
	days := mk(100)
	for _, c := range []struct{ n, want int }{{0, 100}, {-3, 100}, {1, 1}, {30, 30}, {100, 100}, {500, 100}} {
		if got := len(WithinDays(days, c.n)); got != c.want {
			t.Errorf("WithinDays(100 days, %d) = %d days, want %d", c.n, got, c.want)
		}
	}
	if got := WithinDays(nil, 5); len(got) != 0 {
		t.Errorf("no days: %d", len(got))
	}
	// Gaps count in calendar days, not entries.
	gappy := []DayEstimate{{Date: days[0].Date}, {Date: days[0].Date.AddDate(0, 0, -2)}, {Date: days[0].Date.AddDate(0, 0, -9)}}
	if got := len(WithinDays(gappy, 3)); got != 2 {
		t.Errorf("within 3 days of a gappy list: %d, want 2", got)
	}
}

// Stored readings from before the dates were checked must not cost more than a normal series.
func TestOneReadingInYearOneCostsNothing(t *testing.T) {
	today := d(3, 1)
	for name, at := range map[string]time.Time{
		"year 1":    time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC),
		"year 9999": time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC),
		"far back":  today.AddDate(-120, 0, 0),
	} {
		rs := []models.ScaleReading{scaleW(at, 50), scaleW(d(2, 20), 82), scaleW(d(2, 25), 83)}
		r := Compute(nil, rs, Options{Today: today})
		if n := len(r.Days); n < 5 || n > 20 {
			t.Errorf("%s: %d days in the result", name, n)
		}
		if got := find(t, r, d(2, 25)).Values["weight_kg"]; !near(got.V, 83) {
			t.Errorf("%s: the real readings were pushed out: %+v", name, got)
		}
	}
	// Alone, a reading that old gives nothing at all.
	if r := Compute(nil, []models.ScaleReading{scaleW(time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), 50)}, Options{Today: today}); len(r.Days) != 0 {
		t.Errorf("%d days from a reading in year 1", len(r.Days))
	}
}

// Without a today to go by the series keeps the latest MaxSeriesDays.
func TestASeriesWithoutTodayIsCapped(t *testing.T) {
	rs := []models.ScaleReading{scaleW(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC), 50), scaleW(d(2, 20), 82), scaleW(d(2, 25), 83)}
	r := Compute(nil, rs, Options{})
	if n := len(r.Days); n > MaxSeriesDays || n < 6 {
		t.Errorf("%d days", n)
	}
	if got := find(t, r, d(2, 25)).Values["weight_kg"]; !near(got.V, 83) {
		t.Errorf("%+v", got)
	}
}

func pwv(t time.Time, v float64, method string) models.Measurement {
	return models.Measurement{MeasuredAt: t.Add(8 * time.Hour), Method: method, Values: map[string]float64{"pulse_wave_velocity_m_s": v}}
}

func TestPulseWaveVelocityIsMeasuredInterpolatedHeldAndNeverCorrected(t *testing.T) {
	ms := []models.Measurement{
		pwv(d(1, 1), 6, models.MethodDevice),
		pwv(d(1, 3), 8, models.MethodDevice),
		{MeasuredAt: d(1, 2), Values: map[string]float64{"systolic_bp_mmhg": 120}}, // no PWV: ignored
	}
	scans := []models.DexaScan{{ID: 1, MeasuredAt: d(1, 1), WeightKg: f(80)}}
	r := Compute(scans, nil, Options{Measurements: ms, Today: d(1, 4)})
	if got := find(t, r, d(1, 1)).Values["pulse_wave_velocity_m_s"]; got.Origin != OriginMeasured || !near(got.V, 6) || got.Corrected {
		t.Errorf("first day: %+v", got)
	}
	if got := find(t, r, d(1, 2)).Values["pulse_wave_velocity_m_s"]; got.Origin != OriginInterpolated || !near(got.V, 7) {
		t.Errorf("gap: %+v", got)
	}
	if got := find(t, r, d(1, 4)).Values["pulse_wave_velocity_m_s"]; got.Origin != OriginHeld || !near(got.V, 8) {
		t.Errorf("held: %+v", got)
	}
	if len(r.Calibrations) != 0 {
		t.Errorf("calibrations: %+v", r.Calibrations)
	}
}

func TestPulseWaveVelocityFollowsTheMethodRankingAndDefaultsTheMethod(t *testing.T) {
	ms := []models.Measurement{pwv(d(1, 1), 6, ""), pwv(d(1, 1), 9, models.MethodScale)}
	r := Compute(nil, nil, Options{Measurements: ms, Ranking: []string{models.MethodScale, models.MethodDevice}})
	got := find(t, r, d(1, 1)).Values["pulse_wave_velocity_m_s"]
	if !near(got.V, 9) || got.Method != models.MethodScale {
		t.Errorf("ranked: %+v", got)
	}
	r = Compute(nil, nil, Options{Measurements: ms[:1]})
	if got := find(t, r, d(1, 1)).Values["pulse_wave_velocity_m_s"]; got.Method != models.MethodDevice {
		t.Errorf("default method: %+v", got)
	}
}

func TestHasMeasurementField(t *testing.T) {
	if !HasMeasurementField(&models.Measurement{Values: map[string]float64{"pulse_wave_velocity_m_s": 7}}) {
		t.Error("PWV is an estimated field")
	}
	if HasMeasurementField(&models.Measurement{Values: map[string]float64{"systolic_bp_mmhg": 120}}) {
		t.Error("blood pressure is not")
	}
}
