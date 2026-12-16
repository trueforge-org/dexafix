package estimate

// Cross-reference of the Kalman smoother with a real export (see backtest_test.go for the file). With
// the scans a person really has there is no ground truth between them, so this does not say which method
// is right. It says what the smoother makes of real readings: what it fits, how far it moves from today's
// method, how wide its bands are, and how well each predicts readings it was not shown. Only aggregate
// numbers are logged; nothing derived from the file is committed.

import (
	"math"
	"sort"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestBacktestKalmanOnTheRealExport(t *testing.T) {
	scans, readings := loadExport(t)
	loc, err := time.LoadLocation(*exportTZ)
	if err != nil {
		t.Fatalf("time zone %q: %v", *exportTZ, err)
	}
	var last time.Time
	for _, r := range readings {
		last = latest(last, r.MeasuredAt)
	}
	o := Options{Location: loc, Today: last}
	ok := o
	ok.Kalman = true
	tm, km := Compute(scans, readings, o), Compute(scans, readings, ok)
	if km.Smoother == nil {
		t.Fatal("the smoother did not run on the export")
	}
	sm := km.Smoother
	t.Logf("export: %d scans, %d readings; fitted in %d rounds: share drift %.2f pp/day, bias drift %.3f pp/day, scan noise %.1f pp",
		len(scans), len(readings), sm.Iterations, 100*sm.ShareDrift, 100*sm.BiasDrift, 100*sm.DexaNoise)
	for _, g := range sm.Groups {
		t.Logf("  group %s (athlete %v): %d readings, noise %.2f pp, scale reads body fat %.2f ± %.2f pp %s than DEXA on the last day",
			g.Method, g.AthleteMode, g.Readings, 100*g.Noise, 100*math.Abs(g.Bias), 100*g.BiasSD, map[bool]string{true: "lower", false: "higher"}[g.Bias >= 0])
	}

	// How far the two methods are apart, per day, on body fat %, and how wide the band is.
	byDay := func(r Result) map[time.Time]Value {
		out := map[time.Time]Value{}
		for _, e := range r.Days {
			if v, ok := e.Values["fat_ratio_pct"]; ok {
				out[e.Date] = v
			}
		}
		return out
	}
	a, b := byDay(tm), byDay(km)
	skip := scanDays(scans)
	var diffs, sds []float64
	for d, v := range b {
		if w, ok := a[d]; ok && !skip[d] && v.SD != nil {
			diffs = append(diffs, v.V-w.V)
			sds = append(sds, *v.SD)
		}
	}
	if len(diffs) == 0 {
		t.Fatal("no day to compare")
	}
	mean := func(xs []float64) float64 {
		s := 0.0
		for _, x := range xs {
			s += x
		}
		return s / float64(len(xs))
	}
	abs := make([]float64, len(diffs))
	for i, x := range diffs {
		abs[i] = math.Abs(x)
	}
	sort.Float64s(abs)
	sort.Float64s(sds)
	t.Logf("%d days without a scan: smoother minus time method on body fat %%: mean %+.2f pp, mean |difference| %.2f pp, 95th percentile %.2f pp, largest %.2f pp; band (1 sd): median %.2f pp, 95th percentile %.2f pp",
		len(diffs), mean(diffs), mean(abs), abs[len(abs)*95/100], abs[len(abs)-1], sds[len(sds)/2], sds[len(sds)*95/100])
	var worst time.Time
	for d, v := range b {
		if w, ok := a[d]; ok && !skip[d] && math.Abs(v.V-w.V) >= abs[len(abs)-1]-1e-12 {
			worst = d
		}
	}
	if w, ok := a[worst]; ok && len(scans) > 0 {
		t.Logf("the largest difference is on a day that the time method takes from the %q reading group (the smoother's origin %s), %d days from the nearest scan",
			w.Method, b[worst].Origin, int(math.Abs(worst.Sub(day(scans[0].MeasuredAt)).Hours()/24)))
	}
	for _, s := range scans {
		d := day(s.MeasuredAt)
		if v, ok := b[d]; ok && s.FatRatioPct != nil && v.Scan != nil {
			t.Logf("scan day: the smoother's body fat is %+.2f pp from the scan (the scan has an error of about %.1f pp)", v.V-*v.Scan, 100*smootherDexaNoise)
		}
	}

	// Day-to-day roughness: how much the series jumps from one day to the next.
	rough := func(m map[time.Time]Value) float64 {
		var ds []time.Time
		for d := range m {
			ds = append(ds, d)
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i].Before(ds[j]) })
		s, n := 0.0, 0
		for i := 1; i < len(ds); i++ {
			if ds[i].Sub(ds[i-1]) == dayDur {
				s += math.Abs(m[ds[i]].V - m[ds[i-1]].V)
				n++
			}
		}
		return s / float64(n)
	}
	t.Logf("mean |day-to-day change| of body fat %%: time method %.3f pp, smoother %.3f pp", rough(a), rough(b))

	// Hold out every tenth day that has a reading with a weight and a fat-free mass, compute both methods
	// without those readings, and compare each estimate on that day with the reading that was hidden. Both
	// estimates are corrected to DEXA and the reading is not, so the offset (the same for the whole
	// series) is removed: what is left is how well a method predicts a day it did not see.
	byReadingDay := map[time.Time][]int{}
	for i, r := range readings {
		if r.WeightKg != nil && (r.FatFreeMassKg != nil || r.FatRatioPct != nil || r.FatMassKg != nil) {
			d := localDay(r.MeasuredAt, loc)
			byReadingDay[d] = append(byReadingDay[d], i)
		}
	}
	var dayList []time.Time
	for d := range byReadingDay {
		dayList = append(dayList, d)
	}
	sort.Slice(dayList, func(i, j int) bool { return dayList[i].Before(dayList[j]) })
	hidden := map[int]bool{}
	var held []time.Time
	for k, d := range dayList {
		if k%10 == 5 && !skip[d] {
			held = append(held, d)
			for _, i := range byReadingDay[d] {
				hidden[i] = true
			}
		}
	}
	var rest []models.ScaleReading
	for i, r := range readings {
		if !hidden[i] {
			rest = append(rest, r)
		}
	}
	ta, ka := byDay(Compute(scans, rest, o)), byDay(Compute(scans, rest, ok))
	// The reading that was hidden: the scale's morning reading of that day, as the estimates pick it.
	raw := daily(readings, nil, loc)["fat_ratio_pct"]
	var tErr, kErr []float64
	for _, d := range held {
		r, ok1 := raw[d][group{models.MethodScale, false}]
		x, ok2 := ta[d]
		y, ok3 := ka[d]
		if ok1 && ok2 && ok3 {
			tErr = append(tErr, x.V-r)
			kErr = append(kErr, y.V-r)
		}
	}
	if len(tErr) < 10 {
		t.Skipf("only %d held-out days", len(tErr))
	}
	centred := func(xs []float64) float64 {
		m, s := mean(xs), 0.0
		for _, x := range xs {
			s += math.Abs(x - m)
		}
		return s / float64(len(xs))
	}
	t.Logf("held-out readings (%d days, every tenth): mean |error| after removing the constant offset: time method %.3f pp, smoother %.3f pp (a reading itself is noisy by about %.2f pp, so neither can get below that)",
		len(tErr), centred(tErr), centred(kErr), 100*sm.Groups[0].Noise)
}
