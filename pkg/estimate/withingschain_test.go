package estimate

import (
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round0(v float64) float64 { return math.Round(v) }

// scanFormulas are the made-up formulas of a Body Scan, in the shape the findings describe.
type scanFormulas struct {
	boneSlope, boneConst float64 // bone = slope·FFM + const
	muscleOffset         float64 // muscle = FFM − bone + offset
}

var steadyScan = scanFormulas{boneSlope: 0.046, boneConst: 0.26}

// bodyScan makes n readings of a Body Scan from known formulas, rounded as the API rounds. Every
// reading has all the values a Body Scan sends. start is the first day.
func bodyScan(n int, device, algo string, start time.Time, f scanFormulas) []WithingsPoint {
	rng := rand.New(rand.NewSource(11))
	var pts []WithingsPoint
	for i := 0; i < n; i++ {
		w := 70 + rng.NormFloat64()*2.5
		ecw := 17 + rng.NormFloat64()*0.6 + (w-70)*0.1
		icw := 24 + rng.NormFloat64()*0.9 + (w-70)*0.15
		ffmU := 4.6*ecw + 1.28*icw - 0.40*w - 23.3
		ffm := round2(ffmU)
		fm := round2(round2(w) - ffm)
		bone := round2(f.boneSlope*ffmU + f.boneConst)
		muscle := math.Round(1000*(ffmU-(f.boneSlope*ffmU+f.boneConst)+f.muscleOffset)) / 1000 // to the gram, as the API sends it
		bmr := round0(30*ffm + 1.4*fm - 80)
		age := 40 + float64(i)/365
		seg := func(total float64) [5]float64 {
			var s [5]float64
			for j, share := range []float64{0.06, 0.06, 0.16, 0.16, 0.56} {
				s[j] = round2(total * share)
			}
			return s
		}
		sum := func(s [5]float64) float64 { return s[0] + s[1] + s[2] + s[3] + s[4] }
		sf, sm := seg(ffm), seg(fm)
		_ = sm
		pts = append(pts, WithingsPoint{
			At: start.AddDate(0, 0, i), Device: device, Algo: algo,
			WeightKg: round2(w), ECWKg: round2(ecw), ICWKg: round2(icw), TBWKg: round2(round2(ecw) + round2(icw)),
			FFMKg: ffm, FMKg: fm, FatPct: 100 * fm / round2(w), BoneKg: bone, MuscleKg: muscle,
			BMR: bmr, VisceralIndex: round1(0.145*fm + 0.29), MetabolicAge: round0(-0.03*bmr + 0.8*w + 0.4*age + 25),
			AgeYears: age,
			SegFFMKg: sum(sf), SegFMKg: sum(seg(fm)), SegMuscleKg: sum(seg(muscle)),
		})
	}
	return pts
}

func ruleNamed(t *testing.T, c WithingsCombination, output string) WithingsRule {
	t.Helper()
	for _, r := range c.Rules {
		if r.Output == output {
			return r
		}
	}
	t.Fatalf("no rule %q in %+v", output, c.Rules)
	return WithingsRule{}
}

func TestTheChainOfAMadeUpBodyScanIsFoundAndGraded(t *testing.T) {
	start := time.Date(2026, 1, 25, 8, 0, 0, 0, time.UTC)
	got := FitWithingsModel(bodyScan(120, "Body Scan", "13.3.1.0", start, steadyScan))
	if len(got.Combinations) != 1 {
		t.Fatalf("combinations: %+v", got.Combinations)
	}
	c := got.Combinations[0]
	if c.Device != "Body Scan" || c.Algo != "13.3.1.0" || c.Readings != 120 || c.First != "2026-01-25" || c.Last != "2026-05-24" {
		t.Fatalf("combination: %+v", c)
	}
	for _, tc := range []struct {
		output string
		fitted bool
	}{
		{"fat mass (kg)", false}, {"fat %", false}, {"total water (kg)", false}, {"muscle (kg)", false},
		{"FFM (kg), from the segments", false}, {"fat mass (kg), from the segments", false}, {"muscle (kg), from the segments", false},
		{"bone (kg)", true},
	} {
		r := ruleNamed(t, c, tc.output)
		if r.Fitted != tc.fitted || r.N != 120 || r.Grade != GradeNearCertain || r.WithinStep < 0.7 {
			t.Fatalf("%s: %+v", tc.output, r)
		}
		if tc.fitted == (r.HeldOut == nil) || (tc.fitted && r.CV == nil) {
			t.Fatalf("%s: held-out and CV only belong to fitted rules: %+v", tc.output, r)
		}
	}
	if r := ruleNamed(t, c, "bone (kg)"); !strings.HasPrefix(r.Formula, "0.04") || !strings.Contains(r.Formula, "·FFM + 0.2") {
		t.Fatalf("bone line: %q", r.Formula)
	}
	if r := ruleNamed(t, c, "FFM (kg)"); !strings.Contains(r.Formula, "·ECW") || !strings.Contains(r.Formula, "·ICW") || !strings.Contains(r.Formula, "·W") || r.Grade != GradeNearCertain && r.Grade != GradeLikely {
		t.Fatalf("FFM: %+v", r)
	}
	for _, out := range []string{"BMR (kcal)", "visceral fat index"} {
		if r := ruleNamed(t, c, out); !r.Fitted || r.Grade != GradeNearCertain && r.Grade != GradeLikely {
			t.Fatalf("%s: %+v", out, r)
		}
	}
	// The rule needs the real age, so however well it fits the grade stops at Plausible.
	if r := ruleNamed(t, c, "metabolic age (years)"); r.Grade != GradePlausible || !strings.Contains(r.Formula, "·age") {
		t.Fatalf("metabolic age: %+v", r)
	}
	// The months measure the readings against their own formulas.
	res := got.Months[0].Residuals
	if res.Bone.N == 0 || res.BMR.N == 0 || res.Visceral.N == 0 || math.Abs(res.Bone.Mean) > 0.01 {
		t.Fatalf("residuals: %+v", res)
	}
}

func TestABodyPlusHasNoWaterSplitAndItsMuscleSitsAConstantBelow(t *testing.T) {
	for _, tc := range []struct {
		name   string
		offset float64
		want   string
	}{
		{"below", -0.015, "FFM − bone − 0.01"},
		{"above", 0.015, "FFM − bone + 0.01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pts := bodyScan(60, "Body+", "0.0.0.3", time.Date(2024, 1, 1, 8, 0, 0, 0, time.UTC), scanFormulas{boneSlope: 0.0454, boneConst: 0.265, muscleOffset: tc.offset})
			for i := range pts {
				pts[i].ECWKg, pts[i].ICWKg, pts[i].BMR, pts[i].VisceralIndex, pts[i].MetabolicAge = 0, 0, 0, 0, 0
				pts[i].SegFFMKg, pts[i].SegFMKg, pts[i].SegMuscleKg = 0, 0, 0
			}
			c := FitWithingsModel(pts).Combinations[0]
			var muscle []WithingsRule
			for _, r := range c.Rules {
				if r.Output == "muscle (kg)" {
					muscle = append(muscle, r)
				}
			}
			if len(muscle) != 2 || muscle[0].Grade != GradeNotHolding || !strings.HasPrefix(muscle[1].Formula, tc.want) || muscle[1].Grade != GradeNearCertain {
				t.Fatalf("muscle: %+v", muscle)
			}
			if r := ruleNamed(t, c, "FFM (kg)"); !strings.Contains(r.Formula, "·TBW") || strings.Contains(r.Formula, "ECW") {
				t.Fatalf("a Body+ has only the total water: %+v", r)
			}
			for _, r := range c.Rules {
				if strings.Contains(r.Output, "BMR") || strings.Contains(r.Output, "segments") || strings.Contains(r.Output, "metabolic") || r.Output == "total water (kg)" {
					t.Fatalf("a rule without its values: %+v", r)
				}
			}
		})
	}
}

func TestEachScaleAndAlgorithmVersionGetsItsOwnChainInOrderOfAppearance(t *testing.T) {
	d := func(m int) time.Time { return time.Date(2026, time.Month(m), 1, 8, 0, 0, 0, time.UTC) }
	// The later combination comes first in the input; the order is the one in which they started.
	pts := append(bodyScan(20, "Body Scan", "13.3.1.0", d(3), steadyScan), bodyScan(20, "Body Scan", "13.3.0.0", d(1), scanFormulas{boneSlope: 0.05, boneConst: 0.1})...)
	pts = append(pts, bodyScan(8, "", "", d(2), steadyScan)...)
	got := FitWithingsModel(pts).Combinations
	if len(got) != 3 || got[0].Algo != "13.3.0.0" || got[1].Device != "" || got[1].Readings != 8 || got[2].Algo != "13.3.1.0" {
		t.Fatalf("combinations: %+v", got)
	}
	// Each has its own bone line, so each is as good as the other.
	for _, i := range []int{0, 2} {
		if r := ruleNamed(t, got[i], "bone (kg)"); r.Grade != GradeNearCertain && r.Grade != GradeLikely {
			t.Fatalf("combination %d: %+v", i, r)
		}
	}
}

func TestRulesNeedEnoughReadingsAndHeldOutAndCVNeedMoreThanTheFit(t *testing.T) {
	start := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		n          int
		ffm, bone  bool // a fit exists
		boneHeld   bool
		ffmHeld    bool
		cv         bool
		identities bool
	}{
		{2, false, false, false, false, false, false},
		{3, false, false, false, false, false, true},
		{5, false, true, false, false, false, true}, // bone: 2 inputs of the constant make 4 rows enough
		{7, true, true, false, false, false, true},  // FFM has 3 inputs: 6 rows
		{8, true, true, true, false, false, true},   // half of 8 is 4: enough for bone only
		{10, true, true, true, false, true, true},   // a half of 5 is too small for FFM; the four fifths are not
		{20, true, true, true, true, true, true},
	} {
		c := FitWithingsModel(bodyScan(tc.n, "Body Scan", "1", start, steadyScan)).Combinations[0]
		has := func(out string) (WithingsRule, bool) {
			for _, r := range c.Rules {
				if r.Output == out {
					return r, true
				}
			}
			return WithingsRule{}, false
		}
		if _, ok := has("fat mass (kg)"); ok != tc.identities {
			t.Fatalf("n=%d: identity present %v", tc.n, ok)
		}
		if r, ok := has("FFM (kg)"); ok != tc.ffm || (ok && ((r.HeldOut != nil) != tc.ffmHeld || (r.CV != nil) != (tc.n >= 10))) {
			t.Fatalf("n=%d: FFM %+v", tc.n, r)
		}
		if r, ok := has("bone (kg)"); ok != tc.bone || (ok && ((r.HeldOut != nil) != tc.boneHeld || (r.CV != nil) != (tc.n >= 10))) {
			t.Fatalf("n=%d: bone %+v", tc.n, r)
		}
	}
}

func TestTheGradesFollowTheNoiseFloorAndAnIdentityThatDoesNotHoldSaysSo(t *testing.T) {
	floor := 0.01 / math.Sqrt(12) // one rounded number
	errs := func(scale float64) []float64 {
		out := make([]float64, 40)
		for i := range out {
			out[i] = scale * floor * math.Sin(float64(i)*1.3) * math.Sqrt2
		}
		return out
	}
	f := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		name     string
		errs     []float64
		fitted   bool
		capped   bool
		held, cv *float64
		want     string
	}{
		{"an exact rule at the floor", errs(1), false, false, nil, nil, GradeNearCertain},
		{"an exact rule a few floors off", errs(3), false, false, nil, nil, GradeLikely},
		{"an exact rule far off but within a step", errs(2.6), false, false, nil, nil, GradeLikely},
		{"a fitted line that holds out", errs(1), true, false, f(floor), f(floor), GradeNearCertain},
		{"a fitted line whose held-out error is above 1.5 floors", errs(1), true, false, f(3 * floor), f(floor), GradeLikely},
		{"a line that curves", errs(1), true, false, f(30 * floor), f(20 * floor), GradePlausible},
		{"a line that does not generalise", errs(1), true, false, f(100 * floor), f(20 * floor), GradeSpeculative},
		{"capped at Plausible", errs(1), true, true, f(floor), f(floor), GradePlausible},
		{"capped does not lift a bad grade", errs(1), true, true, f(100 * floor), f(20 * floor), GradeSpeculative},
		{"a max above two steps is not near certain", append(errs(0.5), 0.05), false, false, nil, nil, GradeLikely},
		{"an identity with an offset does not hold", func() []float64 {
			out := errs(1)
			for i := range out {
				out[i] += 0.02
			}
			return out
		}(), false, false, nil, nil, GradeNotHolding},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ruleOf("x", "y", 0.01, 1, tc.errs, tc.fitted, tc.capped, tc.held, tc.cv)
			if r.Grade != tc.want {
				t.Fatalf("grade %q, want %q: %+v", r.Grade, tc.want, r)
			}
			if r.N != len(tc.errs) || r.Step != 0.01 || r.P95 > r.Max || r.WithinStep < 0 || r.WithinStep > 1 {
				t.Fatalf("statistics: %+v", r)
			}
		})
	}
	// A fitted rule is never "does not hold": it is graded by how it holds out.
	if r := ruleOf("x", "y", 0.01, 1, []float64{1, -1, 1, -1}, true, false, nil, nil); r.Grade != GradeSpeculative {
		t.Fatalf("grade: %+v", r)
	}
}

func TestFormulasAreWrittenWithTheirSignsAndFourSignificantDigits(t *testing.T) {
	for _, tc := range []struct {
		fit  WithingsFit
		want string
	}{
		{WithingsFit{Terms: []string{"const", "ecw", "icw", "weight"}, Coef: []float64{-23.31, 4.578, 1.283, -0.40412}}, "4.578·ECW + 1.283·ICW − 0.4041·W − 23.31"},
		{WithingsFit{Terms: []string{"const", "ffm"}, Coef: []float64{0.2591, 0.04604}}, "0.04604·FFM + 0.2591"},
		{WithingsFit{Terms: []string{"const", "bmr", "age"}, Coef: []float64{25, -0.03228, 0.5}}, "−0.03228·BMR + 0.5·age + 25"},
		{WithingsFit{Terms: []string{"const"}, Coef: []float64{-3}}, "−3"},
		{WithingsFit{Terms: []string{"const"}, Coef: []float64{3}}, "3"},
	} {
		if got := formulaText(&tc.fit); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}

func TestTheMetabolicAgeLeavesOutTheAgeWhenAReadingHasNone(t *testing.T) {
	with := []*WithingsPoint{{MetabolicAge: 40, BMR: 1500, WeightKg: 70, AgeYears: 40}}
	without := []*WithingsPoint{{MetabolicAge: 40, BMR: 1500, WeightKg: 70}, {MetabolicAge: 40, BMR: 1500, WeightKg: 70, AgeYears: 41}}
	if got := metabolicAgeInputs(with); len(got) != 3 || got[2] != "age" {
		t.Fatalf("inputs: %v", got)
	}
	if got := metabolicAgeInputs(without); len(got) != 2 {
		t.Fatalf("inputs: %v", got)
	}
}

func TestTheResidualsSkipWhatTheirFormulaCannotJudge(t *testing.T) {
	start := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	pts := bodyScan(30, "Body Scan", "1", start, steadyScan)
	pts[0].BoneKg = 0 // no bone, so no residual
	pts[1].FFMKg = 0  // a bone without the FFM its line needs
	// A scale with too few readings to have a line at all.
	pts = append(pts, WithingsPoint{At: start, Device: "Other", Algo: "1", BoneKg: 3, FFMKg: 60})
	got := FitWithingsModel(pts)
	if res := got.Months[0].Residuals; res.Bone.N != 28 {
		t.Fatalf("bone residuals: %+v", res.Bone)
	}
}

func TestSegmentSumsNeedAllFiveSegments(t *testing.T) {
	v := map[string]float64{
		"fat_mass_right_arm_kg": 0.5, "fat_mass_left_arm_kg": 0.5, "fat_mass_right_leg_kg": 1.5, "fat_mass_left_leg_kg": 1.5, "fat_mass_trunk_kg": 4,
		"muscle_mass_right_arm_kg": 3,
	}
	if got := segmentSum(v, "fat_mass"); math.Abs(got-8) > 1e-9 {
		t.Fatalf("sum: %v", got)
	}
	if got := segmentSum(v, "muscle_mass"); got != 0 {
		t.Fatalf("one segment is not enough: %v", got)
	}
	delete(v, "fat_mass_trunk_kg")
	if got := segmentSum(v, "fat_mass"); got != 0 {
		t.Fatalf("a missing segment gives no sum: %v", got)
	}
}

func TestPointsTakeTheBodyScanValuesByTheirKeys(t *testing.T) {
	p := WithingsPointFromValues(time.Time{}, map[string]float64{
		"fat_ratio_pct": 15.5, "basal_metabolic_rate": 1700, "visceral_fat_index": 2.2, "metabolic_age": 33,
		"fat_free_mass_right_arm_kg": 3, "fat_free_mass_left_arm_kg": 3, "fat_free_mass_right_leg_kg": 9, "fat_free_mass_left_leg_kg": 9, "fat_free_mass_trunk_kg": 30,
	}, 0, 0, 0)
	if p.FatPct != 15.5 || p.BMR != 1700 || p.VisceralIndex != 2.2 || p.MetabolicAge != 33 || p.SegFFMKg != 54 || p.SegFMKg != 0 {
		t.Fatalf("point: %+v", p)
	}
}

func TestTheDesignKeepsOnlyRowsWithEveryInputAndPredictsByName(t *testing.T) {
	rows := []*WithingsPoint{{FFMKg: 60, WeightKg: 70, TBWKg: 40}, {FFMKg: 61, WeightKg: 0, TBWKg: 41}, {FFMKg: 0, WeightKg: 72, TBWKg: 42}, {FFMKg: 62, WeightKg: 73, TBWKg: 43}}
	d := newDesign(rows, ffmOf, []string{"weight", "tbw"})
	if len(d.y) != 2 || d.y[1] != 62 || d.cols[0][1] != 73 || d.cols[1][0] != 40 {
		t.Fatalf("design: %+v", d)
	}
	sub := d.take([]int{1})
	if len(sub.y) != 1 || sub.cols[0][0] != 73 {
		t.Fatalf("subset: %+v", sub)
	}
	f := &WithingsFit{Terms: []string{"const", "tbw"}, Coef: []float64{1, 2}}
	if got := d.predict(f, 1); got != 1+2*43 {
		t.Fatalf("predict: %v", got)
	}
}
