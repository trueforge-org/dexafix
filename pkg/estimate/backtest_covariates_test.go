package estimate

// Do the covariates (idea 9) still earn their place next to the Kalman smoother (idea 7)? The
// covariates run before the smoother, so the two can be on together. Only numbers are logged.

import (
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// computeFor is the Kalman smoother (which is Compute) or the time method of before it.
func computeFor(kalman bool) func([]models.DexaScan, []models.ScaleReading, Options) Result {
	if kalman {
		return Compute
	}
	return computeTimeMethod
}

var covMethods = []method{
	{name: "time", opts: Options{noCovariates: true}, time: true}, {name: "time+cov", time: true},
	{name: "kalman", opts: Options{noCovariates: true, noForbes: true}}, {name: "kalman+cov", opts: Options{noForbes: true}},
}

// withAllData gives Options what production gives them: the stored measurements, and the ones
// that carry extracellular water for the covariates.
func withAllData(o Options, ms []models.Measurement) Options {
	for i := range ms {
		if HasMeasurementField(&ms[i]) {
			o.Measurements = append(o.Measurements, ms[i])
		}
		if _, ok := ms[i].Values["extracellular_water_kg"]; ok && !o.noCovariates {
			o.Water = append(o.Water, ms[i])
		}
	}
	return o
}

func TestBacktestCovariatesNextToTheSmootherOnTheEveningWorld(t *testing.T) {
	for _, m := range covMethods {
		t.Logf("evening-bias world, %-10s MAE of body fat %%: %.3f", m.name, dayWorldMAE(m))
	}
}

func TestBacktestCovariatesNextToTheSmootherOnTheRealExport(t *testing.T) {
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
		for _, m := range covMethods {
			m.opts = withAllData(m.opts, ms)
			m.opts.Location, m.opts.Today = loc, last
			r := runBacktest(w, m)
			t.Logf("real readings, slope %+.2f  %-10s MAE pp: after scan 2 %.2f, after scan 3 %.2f, leave one out %.2f", slope, m.name, r.fwd2, r.fwd3, r.loo)
		}
	}
	// Scan-free view: how much the covariates move the series, and the smoother's fitted noise.
	o := withAllData(Options{Location: loc, Today: last, noCovariates: true, noForbes: true}, ms)
	oc := withAllData(Options{Location: loc, Today: last, noForbes: true}, ms)
	a, b := Compute(scans, readings, o), Compute(scans, readings, oc)
	if a.Smoother != nil && b.Smoother != nil {
		for i, g := range a.Smoother.Groups {
			if i < len(b.Smoother.Groups) {
				t.Logf("smoother group %s: reading noise %.3f pp without covariates, %.3f pp with", g.Method, 100*g.Noise, 100*b.Smoother.Groups[i].Noise)
			}
		}
	}
}

func TestBacktestCovariatesShiftOfTheFatFreeMassOnTheRealExport(t *testing.T) {
	scans, readings, ms := loadExportAll(t)
	loc, err := time.LoadLocation(*exportTZ)
	if err != nil {
		t.Fatalf("time zone %q: %v", *exportTZ, err)
	}
	var last time.Time
	for _, r := range readings {
		last = latest(last, r.MeasuredAt)
	}
	// The settings of a person (ranking of the methods, athlete default) decide which group is the
	// day's best, so the shift is measured for the other rankings too.
	var reversed []string
	for _, m := range models.Methods {
		reversed = append([]string{m.Key}, reversed...)
	}
	variants := []struct {
		name    string
		ranking []string
		athlete bool
	}{{"default ranking", nil, false}, {"athlete default", nil, true}, {"reversed ranking", reversed, false}}
	for _, v := range variants {
		for _, kal := range []bool{false, true} {
			base := Options{Location: loc, Today: last, Ranking: v.ranking, AthleteDefault: v.athlete, noCovariates: true, noForbes: true}
			run := computeFor(kal)
			o := withAllData(base, ms)
			base.noCovariates = false
			oc := withAllData(base, ms)
			a, b := run(scans, readings, o), run(scans, readings, oc)
			am := map[time.Time]DayEstimate{}
			for _, e := range a.Days {
				am[e.Date] = e
			}
			for _, key := range []string{"fat_free_mass_kg", "fat_ratio_pct", "weight_kg"} {
				var sum, mn, mx float64
				mn, mx = 1e9, -1e9
				n := 0
				var first, lastD float64
				for _, e := range b.Days {
					x, ok1 := e.Values[key]
					y, ok2 := am[e.Date].Values[key]
					if !ok1 || !ok2 {
						continue
					}
					d := x.V - y.V
					if n == 0 {
						first = d
					}
					lastD = d
					sum += d
					mn, mx = min(mn, d), max(mx, d)
					n++
				}
				if n > 0 {
					t.Logf("%s, kalman=%v %s: with covariates minus without, over %d days: mean %+.3f, min %+.3f, max %+.3f, first %+.3f, last %+.3f", v.name, kal, key, n, sum/float64(n), mn, mx, first, lastD)
				}
			}
		}
	}
}

// The end of the series is where "today" is read; log how the covariates move the last days.
func TestBacktestCovariatesShiftOfTheLastDaysOnTheRealExport(t *testing.T) {
	scans, readings, ms := loadExportAll(t)
	loc, err := time.LoadLocation(*exportTZ)
	if err != nil {
		t.Fatalf("time zone %q: %v", *exportTZ, err)
	}
	var last time.Time
	hour := map[time.Time]float64{}
	for _, r := range readings {
		last = latest(last, r.MeasuredAt)
		d, l := localDay(r.MeasuredAt, loc), r.MeasuredAt.In(loc)
		if h, ok := hour[d]; !ok || float64(l.Hour())+float64(l.Minute())/60 < h {
			hour[d] = float64(l.Hour()) + float64(l.Minute())/60
		}
	}
	for _, kal := range []bool{false, true} {
		base := Options{Location: loc, Today: last, noCovariates: true, noForbes: true}
		run := computeFor(kal)
		a := run(scans, readings, withAllData(base, ms))
		base.noCovariates = false
		b := run(scans, readings, withAllData(base, ms))
		am := map[time.Time]DayEstimate{}
		for _, e := range a.Days {
			am[e.Date] = e
		}
		n := len(b.Days) // newest first
		for _, e := range b.Days[:min(14, n)] {
			x, y := e.Values["fat_free_mass_kg"], am[e.Date].Values["fat_free_mass_kg"]
			bx, by := e.Values["fat_ratio_pct"], am[e.Date].Values["fat_ratio_pct"]
			t.Logf("kalman=%v day -%d (%s, first reading %.1f h): fat-free mass %+.3f kg, body fat %+.3f pp, origin %s", kal, int(last.Sub(e.Date).Hours()/24), e.Date.Weekday(), hour[e.Date], x.V-y.V, bx.V-by.V, x.Origin)
		}
	}
}
