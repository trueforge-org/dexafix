package estimate

// The covariates (idea 9) and the Forbes prior (idea 8), alone and together, next to the Kalman smoother. Each was
// backtested against the plain smoother on its own (backtest_covariates_test.go, backtest_forbes_test.go); this file
// measures the four ways to switch them: neither, covariates, Forbes, both. Only aggregate numbers are logged. The
// results and what they mean are in docs/developer/11-kalman-smoother.md ("The covariates and the Forbes prior
// together").
//
// The two act at different places: the covariates rewrite the readings before the smoother (fast, per reading), the
// Forbes prior changes the smoother's prediction between days (slow, from the weight trend). They share no input
// but they meet in the smoother: the fitted reading noise that the covariates lower is what the EM fit of the Forbes
// strength weighs the readings with, and a slow change of the water (hydration) is read by the covariates and,
// through the weight, by the prior. The worlds below are built to let those paths show.

import (
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type cfThing struct {
	name string
	opts Options
}

var cfConfigs = []cfThing{
	{"smoother", Options{}},
	{"+covariates", Options{Covariates: true}},
	{"+forbes", Options{Forbes: true}},
	{"+both", Options{Covariates: true, Forbes: true}},
}

// cfScore is what one configuration scored on a world, averaged over the histories.
type cfScore struct {
	fwd2, loo, chg, cov68 float64 // MAE of body fat % in pp; the coverage of the 68 % band
	lambda                float64 // the Forbes strength found, 0 when off
	noise                 float64 // the first group's fitted reading noise, pp of body fat %
	dev                   float64 // mean |body fat % − the plain smoother's|, pp, after scan 2
}

func bfByDay(r Result) map[time.Time]float64 {
	out := make(map[time.Time]float64, len(r.Days))
	for _, e := range r.Days {
		if v, ok := e.Values["fat_ratio_pct"]; ok {
			out[e.Date] = v.V
		}
	}
	return out
}

// cfScoreWorlds scores every configuration on btSeeds histories made by gen, in parallel.
func cfScoreWorlds(gen func(seed uint64) world, mod func(Options) Options) []cfScore {
	out := make([]cfScore, len(cfConfigs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for seed := 1; seed <= btSeeds; seed++ {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			w := gen(uint64(seed))
			after := day(w.scans[1].MeasuredAt)
			plain := bfByDay(Compute(w.scans[:2], w.readings, mod(cfConfigs[0].opts)))
			scores := make([]cfScore, len(cfConfigs))
			for i, c := range cfConfigs {
				o := mod(c.opts)
				m := method{opts: o}
				s := cfScore{fwd2: forwardMAE(w, m, 2), loo: leaveOneOutMAE(w, m), chg: maeOf(changePairs(w, m))}
				s.cov68, _ = coverage(bandsFor(w, m, w.scans[:2], after))
				r := Compute(w.scans[:2], w.readings, o)
				if r.Smoother != nil {
					if r.Smoother.ForbesStrength != nil {
						s.lambda = *r.Smoother.ForbesStrength
					}
					if len(r.Smoother.Groups) > 0 {
						s.noise = 100 * r.Smoother.Groups[0].Noise
					}
				}
				sum, n := 0.0, 0
				for d, v := range bfByDay(r) {
					if p, ok := plain[d]; ok && d.After(after) {
						sum += math.Abs(v - p)
						n++
					}
				}
				if n > 0 {
					s.dev = sum / float64(n)
				}
				scores[i] = s
			}
			mu.Lock()
			defer mu.Unlock()
			for i, s := range scores {
				x := &out[i]
				x.fwd2 += s.fwd2 / btSeeds
				x.loo += s.loo / btSeeds
				x.chg += s.chg / btSeeds
				x.cov68 += s.cov68 / btSeeds
				x.lambda += s.lambda / btSeeds
				x.noise += s.noise / btSeeds
				x.dev += s.dev / btSeeds
			}
		}()
	}
	wg.Wait()
	return out
}

func cfWrite(b *strings.Builder, label string, ss []cfScore) {
	fmt.Fprintf(b, "  %s\n", label)
	for i, c := range cfConfigs {
		s := ss[i]
		fmt.Fprintf(b, "    %-12s fwd2 %.2f  loo %.2f  change %.2f  68%% %3.0f%%  lambda %.2f  noise %.3f pp  moves %.3f pp\n",
			c.name, s.fwd2, s.loo, s.chg, 100*s.cov68, s.lambda, s.noise, s.dev)
	}
}

// combinedWorld is a path whose scale reads a lower fat-free share in the evening (a share eveningShare of the days
// has only an evening reading), with water that wanders (an AR(1) of sd waterSD kg that is fat-free mass and is in
// the hydration the scale reports), and, when slowLoss > 0, water that falls by that many kg over days 100 to 400
// (a cut). The scale's level error is the usual constant offset.
func combinedWorld(p path, seed uint64, eveningShare, waterSD, slowLoss float64) world {
	rng := rand.New(rand.NewPCG(seed, 123))
	n := len(p.weight)
	slow := ramp(n, [2]float64{0, 0}, [2]float64{100, 0}, [2]float64{400, -slowLoss})
	q := path{weight: make([]float64, n), lean: make([]float64, n)}
	x := 0.0
	for i := range q.weight {
		x = 0.7*x + math.Sqrt(1-0.49)*waterSD*rng.NormFloat64()
		q.weight[i], q.lean[i] = p.weight[i]+x+slow[i], p.lean[i]+x+slow[i]
	}
	w := fakeWorld(q, errorLaw{off0: btOffsetBF, lean0: q.lean[0]}, fbScanDays, seed)
	start := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	forced := map[int]bool{}
	for _, d := range fbScanDays {
		forced[d] = true
	}
	for i := range w.readings {
		r := &w.readings[i]
		idx := int(r.MeasuredAt.Sub(start).Hours() / 24)
		hyd := 0.73*q.lean[idx] + 0.3*rng.NormFloat64()
		r.HydrationKg = &hyd
		if !forced[idx] && rng.Float64() < eveningShare {
			r.MeasuredAt = r.MeasuredAt.Add(11 * time.Hour)
			*r.FatRatioPct += 100 * dayWorldEveningDrop
		}
	}
	return w
}

func TestBacktestCovForbesOnTheEveningWorld(t *testing.T) {
	var b strings.Builder
	maes := make([]float64, len(cfConfigs))
	for i, c := range cfConfigs {
		maes[i] = dayWorldMAE(method{opts: c.opts})
		fmt.Fprintf(&b, "  %-12s MAE of body fat %% %.3f\n", c.name, maes[i])
	}
	t.Logf("evening-bias world (steady weight, one scan, truth 20 %%):\n%s", b.String())
	if maes[3] >= maes[0] {
		t.Errorf("both settings on did not beat the plain smoother on the evening world: %.3f against %.3f", maes[3], maes[0])
	}
}

func TestBacktestCovForbesOnTheForbesWorlds(t *testing.T) {
	if testing.Short() {
		t.Skip("takes a few minutes")
	}
	var b strings.Builder
	for _, slope := range []float64{0, -0.3} {
		fmt.Fprintf(&b, "\nslope %+.2f (morning readings only, no hydration; pp of body fat %%)\n", slope)
		for _, wd := range fbWorlds() {
			gen := func(seed uint64) world {
				p := wd.path(seed)
				return fakeWorld(p, errorLaw{off0: btOffsetBF, lean0: p.lean[0], slope: slope}, fbScanDays, seed)
			}
			cfWrite(&b, wd.name, cfScoreWorlds(gen, func(o Options) Options { return o }))
		}
	}
	t.Log(b.String())
}

func TestBacktestCovForbesOnWorldsWhereBothEffectsAreReal(t *testing.T) {
	if testing.Short() {
		t.Skip("takes a few minutes")
	}
	cut := func(w0, w1, l0, l1 float64) path {
		n := btDays
		return path{ramp(n, [2]float64{0, w0}, [2]float64{100, w0}, [2]float64{400, w1}), ramp(n, [2]float64{0, l0}, [2]float64{100, l0}, [2]float64{400, l1})}
	}
	paths := []struct {
		name string
		p    path
	}{
		{"typical-cut", cut(85, 79, 62.3, 60.1)},
		{"trained-cut", cut(80, 74, 60, 61)},
		{"bulk-then-cut", btScenarios[1].p},
		{"flat", btScenarios[2].p},
	}
	variants := []struct {
		name                       string
		evening, waterSD, slowLoss float64
	}{
		{"evening readings only", 0.4, 0, 0},
		{"evening + wandering water", 0.4, 0.7, 0},
		{"evening + wandering water + 1.5 kg of water lost on the cut", 0.4, 0.7, 1.5},
		{"morning only + wandering water + 1.5 kg of water lost on the cut", 0, 0.7, 1.5},
	}
	var b strings.Builder
	for _, v := range variants {
		fmt.Fprintf(&b, "\n%s\n", v.name)
		for _, pp := range paths {
			gen := func(seed uint64) world { return combinedWorld(pp.p, seed, v.evening, v.waterSD, v.slowLoss) }
			cfWrite(&b, pp.name, cfScoreWorlds(gen, func(o Options) Options { return o }))
		}
	}
	t.Log(b.String())
}

func TestBacktestCovForbesOnTheRealExport(t *testing.T) {
	scans, readings, ms := loadExportAll(t)
	loc, err := time.LoadLocation(*exportTZ)
	if err != nil {
		t.Fatalf("time zone %q: %v", *exportTZ, err)
	}
	var last time.Time
	for _, r := range readings {
		last = latest(last, r.MeasuredAt)
	}
	for _, slope := range btSlopes {
		var w world
		ok := false
		for _, n := range []int{4, 3, 2} {
			if w, _, ok = realWorld(scans, readings, loc, slope, max(n, len(scans)), 3); ok {
				break
			}
		}
		if !ok {
			t.Skip("the export has no room for fake scans")
		}
		for _, c := range cfConfigs {
			o := withAllData(c.opts, ms)
			o.Location, o.Today = loc, last
			r := runBacktest(w, method{opts: o})
			lambda, noise := 0.0, 0.0
			if s := Compute(w.scans, w.readings, o).Smoother; s != nil {
				if s.ForbesStrength != nil {
					lambda = *s.ForbesStrength
				}
				if len(s.Groups) > 0 {
					noise = 100 * s.Groups[0].Noise
				}
			}
			t.Logf("real readings, slope %+.2f  %-12s MAE pp: after scan 2 %.2f, after scan 3 %.2f, leave one out %.2f, change %.2f; lambda %.2f, noise %.3f pp", slope, c.name, r.fwd2, r.fwd3, r.loo, r.chgMAE, lambda, noise)
		}
	}
	// Scan-free view of the real series: how far each setting moves the estimate, overall and in the last 14 days.
	base := withAllData(Options{Location: loc, Today: last}, ms)
	plain := Compute(scans, readings, base)
	pm := map[time.Time]DayEstimate{}
	for _, e := range plain.Days {
		pm[e.Date] = e
	}
	for _, c := range cfConfigs[1:] {
		o := withAllData(Options{Location: loc, Today: last, Covariates: c.opts.Covariates, Forbes: c.opts.Forbes}, ms)
		r := Compute(scans, readings, o)
		if r.Smoother != nil && r.Smoother.ForbesStrength != nil {
			t.Logf("%s on the real export, all scans: lambda %.2f", c.name, *r.Smoother.ForbesStrength)
		}
		for _, key := range []string{"fat_free_mass_kg", "fat_ratio_pct"} {
			var sum, mx, lastSum float64
			n, ln := 0, 0
			for i, e := range r.Days { // newest first
				x, ok1 := e.Values[key]
				y, ok2 := pm[e.Date].Values[key]
				if !ok1 || !ok2 {
					continue
				}
				d := x.V - y.V
				sum += d
				mx = max(mx, math.Abs(d))
				n++
				if i < 14 {
					lastSum += d
					ln++
				}
			}
			if n > 0 && ln > 0 {
				t.Logf("%s on the real export, %s minus the plain smoother over %d days: mean %+.3f, largest %.3f, mean of the last %d days %+.3f", c.name, key, n, sum/float64(n), mx, ln, lastSum/float64(ln))
			}
		}
	}
}
