package estimate

// Backtest of the Kalman smoother (calibration idea 7): where it beats today's time method, where it
// does not, and whether its uncertainty bands are honest (the coverage of idea 12).

import (
	"math"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// bandsFor are the bands of a method's body fat % on the days with a truth, after day `after` and not
// on a scan day, when it knows the given scans.
func bandsFor(w world, m method, scans []models.DexaScan, after time.Time) []band {
	r := m.compute(scans, w.readings)
	skip := scanDays(w.scans)
	var out []band
	for _, e := range r.Days {
		v, ok := e.Values["fat_ratio_pct"]
		tr, hasTruth := w.truth[e.Date]
		if !ok || !hasTruth || v.SD == nil || skip[e.Date] || !e.Date.After(after) {
			continue
		}
		out = append(out, band{est: v.V, lo68: v.V - *v.SD, hi68: v.V + *v.SD, lo95: v.V - 1.96**v.SD, hi95: v.V + 1.96**v.SD, ref: tr})
	}
	return out
}

// kalmanMethod is the smoother among the backtest's methods.
func kalmanMethod() method {
	for _, m := range methods {
		if !m.time {
			return m
		}
	}
	panic("the backtest has no Kalman method")
}

func timeMethod() method { return methods[0] }

func TestBacktestTheSmootherBeatsTheTimeMethodWhereTheErrorIsAConstantOffset(t *testing.T) {
	for _, sc := range btScenarios {
		law := errorLaw{off0: btOffsetBF, lean0: sc.p.lean[0]}
		tm, km := meanResult(sc, law, timeMethod()), meanResult(sc, law, kalmanMethod())
		// About half of what 16 histories showed, and it holds with the 12 of today; the seeds are fixed, so it is not flaky.
		if km.fwd2 > tm.fwd2-0.15 || km.loo > tm.loo-0.05 || km.chgMAE > tm.chgMAE+0.1 { // a tie where the truth swings most (bulk-then-cut): not worse
			t.Errorf("%s: kalman fwd2 %.2f loo %.2f change %.2f, time fwd2 %.2f loo %.2f change %.2f", sc.name, km.fwd2, km.loo, km.chgMAE, tm.fwd2, tm.loo, tm.chgMAE)
		}
		if km.sign < tm.sign && !math.IsNaN(tm.sign) {
			t.Errorf("%s: the direction of the change is right %.2f of the time, the time method's is %.2f", sc.name, km.sign, tm.sign)
		}
	}
}

// An additive bias in the share cannot follow an error that grows with the lean mass: that needs a
// slope (idea 3, idea 14). The test pins down the limit, so that a later method has a number to beat.
func TestBacktestTheSmootherIsNoBetterThanTheTimeMethodWhenTheErrorFollowsLeanMass(t *testing.T) {
	sc := btScenarios[0] // recomposition
	law := errorLaw{off0: btOffsetBF, lean0: sc.p.lean[0], slope: -0.5}
	tm, km := meanResult(sc, law, timeMethod()), meanResult(sc, law, kalmanMethod())
	t.Logf("recomposition, slope -0.5: time fwd2 %.2f loo %.2f; kalman fwd2 %.2f loo %.2f", tm.fwd2, tm.loo, km.fwd2, km.loo)
	if km.fwd2 < tm.fwd2 {
		t.Errorf("the smoother is now better than the time method at a slope of -0.5 (%.2f against %.2f): update the documented limit", km.fwd2, tm.fwd2)
	}
}

func TestBacktestTheBandsOfTheSmootherCoverTheTruth(t *testing.T) {
	m := kalmanMethod()
	for _, sc := range btScenarios {
		for _, slope := range []float64{0, -0.3} {
			var whole, forward []band
			for seed := 1; seed <= btSeeds; seed++ {
				w := fakeWorld(sc.p, errorLaw{off0: btOffsetBF, lean0: sc.p.lean[0], slope: slope}, sc.scanDays, uint64(seed))
				whole = append(whole, bandsFor(w, m, w.scans, time.Time{})...)
				forward = append(forward, bandsFor(w, m, w.scans[:2], day(w.scans[1].MeasuredAt))...)
			}
			w68, w95 := coverage(whole)
			f68, f95 := coverage(forward)
			t.Logf("%-14s slope %+.2f: with every scan the truth is inside the 68 %% band %.0f %% and the 95 %% band %.0f %% of the time (%d days); knowing two scans: %.0f %% and %.0f %% (%d days)",
				sc.name, slope, 100*w68, 100*w95, len(whole), 100*f68, 100*f95, len(forward))
			// With a constant offset the bands are a little too wide (a scan is assumed to be off by a point
			// of body fat %, the world's is 0.7). The smoother is only told about an additive bias, so where
			// the error follows the lean mass they are too narrow: that is logged, not asserted.
			if slope == 0 && (w95 < 0.9 || f95 < 0.9 || w68 < 0.6 || f68 < 0.6 || w68 > 0.95 || f68 > 0.95) {
				t.Errorf("%s: coverage off with a constant offset: %.2f/%.2f whole, %.2f/%.2f forward", sc.name, w68, w95, f68, f95)
			}
		}
	}
}
