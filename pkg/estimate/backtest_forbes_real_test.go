package estimate

// The Forbes prior on a real export (see backtest_test.go for the file), as in
// TestBacktestOnTheRealExportWithFakeScansAddedWhenThereAreTooFew: real readings, fake scans added where the
// export has too few. Only aggregate numbers are logged, and nothing is asserted: it is one person.

import (
	"testing"
	"time"
)

func TestBacktestForbesPriorOnTheRealExport(t *testing.T) {
	scans, readings := loadExport(t)
	loc, err := time.LoadLocation(*exportTZ)
	if err != nil {
		t.Fatalf("time zone %q: %v", *exportTZ, err)
	}
	var last time.Time
	for _, r := range readings {
		last = latest(last, r.MeasuredAt)
	}
	var w world
	ok := false
	for _, n := range []int{4, 3, 2} {
		if w, _, ok = realWorld(scans, readings, loc, 0, max(n, len(scans)), 3); ok {
			break
		}
	}
	if !ok {
		t.Skip("the export cannot anchor the error law or has no room for fake scans")
	}
	for _, v := range []struct {
		name string
		o    Options
	}{{"smoother (without the prior)", Options{noCovariates: true, noForbes: true}}, {"with the Forbes prior", Options{noCovariates: true}}} {
		v.o.Location, v.o.Today = loc, last
		r := runBacktest(w, method{name: v.name, opts: v.o})
		lambda := 0.0
		if c := Compute(w.scans, w.readings, v.o); c.Smoother != nil && c.Smoother.ForbesStrength != nil {
			lambda = *c.Smoother.ForbesStrength
		}
		t.Logf("real readings, %d real + %d fake scans, %-22s MAE pp: after scan 2 %.2f, after scan 3 %.2f, leave one out %.2f, change %.2f, lambda %.2f",
			len(scans), len(w.scans)-len(scans), v.name, r.fwd2, r.fwd3, r.loo, r.chgMAE, lambda)
	}
}
