package estimate

import (
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestInverseSPDInvertsAMatrixAndSurvivesOneThatIsNotPositiveDefinite(t *testing.T) {
	a := []float64{4, 2, 0.5, 2, 3, 1, 0.5, 1, 2}
	inv := inverseSPD(a, 3)
	prod := make([]float64, 9)
	matMul(a, inv, prod, 3)
	for i := range prod {
		want := 0.0
		if i%4 == 0 {
			want = 1
		}
		if math.Abs(prod[i]-want) > 1e-12 {
			t.Fatalf("a·a⁻¹ entry %d is %v, want %v", i, prod[i], want)
		}
	}
	for _, v := range inverseSPD([]float64{1, 2, 2, 1}, 2) { // eigenvalue −1: rounding-sized pivots are lifted
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("a matrix that is not positive definite gave %v", v)
		}
	}
}

func TestMatrixProductsHaveTheRightOrientation(t *testing.T) {
	a := []float64{1, 2, 3, 4}
	b := []float64{0, 1, 1, 0}
	out := make([]float64, 4)
	matMul(a, b, out, 2)
	if want := []float64{2, 1, 4, 3}; !reflect.DeepEqual(out, want) {
		t.Errorf("a·b = %v, want %v", out, want)
	}
	matMulT(a, []float64{5, 6, 7, 8}, out, 2)
	if want := []float64{17, 23, 39, 53}; !reflect.DeepEqual(out, want) {
		t.Errorf("a·bᵀ = %v, want %v", out, want)
	}
}

// oneState is a filter of the share alone (no scale group), observed with noise variance r on every day.
func oneState(days int, r float64) *shareFilter {
	var obs []shareObs
	for i := 0; i < days; i++ {
		obs = append(obs, shareObs{day: i, y: 0.8, ri: 0})
	}
	return newShareFilter(obs, 0, days, 0.8)
}

func TestTheFilterReachesTheSteadyStateOfARandomWalkInNoise(t *testing.T) {
	const q, r = 4e-6, 2e-5
	f := oneState(400, r)
	f.filter([]float64{q}, []float64{r})
	// The steady state of the predicted variance solves p² − q·p − q·r = 0.
	pred := (q + math.Sqrt(q*q+4*q*r)) / 2
	want := pred * r / (pred + r)
	if got := f.pf[399]; math.Abs(got-want) > 1e-3*want {
		t.Errorf("filtered variance %v, closed form %v", got, want)
	}
	f.smooth()
	if mid, end := f.ps[200], f.pf[200]; !(mid < end) {
		t.Errorf("the smoother should know more than the filter: %v against %v", mid, end)
	}
}

func TestWithoutObservationsTheVarianceGrowsByTheProcessVarianceEveryDay(t *testing.T) {
	const q = 1e-6
	f := newShareFilter([]shareObs{{day: 0, y: 0.8, ri: 0}}, 0, 11, 0.8)
	f.filter([]float64{q}, []float64{1e-4})
	f.smooth()
	for i := 1; i < 11; i++ {
		if got, want := f.pf[i]-f.pf[i-1], q; math.Abs(got-want) > 1e-15 {
			t.Fatalf("day %d: the variance grew by %v, want %v", i, got, want)
		}
	}
	if f.xs[10] != f.xf[10] || f.xs[5] != f.xf[0] {
		t.Errorf("with one observation the smoothed mean is the filtered one: %v %v %v", f.xs[10], f.xs[5], f.xf[0])
	}
}

// simulate makes observations of a true share that moves as a random walk (drift sd per day), read by
// groups with the given bias and noise, and by scans on the given days.
func simulate(days int, drift float64, biases []float64, noise float64, scanDays []int, seed uint64) (obs []shareObs, truth []float64) {
	rng := rand.New(rand.NewPCG(seed, 1))
	s := 0.8
	k := len(biases)
	scan := map[int]bool{}
	for _, d := range scanDays {
		scan[d] = true
	}
	for d := 0; d < days; d++ {
		s += rng.NormFloat64() * drift
		truth = append(truth, s)
		for g, b := range biases {
			if (d+g)%2 == 0 { // every group reads every other day
				obs = append(obs, shareObs{day: d, y: s + b + rng.NormFloat64()*noise, ri: g, bi: g + 1, hb: 1})
			}
		}
		if scan[d] {
			obs = append(obs, shareObs{day: d, y: s + rng.NormFloat64()*smootherDexaNoise/3, ri: k})
		}
	}
	return obs, truth
}

func TestTheScansPinDownTheBiasOfEveryScale(t *testing.T) {
	biases := []float64{0.03, -0.02}
	obs, truth := simulate(500, 0.0005, biases, 0.003, []int{20, 150, 300, 450}, 1)
	fit := fitShare(obs, 2, 500, 0.8)
	for g, b := range biases {
		if math.Abs(fit.bias[g]-b) > 0.006 {
			t.Errorf("group %d: bias %.4f, truth %.4f", g, fit.bias[g], b)
		}
		if !(fit.biasSD[g] > 0 && fit.biasSD[g] < 0.02) {
			t.Errorf("group %d: bias sd %v", g, fit.biasSD[g])
		}
	}
	var sum float64
	for d, s := range truth {
		sum += math.Abs(fit.mean[d] - s)
	}
	if mae := sum / 500; mae > 0.004 {
		t.Errorf("the share is off by %.4f on average, more than 0.4 points of body fat", mae)
	}
}

func TestEMFindsTheNoiseAndTheDriftOfTheData(t *testing.T) {
	var scans []int
	for d := 50; d < 1500; d += 75 {
		scans = append(scans, d)
	}
	obs, _ := simulate(1500, 0.0008, []float64{0.02}, 0.006, scans, 2)
	fit := fitShare(obs, 1, 1500, 0.8)
	// With a scan every 75 days both are well determined; the noise of a reading is the better of the two.
	if math.Abs(fit.noise[0]-0.006) > 0.0006 {
		t.Errorf("noise sd %.4f, truth 0.006", fit.noise[0])
	}
	if math.Abs(fit.shareDrift-0.0008) > 0.0003 {
		t.Errorf("share drift %.5f, truth 0.0008", fit.shareDrift)
	}
	if fit.iterations < 3 || fit.iterations > 3*smootherMaxCycles {
		t.Errorf("EM ran %d rounds", fit.iterations)
	}
}

func TestAShortHistoryKeepsTheDefaults(t *testing.T) {
	obs, _ := simulate(8, smootherShareDrift, []float64{0}, smootherScaleNoise, nil, 3)
	fit := fitShare(obs, 1, 8, 0.8)
	if math.Abs(fit.noise[0]-smootherScaleNoise) > 0.3*smootherScaleNoise || math.Abs(fit.shareDrift-smootherShareDrift) > 0.3*smootherShareDrift {
		t.Errorf("a week of data moved the noise to %.4f and the drift to %.5f; defaults %.4f and %.5f", fit.noise[0], fit.shareDrift, smootherScaleNoise, smootherShareDrift)
	}
	// One day has no step to learn from at all.
	one := fitShare([]shareObs{{day: 0, y: 0.8, ri: 0, bi: 1, hb: 1}}, 1, 1, 0.8)
	if math.Abs(one.shareDrift-smootherShareDrift) > 1e-12 || one.mean[0] != 0.8 {
		t.Errorf("one day: drift %v, mean %v", one.shareDrift, one.mean[0])
	}
}

// bfReading is a reading of weight and body fat %.
func bfReading(day time.Time, hour int, weight, bf float64) models.ScaleReading {
	return models.ScaleReading{MeasuredAt: day.Add(time.Duration(hour) * time.Hour), WeightKg: f(weight), FatRatioPct: f(bf), Method: models.MethodScale}
}

// scanOf is a DEXA scan of a body with the given weight and body fat % (bone 3 kg).
func scanOf(id int64, day time.Time, weight, bf float64) models.DexaScan {
	fm := weight * bf / 100
	return models.DexaScan{ID: id, MeasuredAt: day, WeightKg: f(weight), FatRatioPct: f(bf), FatMassKg: f(fm), FatFreeMassKg: f(weight - fm), BoneMassKg: f(3), LeanMassKg: f(weight - fm - 3)}
}

// steadyWorld is 120 days of a scale that reads 20 % body fat (with a small wiggle) at 80 kg, where
// DEXA says 23 % on day 60.
func steadyWorld() ([]models.DexaScan, []models.ScaleReading) {
	var rs []models.ScaleReading
	for i := 0; i < 120; i++ {
		rs = append(rs, bfReading(d(1, 1).AddDate(0, 0, i), 7, 80, 20+0.3*math.Sin(float64(i)*1.7)))
	}
	return []models.DexaScan{scanOf(1, d(1, 1).AddDate(0, 0, 60), 80, 23)}, rs
}

func TestTheSmootherMovesTheScaleToDexaAndSaysHowSureItIs(t *testing.T) {
	scans, rs := steadyWorld()
	off := Compute(scans, rs, Options{Today: d(1, 1).AddDate(0, 0, 119)})
	on := Compute(scans, rs, Options{Today: d(1, 1).AddDate(0, 0, 119), Kalman: true})
	if off.Smoother != nil || off.Days[0].Values[ffmKey].SD != nil {
		t.Fatalf("the smoother is off but left something: %+v", off.Smoother)
	}
	if on.Smoother == nil || on.Smoother.Scans != 1 || len(on.Smoother.Groups) != 1 {
		t.Fatalf("smoother: %+v", on.Smoother)
	}
	if g := on.Smoother.Groups[0]; math.Abs(g.Bias-0.03) > 0.006 || g.Method != models.MethodScale || g.Readings != 120 || !(g.Noise > 0) {
		t.Errorf("the scale reads 3 points of body fat low, that is a bias of +0.03: %+v", g)
	}
	// Far from the scan the estimate is the scale plus what the scan taught.
	for _, day := range []time.Time{d(1, 1).AddDate(0, 0, 10), d(1, 1).AddDate(0, 0, 110)} {
		v := find(t, on, day).Values
		if bf := v["fat_ratio_pct"]; math.Abs(bf.V-23) > 0.8 || bf.SD == nil || !(*bf.SD > 0) {
			t.Errorf("%v: body fat %+v, want about 23 with an sd", day, bf)
		}
		ffm := v[ffmKey]
		if !ffm.Corrected || ffm.SD == nil || math.Abs(*ffm.SD-80*(*v["fat_ratio_pct"].SD)/100) > 1e-9 {
			t.Errorf("%v: fat-free mass %+v, fat %+v: the sds should agree (kg and points)", day, ffm, v["fat_ratio_pct"])
		}
		if fm := v["fat_mass_kg"]; fm.SD == nil || *fm.SD != *ffm.SD || math.Abs(fm.V+ffm.V-80) > 1e-9 {
			t.Errorf("%v: fat mass %+v with fat-free mass %+v", day, fm, ffm)
		}
		if lean := v["lean_mass_kg"]; lean.SD != nil && !(*lean.SD > 0) {
			t.Errorf("%v: lean mass %+v", day, lean)
		}
	}
	// The scan is a measurement: on its day the estimate is near it, not exactly it, and the scan keeps its own value.
	scanDay := find(t, on, d(1, 1).AddDate(0, 0, 60)).Values
	bf := scanDay["fat_ratio_pct"]
	if bf.Origin != OriginDexa || bf.Scan == nil || *bf.Scan != 23 || bf.V == 23 || math.Abs(bf.V-23) > 0.8 {
		t.Errorf("scan day body fat: %+v", bf)
	}
	for _, key := range []string{ffmKey, "fat_mass_kg"} {
		if v := scanDay[key]; v.Origin != OriginDexa || v.Scan == nil {
			t.Errorf("scan day %s: %+v", key, v)
		}
	}
	if w := scanDay["weight_kg"]; w.Scan != nil || w.V != 80 || w.Origin != OriginDexa {
		t.Errorf("the weight of a scan day stays the scan's own: %+v", w)
	}
	if bone := scanDay["bone_mass_kg"]; bone.Scan != nil || bone.V != 3 {
		t.Errorf("bone mass is the scan's: %+v", bone)
	}
	// The uncertainty is smallest around the scan and grows away from it.
	near, far := *find(t, on, d(1, 1).AddDate(0, 0, 61)).Values["fat_ratio_pct"].SD, *find(t, on, d(1, 1).AddDate(0, 0, 119)).Values["fat_ratio_pct"].SD
	if !(near < far) {
		t.Errorf("sd next to the scan %.3f, 58 days later %.3f", near, far)
	}
	// Without a scan the estimate is the scale.
	bare := Compute(nil, rs, Options{Today: d(1, 1).AddDate(0, 0, 119), Kalman: true})
	if v := find(t, bare, d(1, 1).AddDate(0, 0, 100)).Values["fat_ratio_pct"]; math.Abs(v.V-20) > 0.5 || v.SD == nil {
		t.Errorf("no scan: %+v", v)
	}
	if v := find(t, bare, d(1, 1).AddDate(0, 0, 100)).Values[ffmKey]; v.Corrected {
		t.Errorf("without a scan nothing is corrected: %+v", v)
	}
}

func TestTheSmootherIsDeterministic(t *testing.T) {
	scans, rs := steadyWorld()
	for i := range rs { // a second group, so that the order of a map could matter
		rs = append(rs, models.ScaleReading{MeasuredAt: rs[i].MeasuredAt.Add(time.Hour), WeightKg: f(80), FatRatioPct: f(18), Method: models.MethodScale, AthleteMode: true})
	}
	o := Options{Today: d(1, 1).AddDate(0, 0, 119), Kalman: true}
	first := Compute(scans, rs, o)
	for i := 0; i < 5; i++ {
		if again := Compute(scans, rs, o); !reflect.DeepEqual(first, again) {
			t.Fatal("two runs on the same data differ")
		}
	}
	if len(first.Smoother.Groups) != 2 || first.Smoother.Groups[0].AthleteMode || !first.Smoother.Groups[1].AthleteMode {
		t.Errorf("the groups are in a fixed order: %+v", first.Smoother.Groups)
	}
}

func TestTheSmootherLeavesAScanWithoutReadingsAlone(t *testing.T) {
	r := Compute([]models.DexaScan{scanOf(1, d(2, 1), 80, 23)}, nil, Options{Kalman: true})
	if r.Smoother == nil || len(r.Smoother.Groups) != 0 || r.Smoother.Scans != 1 {
		t.Fatalf("smoother: %+v", r.Smoother)
	}
	v := find(t, r, d(2, 1)).Values["fat_ratio_pct"]
	if v.V != 23 || v.Origin != OriginDexa || v.SD != nil || v.Scan != nil {
		t.Errorf("a scan with nothing to smooth is its own value: %+v", v)
	}
	if none := Compute(nil, nil, Options{Kalman: true}); none.Smoother != nil || len(none.Days) != 0 {
		t.Errorf("nothing in, something out: %+v", none)
	}
}

func TestTheScanIsComparedWithTheReadingNearestToItsTime(t *testing.T) {
	scans, rs := steadyWorld()
	day := d(1, 1).AddDate(0, 0, 60)
	// An evening reading that reads body fat 3 points higher than the morning's: paired with the scan
	// done at 18:00 it is the better comparison.
	rs = append(rs, bfReading(day, 18, 80, 23))
	at := day.Add(18 * time.Hour)
	scans[0].TakenAt = &at
	paired := Compute(scans, rs, Options{Today: day.AddDate(0, 0, 59), Kalman: true})
	unpaired := Compute([]models.DexaScan{scanOf(1, day, 80, 23)}, rs, Options{Today: day.AddDate(0, 0, 59), Kalman: true})
	if a, b := paired.Smoother.Groups[0].Bias, unpaired.Smoother.Groups[0].Bias; a >= b-0.0005 {
		t.Errorf("the paired bias is %.4f, the unpaired %.4f: the evening reading is 3 points closer to the scan", a, b)
	}
	// A scan time with no reading near it keeps the morning reading.
	late := day.Add(23 * time.Hour)
	scans[0].TakenAt = &late
	if got := Compute(scans, rs[:120], Options{Today: day.AddDate(0, 0, 59), Kalman: true}); got.Smoother == nil || math.Abs(got.Smoother.Groups[0].Bias-0.03) > 0.006 {
		t.Errorf("no reading near the scan: %+v", got.Smoother)
	}
}

func TestTheSmootherFallsBackWhereItHasNoShare(t *testing.T) {
	scans, rs := steadyWorld()
	// A fat-free mass without a weight can give no share. Before the other readings it is shown as the scale said.
	lone := models.ScaleReading{MeasuredAt: d(1, 1).AddDate(0, 0, -5).Add(7 * time.Hour), FatFreeMassKg: f(64), Method: models.MethodScale}
	r := Compute(scans, append([]models.ScaleReading{lone}, rs...), Options{Today: d(1, 1).AddDate(0, 0, 119), Kalman: true})
	if v := find(t, r, d(1, 1).AddDate(0, 0, -5)).Values[ffmKey]; v.V != 64 || v.SD != nil || v.Corrected {
		t.Errorf("no share on that day: %+v", v)
	}
	// A scan before the first weight: the days up to the weight have a share but no weight to apply it to.
	early := scanOf(2, d(1, 1).AddDate(0, 0, -20), 80, 23)
	r = Compute([]models.DexaScan{early}, []models.ScaleReading{scaleM(d(1, 1).AddDate(0, 0, -10), 62), bfReading(d(1, 1), 7, 80, 20), bfReading(d(1, 1).AddDate(0, 0, 3), 7, 80, 20)}, Options{Kalman: true})
	if v := find(t, r, d(1, 1).AddDate(0, 0, -10)).Values[ffmKey]; v.V != 62 || v.SD != nil {
		t.Errorf("no weight on that day: %+v", v)
	}
}

func TestAScanWithoutWeightUsesTheWeightOfItsDayAndAScanWithoutBodyCompositionIsNotAnObservation(t *testing.T) {
	_, rs := steadyWorld()
	day := d(1, 1).AddDate(0, 0, 60)
	noWeight := models.DexaScan{ID: 1, MeasuredAt: day, FatFreeMassKg: f(61.6)} // 80 kg × 77 %
	r := Compute([]models.DexaScan{noWeight}, rs, Options{Kalman: true})
	if r.Smoother == nil || r.Smoother.Scans != 1 || math.Abs(r.Smoother.Groups[0].Bias-0.03) > 0.008 {
		t.Errorf("a scan with a fat-free mass and no weight: %+v", r.Smoother)
	}
	visceral := models.DexaScan{ID: 2, MeasuredAt: day, VisceralFatMassKg: f(0.4)}
	if r = Compute([]models.DexaScan{visceral}, rs, Options{Kalman: true}); r.Smoother.Scans != 0 {
		t.Errorf("a scan without fat-free mass is no observation: %+v", r.Smoother)
	}
	// A scan with lean mass but no bone mass keeps what it can: its own lean mass is not replaced.
	noBone := scanOf(3, day, 80, 23)
	noBone.BoneMassKg = nil
	if r = Compute([]models.DexaScan{noBone}, rs, Options{Kalman: true}); find(t, r, day).Values["lean_mass_kg"].Scan != nil {
		t.Errorf("without bone mass the lean mass cannot be calculated: %+v", find(t, r, day).Values["lean_mass_kg"])
	}
}

func TestTheSmootherLeavesOutWhatTheSeriesLeavesOut(t *testing.T) {
	scans, rs := steadyWorld()
	today := d(1, 1).AddDate(0, 0, 119)
	ancient := bfReading(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC), 7, 80, 30)
	future := bfReading(today.AddDate(0, 0, 30), 7, 80, 30)
	with := Compute(scans, append([]models.ScaleReading{ancient, future}, rs...), Options{Today: today, Kalman: true})
	without := Compute(scans, rs, Options{Today: today, Kalman: true})
	if a, b := with.Smoother.Groups[0].Readings, without.Smoother.Groups[0].Readings; a != b {
		t.Errorf("a reading in 1900 and one next month are not used: %d against %d", a, b)
	}
	// With only such readings there is nothing.
	if r := Compute(nil, []models.ScaleReading{ancient}, Options{Today: today, Kalman: true}); r.Smoother != nil {
		t.Errorf("only an ancient reading: %+v", r.Smoother)
	}
	if r := Compute(nil, []models.ScaleReading{future}, Options{Today: today, Kalman: true}); r.Smoother != nil {
		t.Errorf("only a reading from the future: %+v", r.Smoother)
	}
}

func TestDerivedValuesCarryTheirSD(t *testing.T) {
	if derivedSD(nil, 2) != nil {
		t.Error("no sd in, no sd out")
	}
	if got := derivedSD(f(0.5), 4); got == nil || *got != 2 {
		t.Errorf("derived sd: %v", got)
	}
}

func TestIndicesAndPhysiqueScoreCarryTheSDOfTheirSource(t *testing.T) {
	// 80 kg at 20 % body fat, a share of 0.8 known to 0.02: fat-free mass 64 ± 1.6 kg, fat mass 16 ± 1.6 kg.
	vals := func() map[string]Value {
		return map[string]Value{
			"weight_kg":        {V: 80},
			"fat_free_mass_kg": {V: 64, SD: f(1.6)},
			"fat_mass_kg":      {V: 16, SD: f(1.6)},
			"lean_mass_kg":     {V: 60, SD: f(1.7)},
			"fat_ratio_pct":    {V: 20, SD: f(2)},
		}
	}
	v := vals()
	deriveBodyIndices(v, f(180))
	for key, want := range map[string]float64{"fmi": 1.6 / 3.24, "lmi": 1.7 / 3.24, "ffmi": 1.6 / 3.24} {
		if got := v[key]; got.SD == nil || math.Abs(*got.SD-want) > 1e-9 {
			t.Errorf("%s sd: %+v, want %v", key, got.SD, want)
		}
	}
	if v["bmi"].SD != nil {
		t.Errorf("the weight is exact, so BMI has no sd: %v", *v["bmi"].SD)
	}
	bare := vals()
	bare["fat_free_mass_kg"] = Value{V: 64}
	deriveBodyIndices(bare, f(180))
	if bare["ffmi"].SD != nil {
		t.Errorf("no sd in, no sd out: %v", *bare["ffmi"].SD)
	}

	// The score against a finite difference in the share s: FFMI and body fat % both follow from it.
	score := func(s float64) float64 {
		m := vals()
		m["fat_free_mass_kg"] = Value{V: s * 80}
		m["fat_ratio_pct"] = Value{V: (1 - s) * 100}
		deriveBodyIndices(m, f(180))
		derivePhysiqueScore(m, f(180))
		return m["physique_score"].V
	}
	m := vals()
	m["fat_free_mass_kg"] = Value{V: 64, SD: f(80 * 0.02)}
	m["fat_ratio_pct"] = Value{V: 20, SD: f(2)}
	deriveBodyIndices(m, f(180))
	derivePhysiqueScore(m, f(180))
	got := m["physique_score"]
	want := (score(0.8+1e-6) - score(0.8-1e-6)) / 2e-6 * 0.02
	if got.SD == nil || math.Abs(*got.SD-want) > 1e-4*want {
		t.Errorf("physique score sd: %v, want %v", got.SD, want)
	}
	m["fat_ratio_pct"] = Value{V: 20} // a body fat % without sd (a DEXA value on a day the smoother does not own)
	derivePhysiqueScore(m, f(180))
	if m["physique_score"].SD != nil {
		t.Errorf("one input without sd leaves the score without: %v", *m["physique_score"].SD)
	}
}

func TestTheSmootherReadsAReadingWithoutItsOwnWeightAgainstTheWeightOfTheDay(t *testing.T) {
	scans, rs := steadyWorld()
	// A caliper reads body fat % only: the scale's weight of that day is what its share is taken of.
	// It is another group, with a bias of its own, and the groups come in a fixed order.
	for i := 0; i < 120; i += 3 {
		rs = append(rs, models.ScaleReading{MeasuredAt: rs[i].MeasuredAt.Add(time.Hour), FatRatioPct: f(26), Method: models.MethodCaliper})
	}
	two := scans
	two = append(two, scanOf(2, d(1, 1).AddDate(0, 0, 100), 80, 23.5))
	r := Compute(two, rs, Options{Today: d(1, 1).AddDate(0, 0, 119), Kalman: true})
	if r.Smoother.Scans != 2 || len(r.Smoother.Groups) != 2 || r.Smoother.Groups[0].Method != models.MethodCaliper || r.Smoother.Groups[1].Method != models.MethodScale {
		t.Fatalf("smoother: %+v", r.Smoother)
	}
	if c := r.Smoother.Groups[0]; c.Readings != 40 || math.Abs(c.Bias+0.03) > 0.01 {
		t.Errorf("a caliper that reads 3 points of body fat high has a bias of -0.03: %+v", c)
	}
}

func TestAFatFreeMassAfterTheLastWeightIsShownAsTheScaleSaid(t *testing.T) {
	_, rs := steadyWorld()
	late := models.ScaleReading{MeasuredAt: d(1, 1).AddDate(0, 0, 130).Add(7 * time.Hour), FatFreeMassKg: f(63), Method: models.MethodScale}
	r := Compute(nil, append(rs, late), Options{Kalman: true}) // no today: the grid ends with the last share
	if v := find(t, r, d(1, 1).AddDate(0, 0, 130)).Values[ffmKey]; v.V != 63 || v.SD != nil {
		t.Errorf("no share on that day: %+v", v)
	}
}
