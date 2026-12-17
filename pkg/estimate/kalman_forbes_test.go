package estimate

import (
	"math"
	"testing"
	"time"
)

// denseInverse inverts the dense matrix m (Gauss–Jordan).
func denseInverse(m [][]float64) [][]float64 {
	n := len(m)
	a := make([][]float64, n)
	for i := range a {
		a[i] = append(append([]float64(nil), m[i]...), make([]float64, n)...)
		a[i][n+i] = 1
	}
	for c := 0; c < n; c++ {
		p := c
		for r := c + 1; r < n; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[p][c]) {
				p = r
			}
		}
		a[c], a[p] = a[p], a[c]
		d := a[c][c]
		for j := range a[c] {
			a[c][j] /= d
		}
		for r := 0; r < n; r++ {
			if r != c {
				f := a[r][c]
				for j := range a[r] {
					a[r][j] -= f * a[c][j]
				}
			}
		}
	}
	out := make([][]float64, n)
	for i := range out {
		out[i] = a[i][n:]
	}
	return out
}

// With the Forbes terms the transition changes from day to day. The smoother and the sums EM needs are
// checked against the posterior of the whole history, worked out as one linear-Gaussian system.
func TestForbesSmootherAndEMSumsMatchTheWholeHistoryPosterior(t *testing.T) {
	const days = 6
	obs := []shareObs{{day: 0, y: 0.80, ri: 0, bi: 1, hb: 1}, {day: 1, y: 0.81, ri: 0, bi: 1, hb: 1}, {day: 3, y: 0.79, ri: 1}, {day: 4, y: 0.83, ri: 0, bi: 1, hb: 1}}
	f := newShareFilter(obs, 1, days, 0.8)
	f.fb = &forbesTerms{g: []float64{0, -0.01, 0.02, -0.015, 0.01, -0.02}, f: []float64{0, 0.4, 0.5, 0.45, 0.4, 0.5}}
	f.lambda = 0.7
	q, r := []float64{2e-6, 1e-7}, []float64{2e-5, 1e-4}
	f.filter(q, r)
	f.smooth()

	n := 2
	N := n * days
	J := make([][]float64, N)
	for i := range J {
		J[i] = make([]float64, N)
	}
	h := make([]float64, N)
	for i := 0; i < n; i++ {
		J[i][i] += 1 / f.p0[i*n+i]
		h[i] += f.x0[i] / f.p0[i*n+i]
	}
	for tt := 1; tt < days; tt++ {
		a, u := f.trans(tt)
		qs, qb := q[0], q[1]
		F := [2][2]float64{{a, 0}, {0, 1}}
		Qi := [2]float64{1 / qs, 1 / qb}
		ue := [2]float64{u, 0}
		for i := 0; i < 2; i++ {
			J[tt*n+i][tt*n+i] += Qi[i]
			h[tt*n+i] += Qi[i] * ue[i]
			for j := 0; j < 2; j++ {
				// F diagonal: (FᵀQ⁻¹F)_ij, −Q⁻¹F, −FᵀQ⁻¹
				if i == j {
					J[(tt-1)*n+i][(tt-1)*n+j] += F[i][i] * Qi[i] * F[i][i]
					J[tt*n+i][(tt-1)*n+j] += -Qi[i] * F[i][i]
					J[(tt-1)*n+i][tt*n+j] += -F[i][i] * Qi[i]
					h[(tt-1)*n+i] += -F[i][i] * Qi[i] * ue[i]
				}
			}
		}
	}
	for _, o := range obs {
		hv := []float64{1, o.hb}
		idx := []int{o.day * n, o.day*n + o.bi}
		for a := 0; a < 2; a++ {
			h[idx[a]] += hv[a] * o.y / r[o.ri]
			for b := 0; b < 2; b++ {
				J[idx[a]][idx[b]] += hv[a] * hv[b] / r[o.ri]
			}
		}
	}
	cov := denseInverse(J)
	mean := make([]float64, N)
	for i := range mean {
		for j := range mean {
			mean[i] += cov[i][j] * h[j]
		}
	}
	for tt := 0; tt < days; tt++ {
		for i := 0; i < n; i++ {
			gotM, gotV := f.xs[tt*n+i], f.ps[tt*n*n+i*n+i]
			wantM, wantV := mean[tt*n+i], cov[tt*n+i][tt*n+i]
			if math.Abs(gotM-wantM) > 1e-9 || math.Abs(gotV-wantV) > 1e-12 {
				t.Errorf("day %d state %d: smoother mean %.6f var %.4g, whole-history mean %.6f var %.4g", tt, i, gotM, gotV, wantM, wantV)
			}
		}
	}
	// The sums of EM: the expected squared step of the share (the rule's extra noise taken off), and the two
	// sums of the update of λ.
	stepShare, stepBias, _, _ := f.expectations(1)
	var wantShare, wantBias, wantDz, wantZZ float64
	for tt := 1; tt < days; tt++ {
		a, u := f.trans(tt)
		m1, m0 := mean[tt*n], mean[(tt-1)*n]
		v1, v0, c10 := cov[tt*n][tt*n], cov[(tt-1)*n][(tt-1)*n], cov[tt*n][(tt-1)*n]
		step := m1 - a*m0 - u
		wantShare += step*step + v1 + a*a*v0 - 2*a*c10
		b1, b0 := mean[tt*n+1], mean[(tt-1)*n+1]
		bv1, bv0, bc := cov[tt*n+1][tt*n+1], cov[(tt-1)*n+1][(tt-1)*n+1], cov[tt*n+1][(tt-1)*n+1]
		wantBias += (b1-b0)*(b1-b0) + bv1 + bv0 - 2*bc
		g, alpha := f.fb.g[tt], f.fb.g[tt]*f.fb.f[tt]
		ess, es0 := m1*m0+c10, m0*m0+v0
		w := 1 / q[0]
		wantDz += w * (alpha*(m1-m0) - g*(ess-es0))
		wantZZ += w * (alpha*alpha - 2*alpha*g*m0 + g*g*es0)
	}
	for _, c := range []struct {
		name      string
		got, want float64
	}{{"share step", stepShare, wantShare}, {"bias step", stepBias, wantBias}, {"sum of E[Δs·z]", f.sumDz, wantDz}, {"sum of E[z²]", f.sumZZ, wantZZ}} {
		if math.Abs(c.got-c.want) > 1e-9*max(1, math.Abs(c.want)) {
			t.Errorf("%s: %.6g, the whole-history posterior gives %.6g", c.name, c.got, c.want)
		}
	}
}

func TestForbesWeightTrendFillsGapsAndNeedsEnoughReadings(t *testing.T) {
	nan := math.NaN()
	got := fillGaps([]float64{nan, 2, nan, nan, 5, nan})
	for i, want := range []float64{2, 2, 3, 4, 5, 5} {
		if got[i] != want {
			t.Errorf("filled series %v, want 2 2 3 4 5 5", got)
			break
		}
	}
	if all := fillGaps([]float64{nan, nan}); !math.IsNaN(all[0]) || !math.IsNaN(all[1]) {
		t.Errorf("a series with no value was filled: %v", all)
	}
	first := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	few := map[time.Time]float64{first: 80, first.Add(dayDur): 80, first.Add(2 * dayDur): 80, first.Add(3 * dayDur): 80}
	for _, w := range weightTrendSeries(few, first, 10) {
		if !math.IsNaN(w) {
			t.Fatalf("four readings gave a trend: %v", w)
		}
	}
	many := map[time.Time]float64{}
	for i := 0; i < 30; i++ {
		many[first.Add(time.Duration(i)*dayDur)] = 80 - 0.1*float64(i)
	}
	trend := weightTrendSeries(many, first, 50)
	// A straight line is its own centred average; at the end the window shrinks to the last five readings
	// (days 25 to 29, mean 77.3), and after that, with fewer than five, the last value is held.
	if len(trend) != 50 || math.Abs(trend[15]-(80-0.1*15)) > 1e-9 || math.Abs(trend[39]-77.3) > 1e-9 || trend[49] != trend[39] {
		t.Errorf("the 28-day trend: %v at day 15, %v at 39, %v at 49", trend[15], trend[39], trend[49])
	}
}

func TestForbesTermsSkipDaysWithoutAWeightTrend(t *testing.T) {
	ft := buildForbesTerms([]float64{math.NaN(), 80, 79}, []float64{0.8, 0.8, 0.8})
	if ft.g[1] != 0 || ft.f[1] != 0 {
		t.Errorf("a day after a day without a weight has terms: g %v f %v", ft.g[1], ft.f[1])
	}
	if want := (79.0 - 80) / 79; math.Abs(ft.g[2]-want) > 1e-12 || math.Abs(ft.f[2]-forbesC/(forbesC+0.2*80)) > 1e-12 {
		t.Errorf("g %v f %v", ft.g[2], ft.f[2])
	}
}

func TestForbesPriorFitsAStrengthPerUserAndIsOnByDefault(t *testing.T) {
	p := btScenarios[1].p // a bulk, then a cut
	w := fakeWorld(p, errorLaw{off0: btOffsetBF, lean0: p.lean[0]}, fbScanDays, 1)
	plain, on := Compute(w.scans, w.readings, Options{noForbes: true}), Compute(w.scans, w.readings, Options{})
	if plain.Smoother == nil || plain.Smoother.ForbesStrength != nil {
		t.Fatalf("the plain smoother reports a strength: %+v", plain.Smoother)
	}
	if on.Smoother == nil || on.Smoother.ForbesStrength == nil || *on.Smoother.ForbesStrength < 0 || *on.Smoother.ForbesStrength > 1 {
		t.Fatalf("the strength of the prior: %+v", on.Smoother)
	}
	a, b := plain.Days[len(plain.Days)/2].Values["fat_ratio_pct"].V, on.Days[len(on.Days)/2].Values["fat_ratio_pct"].V
	if a == b {
		t.Errorf("the prior changed nothing in the middle of a bulk and a cut: %.4f", a)
	}
}

func TestForbesPriorWithoutAnyWeightIsThePlainSmoother(t *testing.T) {
	d0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	g := group{method: "scale"}
	in := shareInputs{ffm: map[time.Time]map[group]float64{}, weight: map[time.Time]map[group]float64{}, dayWeight: map[time.Time]*float64{}}
	for i := 0; i < 5; i++ {
		d := d0.Add(time.Duration(i) * dayDur)
		in.ffm[d], in.weight[d] = map[group]float64{g: 64}, map[group]float64{g: 80}
		w := 80.0
		in.dayWeight[d] = &w
	}
	plain := smoothShare(in)
	in.forbes = true // but no weights to take a trend from
	with := smoothShare(in)
	if with.info.ForbesStrength != nil || with.fit.mean[4] != plain.fit.mean[4] {
		t.Errorf("without a weight the prior has an effect: %+v", with.info)
	}
}

// With a strength of 0 the prior is the plain smoother, not an approximation of it.
func TestForbesWithAStrengthOfZeroIsTheSameFilterAndSmoother(t *testing.T) {
	obs := []shareObs{{day: 0, y: 0.80, ri: 0, bi: 1, hb: 1}, {day: 2, y: 0.79, ri: 1}, {day: 3, y: 0.83, ri: 0, bi: 1, hb: 1}}
	q, r := []float64{2e-6, 1e-7}, []float64{2e-5, 1e-4}
	plain, with := newShareFilter(obs, 1, 5, 0.8), newShareFilter(obs, 1, 5, 0.8)
	with.fb = &forbesTerms{g: []float64{0, -0.02, 0.03, -0.01, 0.02}, f: []float64{0, 0.4, 0.5, 0.45, 0.4}}
	llPlain, llWith := plain.run([]float64{q[0], q[1], r[0]}, 1), with.run([]float64{q[0], q[1], r[0]}, 1)
	if llPlain != llWith {
		t.Errorf("log-likelihood %v with a strength of 0, %v without the prior", llWith, llPlain)
	}
	for i := range plain.xs {
		if plain.xs[i] != with.xs[i] {
			t.Fatalf("smoothed state %d: %v with a strength of 0, %v without the prior", i, with.xs[i], plain.xs[i])
		}
	}
	for i := range plain.ps {
		if plain.ps[i] != with.ps[i] {
			t.Fatalf("smoothed covariance %d: %v with a strength of 0, %v without the prior", i, with.ps[i], plain.ps[i])
		}
	}
}
