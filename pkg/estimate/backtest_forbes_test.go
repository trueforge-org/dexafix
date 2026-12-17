package estimate

// Backtest of the Forbes prior (calibration idea 8) next to the Kalman smoother: where it helps, where it
// does not, and that it never changes anything when the weight is steady. Only aggregate numbers are logged.
//
// The design was chosen on a larger comparison (a fixed or a fitted strength, a rule noise, a cap, four
// ways to get the weight change; see docs/developer/08-calibration-ideas.md): a fitted strength on a 28-day
// weight trend, with nothing else. A raw daily weight as the weight change was harmful with a fixed
// strength (up to 2.7 pp worse) and, with the rule's extra noise, only looked good because that noise is
// extra process noise of the share, which helps a trending body with no Forbes at all.

import (
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync"
	"testing"
)

type fbWorld struct {
	name string
	path func(seed uint64) path
}

var fbScanDays = []int{30, 330, 630, 1030}

func fbFixed(p path) func(uint64) path { return func(uint64) path { return p } }

// withWater adds a water that moves with a memory (an AR(1)) to the weight and to the lean mass: water is
// fat-free mass, and the scale's impedance sees it, as a DEXA scan would.
func withWater(base path, sd, rho float64) func(uint64) path {
	return func(seed uint64) path {
		rng := rand.New(rand.NewPCG(seed, 99))
		p := path{weight: make([]float64, len(base.weight)), lean: make([]float64, len(base.lean))}
		w := 0.0
		for i := range base.weight {
			w = rho*w + math.Sqrt(1-rho*rho)*sd*rng.NormFloat64()
			p.weight[i], p.lean[i] = base.weight[i]+w, base.lean[i]+w
		}
		return p
	}
}

func fbWorlds() []fbWorld {
	n := btDays
	cut := func(w0, w1, l0, l1 float64) path {
		return path{ramp(n, [2]float64{0, w0}, [2]float64{100, w0}, [2]float64{400, w1}), ramp(n, [2]float64{0, l0}, [2]float64{100, l0}, [2]float64{400, l1})}
	}
	dip := func(base float64) []float64 {
		return ramp(n, [2]float64{0, base}, [2]float64{200, base}, [2]float64{203, base - 2}, [2]float64{214, base - 2}, [2]float64{217, base},
			[2]float64{500, base}, [2]float64{503, base - 2}, [2]float64{514, base - 2}, [2]float64{517, base},
			[2]float64{800, base}, [2]float64{803, base - 2}, [2]float64{814, base - 2}, [2]float64{817, base})
	}
	return []fbWorld{
		{"recomposition", fbFixed(btScenarios[0].p)},
		{"bulk-then-cut", fbFixed(btScenarios[1].p)},
		{"flat", fbFixed(btScenarios[2].p)},
		// A cut where the rule holds: 85 kg with 20 kg of fat loses 6 kg, 2.2 of it lean (Forbes says 34 to 38 %).
		{"typical-cut", fbFixed(cut(85, 79, 62.3, 60.1))},
		// A trained person on a cut: 6 kg lost, the lean mass goes up by 1 kg (Boykin).
		{"trained-cut", fbFixed(cut(80, 74, 60, 61))},
		// 7 kg of fat on 72 kg, 3 kg lost, 30 % of it lean (an athlete) or 60 % (a lean person who does not train).
		{"lean-cut-athlete", fbFixed(cut(72, 69, 62.3, 61.4))},
		{"lean-cut-untrained", fbFixed(cut(72, 69, 62.3, 60.5))},
		// Three dips of 2 kg for two weeks, all of it fat-free mass.
		{"water-shift", fbFixed(path{dip(70), dip(55)})},
		{"bulk-cut+water-noise", withWater(btScenarios[1].p, 0.7, 0.7)},
	}
}

type fbScore struct{ fwd2, loo, chg, lambda, cov68 float64 }

// scoreForbes averages the smoother with and without the prior over btSeeds histories of a world.
func scoreForbes(wd fbWorld, slope float64) (plain, forbes fbScore) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for seed := 1; seed <= btSeeds; seed++ {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			p := wd.path(uint64(seed))
			w := fakeWorld(p, errorLaw{off0: btOffsetBF, lean0: p.lean[0], slope: slope}, fbScanDays, uint64(seed))
			score := func(o Options) fbScore {
				m := method{opts: o}
				s := fbScore{fwd2: forwardMAE(w, m, 2), loo: leaveOneOutMAE(w, m), chg: maeOf(changePairs(w, m))}
				if r := Compute(w.scans, w.readings, o); r.Smoother != nil && r.Smoother.ForbesStrength != nil {
					s.lambda = *r.Smoother.ForbesStrength
				}
				s.cov68, _ = coverage(bandsFor(w, m, w.scans[:2], day(w.scans[1].MeasuredAt)))
				return s
			}
			a, b := score(Options{noCovariates: true, noForbes: true}), score(Options{noCovariates: true})
			mu.Lock()
			defer mu.Unlock()
			for _, x := range []struct {
				to *fbScore
				s  fbScore
			}{{&plain, a}, {&forbes, b}} {
				x.to.fwd2 += x.s.fwd2 / btSeeds
				x.to.loo += x.s.loo / btSeeds
				x.to.chg += x.s.chg / btSeeds
				x.to.lambda += x.s.lambda / btSeeds
				x.to.cov68 += x.s.cov68 / btSeeds
			}
		}()
	}
	wg.Wait()
	return plain, forbes
}

func TestBacktestForbesPriorHelpsWhereTheWeightMovesAndIsNeutralWhereItDoesNot(t *testing.T) {
	if testing.Short() {
		t.Skip("takes a minute")
	}
	var b strings.Builder
	steady := map[string]bool{"flat": true, "recomposition": true, "water-shift": true}
	moving := map[string]bool{"bulk-then-cut": true, "trained-cut": true}
	for _, slope := range []float64{0, -0.3} {
		fmt.Fprintf(&b, "\nslope %+.2f  (pp of body fat %%; fwd2 = after scan 2, loo = a scan left out, change = between scans)\n", slope)
		for _, wd := range fbWorlds() {
			p, f := scoreForbes(wd, slope)
			fmt.Fprintf(&b, "  %-22s today fwd2 %.2f loo %.2f change %.2f 68%% %3.0f%% | Forbes fwd2 %.2f loo %.2f change %.2f 68%% %3.0f%% lambda %.2f\n",
				wd.name, p.fwd2, p.loo, p.chg, 100*p.cov68, f.fwd2, f.loo, f.chg, 100*f.cov68, f.lambda)
			switch {
			case steady[wd.name] && (f.fwd2 > p.fwd2+0.05 || f.loo > p.loo+0.05):
				t.Errorf("%s, slope %+.2f: the prior changes a steady weight's estimate (fwd2 %.2f against %.2f, loo %.2f against %.2f)", wd.name, slope, f.fwd2, p.fwd2, f.loo, p.loo)
			case moving[wd.name] && f.fwd2 > p.fwd2-0.05:
				t.Errorf("%s, slope %+.2f: no gain where the weight moves steadily (fwd2 %.2f against %.2f)", wd.name, slope, f.fwd2, p.fwd2)
			case f.fwd2 > p.fwd2+0.1:
				t.Errorf("%s, slope %+.2f: clearly worse (fwd2 %.2f against %.2f)", wd.name, slope, f.fwd2, p.fwd2)
			}
		}
	}
	t.Log(b.String())
}

// The share's step into a day of weight loss must follow the rule: a check of the maths of the transition
// against an Euler integration of Forbes' equation, with the strength fixed at 1.
func TestForbesTransitionFollowsTheRuleOnADietWithNoReadings(t *testing.T) {
	const days = 201
	obs := []shareObs{{day: 0, y: 0.8, ri: 0, bi: 1, hb: 1}}
	wbar := make([]float64, days)
	for i := range wbar {
		wbar[i] = 80 - 10*float64(i)/200
	}
	// Euler: FFM falls by C/(C+FM) per kg lost, with FM following.
	ffm, w := 0.8*80, 80.0
	for i := 1; i < days; i++ {
		dw := wbar[i] - w
		ffm += forbesC / (forbesC + (w - ffm)) * dw
		w = wbar[i]
	}
	want := ffm / w
	// One observation says nothing about the strength, so the fit stays at its prior, 0.5. Move the prior to 1
	// by running the passes by hand with the strength fixed.
	f := newShareFilter(obs, 1, days, 0.8)
	at := fitShare(obs, 1, days, 0.8)
	for pass := 0; pass < 3; pass++ {
		f = newShareFilter(obs, 1, days, 0.8)
		f.fb, f.lambda = buildForbesTerms(wbar, at.mean), 1
		f.run([]float64{smootherShareDrift * smootherShareDrift, smootherBiasDrift * smootherBiasDrift, smootherScaleNoise * smootherScaleNoise}, 1)
		at = shareFit{mean: make([]float64, days)}
		for i := range at.mean {
			at.mean[i] = f.xs[i*f.n]
		}
	}
	if got := at.mean[days-1]; math.Abs(got-want) > 0.002 {
		t.Errorf("after losing 10 kg the share is %.4f, the rule gives %.4f (plain smoother: 0.8000)", got, want)
	}
}
