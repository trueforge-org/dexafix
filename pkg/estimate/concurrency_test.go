package estimate

import (
	"reflect"
	"slices"
	"sync"
	"testing"
)

// TestConcurrentCalls calls what the server calls from several goroutines at once, on shared input:
// each must get the answer of a single call. CI runs the rest of this package without -race, which
// is very slow on its arithmetic, and runs this test with it.
func TestConcurrentCalls(t *testing.T) {
	readings, scans := dayWorld(1)
	height := 180.0
	opts := Options{HeightCm: &height}
	points := synth(6,
		func(int) withingsFormula { return withingsFormula{c0: 2, tbw: 1.2, weight: 0.05, bone: 0.05} },
		func(int) (float64, float64) { return 80, 0.55 })

	compute := func() Result { return Compute(scans, readings, opts) }
	fit := func() WithingsModel { return FitWithingsModel(points) }
	regions := func() RegionShares {
		own := slices.Clone(scans) // filling writes into the scans
		sh := UserRegionShares(own, DefaultRegionShares)
		FillRegionFatMass(own, sh)
		return sh
	}
	wantResult, wantModel, wantRegions := compute(), fit(), regions()

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !reflect.DeepEqual(compute(), wantResult) {
				t.Error("Compute gave another result beside other calls")
			}
			if !reflect.DeepEqual(fit(), wantModel) {
				t.Error("FitWithingsModel gave another result beside other calls")
			}
			if !reflect.DeepEqual(regions(), wantRegions) {
				t.Error("the region shares differ beside other calls")
			}
		}()
	}
	wg.Wait()
}
