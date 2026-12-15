package estimate

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// withingsFormula is a made-up Withings: FFM from the water and the weight, bone a share of FFM.
type withingsFormula struct {
	c0, tbw, weight, bone float64
}

// synth makes one user's readings over months, 14 a month. bodyOf gives the body in a month (the
// weight and the share of it that is water); the formula of a month comes from formulaOf.
func synth(months int, formulaOf func(m int) withingsFormula, bodyOf func(m int) (weight, tbwShare float64)) []WithingsPoint {
	rng := rand.New(rand.NewSource(8)) // a different seed makes the steady formula show a false step in about 1 of 40 draws
	var pts []WithingsPoint
	for m := 0; m < months; m++ {
		f := formulaOf(m)
		for d := 0; d < 14; d++ {
			w0, share := bodyOf(m)
			w := w0 + rng.NormFloat64()*0.6
			tbw := w*share + rng.NormFloat64()*0.4
			ecw := tbw * (0.38 + rng.NormFloat64()*0.01)
			ffm := f.c0 + f.tbw*tbw + f.weight*w
			bone := f.bone * ffm
			pts = append(pts, WithingsPoint{
				At:       time.Date(2025+m/12, time.Month(1+m%12), 1+d*2, 8, 0, 0, 0, time.UTC),
				WeightKg: round2(w), TBWKg: round2(tbw), ECWKg: round2(ecw), ICWKg: round2(tbw - ecw),
				FFMKg: round2(ffm), FMKg: round2(w - ffm), BoneKg: round2(bone), MuscleKg: round2(ffm - bone),
				HeightM: 1.80, AgeYears: 40, Sex: 1,
			})
		}
	}
	return pts
}

func steadyBody(int) (float64, float64) { return 75, 0.62 }

func coefOf(f *WithingsFit, term string) float64 {
	for i, t := range f.Terms {
		if t == term {
			return f.Coef[i]
		}
	}
	return math.NaN()
}

func TestTheFitRecoversAKnownFormulaFromMadeUpReadings(t *testing.T) {
	f := withingsFormula{c0: 3, tbw: 1.0, weight: 0.1, bone: 0.05}
	got := FitWithingsModel(synth(6, func(int) withingsFormula { return f }, steadyBody))
	if got.Overall == nil {
		t.Fatal("no overall fit")
	}
	if math.Abs(coefOf(got.Overall, "ecw")-1.0) > 0.05 || math.Abs(coefOf(got.Overall, "icw")-1.0) > 0.05 || math.Abs(coefOf(got.Overall, "weight")-0.1) > 0.05 {
		t.Fatalf("coefficients: %+v", got.Overall)
	}
	if got.Overall.ResidualSD > 0.05 {
		t.Fatalf("residual SD %v is above the rounding", got.Overall.ResidualSD)
	}
	// The height, the age and the sex are no inputs of the fit.
	if len(got.Overall.Terms) != 4 {
		t.Fatalf("terms: %v", got.Overall.Terms)
	}
	if len(got.Months) != 6 || got.Months[0].Month != "2025-01" || got.Months[0].Readings != 14 || got.Readings != 84 {
		t.Fatalf("months: %+v", got.Months[0])
	}
	r, res := got.Months[0].Ratios, got.Months[0].Residuals
	if math.Abs(res.Bone.Mean) > 0.01 || res.Bone.SD > 0.01 || res.Bone.N != 14 || res.FFM.SD > 0.05 {
		t.Fatalf("residuals: %+v", res)
	}
	if res.BMR.N != 0 || res.Visceral.N != 0 {
		t.Fatalf("no BMR or visceral index in the readings: %+v", res)
	}
	if math.Abs(r.FatBalance.Mean) > 0.02 || math.Abs(r.MuscleBalance.Mean) > 0.02 || math.Abs(r.WaterBalance.Mean) > 0.02 {
		t.Fatalf("balances: %+v %+v %+v", r.FatBalance, r.MuscleBalance, r.WaterBalance)
	}
	if len(got.Combinations) != 1 || got.Combinations[0].Readings != 84 {
		t.Fatalf("combinations: %+v", got.Combinations)
	}
	if len(got.Boundaries) != 0 || len(got.Eras) != 1 || got.Eras[0].Start != "2025-01" || got.Eras[0].End != "2025-06" {
		t.Fatalf("one steady formula must be one era: %+v %+v", got.Boundaries, got.Eras)
	}
	for _, m := range got.Months {
		if len(m.Steps) != 0 {
			t.Fatalf("a steady formula has no steps: %+v", m)
		}
	}
}

func TestAFormulaSwitchHalfWayGivesTwoErasAndAMarkedMonth(t *testing.T) {
	a := withingsFormula{c0: 3, tbw: 1.0, weight: 0.1, bone: 0.050}
	b := withingsFormula{c0: 1, tbw: 1.05, weight: 0.08, bone: 0.053}
	got := FitWithingsModel(synth(10, func(m int) withingsFormula {
		if m < 5 {
			return a
		}
		return b
	}, steadyBody))
	if len(got.Eras) != 2 {
		t.Fatalf("eras: %+v boundaries: %+v", got.Eras, got.Boundaries)
	}
	if got.Eras[0].End != "2025-05" || got.Eras[1].Start != "2025-06" || len(got.Eras[1].Evidence) == 0 {
		t.Fatalf("eras: %+v", got.Eras)
	}
	if got.Boundaries[0].Kind != "formula" || got.Boundaries[0].Month != "2025-06" {
		t.Fatalf("boundary: %+v", got.Boundaries)
	}
	if steps := got.Months[5].Steps; len(steps) == 0 {
		t.Fatalf("the switch month shows no step: %+v", got.Months[5])
	}
	if got.Eras[1].Fit == nil || math.Abs(coefOf(got.Eras[1].Fit, "ecw")-1.05) > 0.05 {
		t.Fatalf("era fit: %+v", got.Eras[1].Fit)
	}
}

func TestTwoFormulaSwitchesGiveThreeErasEvenWhenSomeReadingsLackFFM(t *testing.T) {
	a := withingsFormula{c0: 3, tbw: 1.0, weight: 0.1, bone: 0.050}
	b := withingsFormula{c0: 1, tbw: 1.05, weight: 0.08, bone: 0.053}
	c := withingsFormula{c0: 2, tbw: 0.95, weight: 0.12, bone: 0.047}
	pts := synth(15, func(m int) withingsFormula {
		switch {
		case m < 5:
			return a
		case m < 10:
			return b
		}
		return c
	}, steadyBody)
	for i := 0; i < len(pts); i += 7 {
		pts[i].FFMKg = 0 // a reading the scale gave no fat-free mass for
	}
	got := FitWithingsModel(pts)
	if len(got.Eras) != 3 || got.Eras[1].Start != "2025-06" || got.Eras[2].Start != "2025-11" {
		t.Fatalf("eras: %+v boundaries: %+v", got.Eras, got.Boundaries)
	}
}

func TestAChangeOfBodyIsNotAChangeOfFormula(t *testing.T) {
	f := withingsFormula{c0: 3, tbw: 1.0, weight: 0.1, bone: 0.05}
	// From month 5 on the user is leaner and holds more water: the inputs step, the formula does not.
	got := FitWithingsModel(synth(10, func(int) withingsFormula { return f }, func(m int) (float64, float64) {
		if m >= 5 {
			return 68, 0.68
		}
		return steadyBody(m)
	}))
	if len(got.Eras) != 1 {
		t.Fatalf("a body change must not start an era: %+v", got.Eras)
	}
	for _, b := range got.Boundaries {
		if b.Kind != "body" {
			t.Fatalf("boundary: %+v", b)
		}
	}
}

func TestEmptyAndTinyInputAreHandled(t *testing.T) {
	if got := FitWithingsModel(nil); got.Readings != 0 || len(got.Months) != 0 || got.Eras == nil || got.Boundaries == nil {
		t.Fatalf("empty: %+v", got)
	}
	one := []WithingsPoint{{At: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), WeightKg: 70, TBWKg: 43, FFMKg: 60}}
	got := FitWithingsModel(one)
	if got.Overall != nil || len(got.Months) != 1 || got.Months[0].Fit != nil || len(got.Eras) != 1 {
		t.Fatalf("one point: %+v", got)
	}
	if got.Months[0].Ratios.HydrationWeight.N != 1 || got.Months[0].Ratios.HydrationWeight.SD != 0 {
		t.Fatalf("ratio: %+v", got.Months[0].Ratios)
	}
}

func TestCollinearAndConstantColumnsAreLeftOutOfTheFit(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	var pts []WithingsPoint
	for i := 0; i < 60; i++ {
		w := 60 + rng.Float64()*20
		tbw := 0.6 * w // exactly collinear with the weight
		pts = append(pts, WithingsPoint{
			At:       time.Date(2025, 1, 1+i%28, 0, 0, 0, 0, time.UTC),
			WeightKg: w, TBWKg: tbw, FFMKg: 5 + 0.7*w + rng.NormFloat64()*0.01,
			HeightM: 1.8, AgeYears: 40, // constant
		})
	}
	fit := fitFFM(pts)
	if fit == nil || len(fit.Terms) != 2 || fit.Terms[0] != "const" || fit.Terms[1] != "tbw" {
		t.Fatalf("fit: %+v", fit)
	}
	if math.Abs(fit.Coef[1]-0.7/0.6) > 0.01 {
		t.Fatalf("coefficient: %+v", fit)
	}
	if fitFFM(pts[:3]) != nil {
		t.Fatal("three readings must not be fitted")
	}
	if olsFit([]string{"a", "b", "c"}, [][]float64{{1, 2, 3, 4, 5}, {2, 1, 4, 3, 6}, {5, 3, 4, 1, 2}}, []float64{1, 2, 3, 4, 5}) != nil {
		t.Fatal("a fit with no spare degree of freedom must be refused")
	}
}

func TestInvertSwapsRowsWhenThePivotIsSmall(t *testing.T) {
	inv := invert([][]float64{{0, 1, 1, 0}, {1, 0, 0, 1}}, 2)
	if inv[0][0] != 0 || inv[0][1] != 1 || inv[1][0] != 1 || inv[1][1] != 0 {
		t.Fatalf("inverse: %v", inv)
	}
}

func TestPredictNeedsEveryTermOfTheFit(t *testing.T) {
	f := &WithingsFit{Terms: []string{"const", "tbw", "weight", "foreign"}, Coef: []float64{1, 2, 3, 4}}
	if _, ok := f.Predict(&WithingsPoint{TBWKg: 40, WeightKg: 70}); ok {
		t.Fatal("a term without a column cannot be predicted")
	}
	f = &WithingsFit{Terms: []string{"const", "tbw", "weight"}, Coef: []float64{1, 2, 3}}
	if v, ok := f.Predict(&WithingsPoint{TBWKg: 40, WeightKg: 70}); !ok || v != 1+80+210 {
		t.Fatalf("predict: %v %v", v, ok)
	}
	if _, ok := f.Predict(&WithingsPoint{TBWKg: 40}); ok {
		t.Fatal("a reading without weight cannot be predicted")
	}
}

func TestWithingsPointFromValuesUsesTheMeasureKeys(t *testing.T) {
	at := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	p := WithingsPointFromValues(at, map[string]float64{
		"weight_kg": 70, "hydration_kg": 43, "extracellular_water_kg": 16, "intracellular_water_kg": 27,
		"fat_free_mass_kg": 60, "fat_mass_kg": 10, "bone_mass_kg": 3, "muscle_mass_kg": 57,
	}, 1.8, 41, 2)
	want := WithingsPoint{At: at, WeightKg: 70, TBWKg: 43, ECWKg: 16, ICWKg: 27, FFMKg: 60, FMKg: 10, BoneKg: 3, MuscleKg: 57, HeightM: 1.8, AgeYears: 41, Sex: 2}
	if p != want {
		t.Fatalf("point: %+v", p)
	}
}

func TestStepsNeedEnoughReadingsAndACoefficientMoveBeyondItsNoise(t *testing.T) {
	if stepped(Stat{N: 2, Mean: 1}, Stat{N: 50, Mean: 9}, 0.1) || stepped(Stat{N: 50, Mean: 1}, Stat{N: 2, Mean: 9}, 0.1) {
		t.Fatal("two readings do not make a step")
	}
	if !stepped(Stat{N: 50, Mean: 1, SD: 0.1}, Stat{N: 50, Mean: 2, SD: 0.1}, 0.01) || stepped(Stat{N: 50, Mean: 1, SD: 0.1}, Stat{N: 50, Mean: 1.01, SD: 0.1}, 0.01) {
		t.Fatal("step thresholds")
	}
	if (Stat{}).se(0.1) != math.Inf(1) {
		t.Fatal("no readings have no standard error")
	}
	a := &WithingsFit{Terms: []string{"const", "tbw"}, Coef: []float64{1, 1.2}, SE: []float64{0.1, 0.01}}
	b := &WithingsFit{Terms: []string{"const", "tbw", "age"}, Coef: []float64{1, 1.4, 0.1}, SE: []float64{0.1, 0.01, 0.01}}
	if got := fitSteps(a, b); len(got) != 1 || got[0] != "coefficient tbw" {
		t.Fatalf("steps: %v", got)
	}
	if fitSteps(nil, b) != nil || fitSteps(a, nil) != nil {
		t.Fatal("no fit, no steps")
	}
}

func TestSegmentFindsTheStepsOfASeriesAndNothingInNoise(t *testing.T) {
	ones := func(n int) []float64 {
		w := make([]float64, n)
		for i := range w {
			w[i] = 1 / (0.01 * 0.01)
		}
		return w
	}
	steps := []float64{1, 1, 1, 1, 1, 1.1, 1.1, 1.1, 1.1, 1.1, 1.0, 1.0, 1.0, 1.0}
	if got := segment(steps, ones(len(steps))); len(got) != 2 || got[0] != 5 || got[1] != 10 {
		t.Fatalf("splits: %v", got)
	}
	short := []float64{1, 1, 1.2, 1.2, 1.2, 1.2}
	if got := segment(short, ones(len(short))); len(got) != 1 || got[0] != 2 {
		t.Fatalf("a short side must still be cut off: %v", got)
	}
	flat := []float64{1, 1.001, 0.999, 1, 1.001, 1, 0.999, 1}
	if got := segment(flat, ones(len(flat))); len(got) != 0 {
		t.Fatalf("noise: %v", got)
	}
	if segment([]float64{1, 2, 3}, ones(3)) != nil {
		t.Fatal("too short to split")
	}
	if fmtNum(0.05004) != "0.05" {
		t.Fatal(fmtNum(0.05004))
	}
}

func BenchmarkFitWithingsModel(b *testing.B) {
	f := withingsFormula{c0: 3, tbw: 1.0, weight: 0.1, bone: 0.05}
	pts := synth(120, func(int) withingsFormula { return f }, steadyBody) // ten years, 1680 readings
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		FitWithingsModel(pts)
	}
}

func TestAFormulaChangeThatComesWithAChangeOfTheInputsIsReadAsAChangeOfBody(t *testing.T) {
	a := withingsFormula{c0: 3, tbw: 1.0, weight: 0.1, bone: 0.050}
	b := withingsFormula{c0: 1, tbw: 1.05, weight: 0.08, bone: 0.053}
	// The numbers step and so do the inputs: the page cannot tell the two apart, and says so.
	got := FitWithingsModel(synth(10, func(m int) withingsFormula {
		if m < 5 {
			return a
		}
		return b
	}, func(m int) (float64, float64) {
		if m >= 5 {
			return 68, 0.68
		}
		return steadyBody(m)
	}))
	if len(got.Boundaries) == 0 || got.Boundaries[0].Kind != "body" || len(got.Eras) != 1 {
		t.Fatalf("boundaries: %+v eras: %+v", got.Boundaries, got.Eras)
	}
}

func TestAColumnThatNeverVariesIsLeftOutOfAFit(t *testing.T) {
	x := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	y := []float64{2, 4.1, 5.9, 8, 10.1, 12, 13.9, 16}
	fit := olsFit([]string{"flat", "x"}, [][]float64{{3, 3, 3, 3, 3, 3, 3, 3}, x}, y)
	if fit == nil || len(fit.Terms) != 2 || fit.Terms[1] != "x" || math.Abs(fit.Coef[1]-2) > 0.05 {
		t.Fatalf("fit: %+v", fit)
	}
}
