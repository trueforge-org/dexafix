package estimate

// Statistics for the backtest of the calibration methods (idea 12 of docs/developer/08-calibration-ideas.md):
// the error of a change, its concordance, a Bland–Altman summary and the coverage of a band. They
// are test code: a method is judged with them, nothing in production calls them.

import (
	"math"
	"testing"
)

// pair is an estimate and its reference: the truth in a fake world, a DEXA scan in a real one.
type pair struct{ est, ref float64 }

// maeOf is the mean absolute error of the pairs, NaN when there are none.
func maeOf(ps []pair) float64 {
	if len(ps) == 0 {
		return math.NaN()
	}
	sum := 0.0
	for _, p := range ps {
		sum += math.Abs(p.est - p.ref)
	}
	return sum / float64(len(ps))
}

func meansOf(ps []pair) (e, r float64) {
	for _, p := range ps {
		e += p.est
		r += p.ref
	}
	n := float64(len(ps))
	return e / n, r / n
}

// linCCC is Lin's concordance correlation coefficient: 1 when the estimates equal the references,
// lower for noise, a shift or a wrong scale. NaN for fewer than 3 pairs or no spread at all.
func linCCC(ps []pair) float64 {
	if len(ps) < 3 {
		return math.NaN()
	}
	me, mr := meansOf(ps)
	var ve, vr, cov float64
	for _, p := range ps {
		ve += (p.est - me) * (p.est - me)
		vr += (p.ref - mr) * (p.ref - mr)
		cov += (p.est - me) * (p.ref - mr)
	}
	n := float64(len(ps))
	ve, vr, cov = ve/n, vr/n, cov/n
	den := ve + vr + (me-mr)*(me-mr)
	if den == 0 {
		return math.NaN()
	}
	return 2 * cov / den
}

// signAgreement is the share of the pairs whose reference is larger than minAbs (in either
// direction) and whose estimate has the same sign. NaN when no pair qualifies.
func signAgreement(ps []pair, minAbs float64) float64 {
	hit, n := 0, 0
	for _, p := range ps {
		if math.Abs(p.ref) <= minAbs {
			continue
		}
		n++
		if p.est*p.ref > 0 {
			hit++
		}
	}
	if n == 0 {
		return math.NaN()
	}
	return float64(hit) / float64(n)
}

// baSummary is a Bland–Altman summary of estimate − reference: the mean bias, the limits of
// agreement (bias ± 1.96 sd) and the slope of the difference against the mean of the two, which is
// the proportional bias that a mean error hides.
type baSummary struct {
	bias, sd, loaLo, loaHi, slope float64
	n                             int
}

func blandAltman(ps []pair) baSummary {
	s := baSummary{bias: math.NaN(), sd: math.NaN(), loaLo: math.NaN(), loaHi: math.NaN(), slope: math.NaN(), n: len(ps)}
	if len(ps) < 2 {
		return s
	}
	n := float64(len(ps))
	var mb, mm float64
	for _, p := range ps {
		mb += p.est - p.ref
		mm += (p.est + p.ref) / 2
	}
	mb, mm = mb/n, mm/n
	var ss, sxy, sxx float64
	for _, p := range ps {
		d, x := p.est-p.ref, (p.est+p.ref)/2
		ss += (d - mb) * (d - mb)
		sxy += (x - mm) * (d - mb)
		sxx += (x - mm) * (x - mm)
	}
	s.bias, s.sd = mb, math.Sqrt(ss/(n-1))
	s.loaLo, s.loaHi = s.bias-1.96*s.sd, s.bias+1.96*s.sd
	if sxx > 1e-12 {
		s.slope = sxy / sxx
	}
	return s
}

// band is an estimate with the 68 % and 95 % bands a method gives, and the value it is judged against.
type band struct{ est, lo68, hi68, lo95, hi95, ref float64 }

// coverage is the share of the references inside the 68 % and the 95 % bands. A band that is too
// narrow is worse than none, so these should be near 0.68 and 0.95. NaN when there are no bands.
func coverage(bs []band) (c68, c95 float64) {
	if len(bs) == 0 {
		return math.NaN(), math.NaN()
	}
	var in68, in95 int
	for _, b := range bs {
		if b.ref >= b.lo68 && b.ref <= b.hi68 {
			in68++
		}
		if b.ref >= b.lo95 && b.ref <= b.hi95 {
			in95++
		}
	}
	n := float64(len(bs))
	return float64(in68) / n, float64(in95) / n
}

func TestStatsMAEOfPairs(t *testing.T) {
	if got := maeOf([]pair{{1, 0}, {0, 3}, {2, 2}}); math.Abs(got-4.0/3) > 1e-12 {
		t.Errorf("mae = %v, want 4/3", got)
	}
	if got := maeOf(nil); !math.IsNaN(got) {
		t.Errorf("mae of nothing = %v, want NaN", got)
	}
}

func TestStatsConcordanceIsOneForEqualAndLowerForAShiftOrAReversal(t *testing.T) {
	ref := []float64{-2, -1, 0, 1, 3}
	mk := func(f func(float64) float64) []pair {
		ps := make([]pair, len(ref))
		for i, r := range ref {
			ps[i] = pair{f(r), r}
		}
		return ps
	}
	for _, tc := range []struct {
		name     string
		ps       []pair
		min, max float64
	}{
		{"equal", mk(func(r float64) float64 { return r }), 1 - 1e-12, 1 + 1e-12},
		{"shifted", mk(func(r float64) float64 { return r + 2 }), 0, 0.99},
		{"reversed", mk(func(r float64) float64 { return -r }), -1 - 1e-12, -0.5},
	} {
		if got := linCCC(tc.ps); got < tc.min || got > tc.max {
			t.Errorf("%s: concordance = %v, want within [%v, %v]", tc.name, got, tc.min, tc.max)
		}
	}
	for name, ps := range map[string][]pair{
		"too few":  {{1, 1}, {2, 2}},
		"no range": {{1, 1}, {1, 1}, {1, 1}},
	} {
		if got := linCCC(ps); !math.IsNaN(got) {
			t.Errorf("%s: concordance = %v, want NaN", name, got)
		}
	}
}

func TestStatsSignAgreementCountsOnlyChangesAboveTheThreshold(t *testing.T) {
	ps := []pair{{1, 2}, {-1, 2}, {-3, -1}, {5, 0.2}, {-5, -0.2}}
	if got := signAgreement(ps, 0.5); math.Abs(got-2.0/3) > 1e-12 {
		t.Errorf("sign agreement = %v, want 2/3 (the two changes of 0.2 do not count)", got)
	}
	if got := signAgreement(ps, 10); !math.IsNaN(got) {
		t.Errorf("sign agreement with nothing above the threshold = %v, want NaN", got)
	}
}

func TestStatsBlandAltmanFindsBiasLimitsAndProportionalBias(t *testing.T) {
	ref := []float64{10, 15, 20, 25, 30}
	shifted, scaled := make([]pair, len(ref)), make([]pair, len(ref))
	for i, r := range ref {
		shifted[i] = pair{r + 1, r}
		scaled[i] = pair{1.2 * r, r}
	}
	a := blandAltman(shifted)
	if math.Abs(a.bias-1) > 1e-12 || a.sd > 1e-12 || math.Abs(a.slope) > 1e-12 || a.n != 5 {
		t.Errorf("a constant shift: %+v, want bias 1, sd 0, slope 0", a)
	}
	if math.Abs(a.loaLo-1) > 1e-12 || math.Abs(a.loaHi-1) > 1e-12 {
		t.Errorf("a constant shift has no spread, so the limits are the bias: %+v", a)
	}
	b := blandAltman(scaled)
	if b.slope <= 0.1 || b.bias <= 0 {
		t.Errorf("an estimate 20 %% too high: %+v, want a positive bias and slope", b)
	}
	if !(b.loaLo < b.bias && b.bias < b.loaHi) {
		t.Errorf("the bias is not inside its limits: %+v", b)
	}
	for name, ps := range map[string][]pair{"none": nil, "one": {{1, 2}}} {
		if got := blandAltman(ps); !math.IsNaN(got.bias) || !math.IsNaN(got.slope) {
			t.Errorf("%s: %+v, want NaN", name, got)
		}
	}
	if got := blandAltman([]pair{{2, 2}, {2, 2}}); !math.IsNaN(got.slope) || got.bias != 0 {
		t.Errorf("no spread in the means: %+v, want a bias of 0 and no slope", got)
	}
}

func TestStatsCoverageIsTheShareOfReferencesInsideTheBands(t *testing.T) {
	bs := []band{
		{ref: 0, lo68: -1, hi68: 1, lo95: -2, hi95: 2},     // both
		{ref: 1.5, lo68: -1, hi68: 1, lo95: -2, hi95: 2},   // 95 % only
		{ref: -1.5, lo68: -1, hi68: 1, lo95: -2, hi95: 2},  // 95 % only
		{ref: 5, lo68: -1, hi68: 1, lo95: -2, hi95: 2},     // neither
		{ref: 1, lo68: -1, hi68: 1, lo95: -2, hi95: 2},     // on the edge counts
		{ref: -2, lo68: -1, hi68: 1, lo95: -2, hi95: 2},    // on the edge counts
		{ref: 0.5, lo68: -1, hi68: 1, lo95: -2, hi95: 2},   // both
		{ref: -0.5, lo68: -1, hi68: 1, lo95: -2, hi95: 2},  // both
	}
	c68, c95 := coverage(bs)
	if math.Abs(c68-4.0/8) > 1e-12 || math.Abs(c95-7.0/8) > 1e-12 {
		t.Errorf("coverage = %v and %v, want 4/8 and 7/8", c68, c95)
	}
	if a, b := coverage(nil); !math.IsNaN(a) || !math.IsNaN(b) {
		t.Errorf("coverage of nothing = %v and %v, want NaN", a, b)
	}
}
