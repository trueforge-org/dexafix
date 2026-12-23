package estimate

import (
	"reflect"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// switchWorld is readings on days 0 to 4 and 7, whose values zigzag so that an average differs from
// every reading, and one scan on day 2 with bone and android and gynoid fat.
func switchWorld() ([]models.DexaScan, []models.ScaleReading) {
	var rs []models.ScaleReading
	for _, n := range []int{0, 1, 2, 3, 4, 7} {
		up := float64(n % 2)
		rs = append(rs, models.ScaleReading{
			MeasuredAt: d(1, 1).AddDate(0, 0, n).Add(8 * 3600e9), Method: models.MethodScale,
			WeightKg: f(80 + up), FatFreeMassKg: f(64 + up), BoneMassKg: f(3.5),
			HydrationKg: f(45 + up), VisceralFatIndex: f(8 + up),
		})
	}
	return []models.DexaScan{{
		ID: 1, MeasuredAt: d(1, 3), WeightKg: f(80), FatFreeMassKg: f(60), BoneMassKg: f(3),
		AndroidFatPct: f(20), GynoidFatPct: f(25),
	}}, rs
}

func switchCompute(o Options) Result {
	scans, rs := switchWorld()
	o.Today, o.noCovariates = d(1, 10), true
	return Compute(scans, rs, o)
}

func TestWithoutWeightSmoothingADayShowsItsReading(t *testing.T) {
	smoothed := switchCompute(Options{})
	r := switchCompute(Options{NoWeightSmoothing: true})
	for _, key := range []string{"weight_kg", "hydration_kg", "visceral_fat_index"} {
		v := find(t, r, d(1, 2)).Values[key]
		if v.Raw == nil || v.V != *v.Raw || v.Origin != OriginMeasured {
			t.Errorf("%s: %+v, want the reading", key, v)
		}
		if a := find(t, smoothed, d(1, 2)).Values[key]; near(a.V, v.V) {
			t.Errorf("%s: the average %v is the reading, the test proves nothing", key, a.V)
		}
	}
	// Days 5 and 6 are a straight line from 80 (day 4) to 81 (day 7), and day 7's reading is held.
	for day, want := range map[int]float64{6: 80 + 1.0/3, 7: 80 + 2.0/3, 8: 81, 10: 81} {
		if v := find(t, r, d(1, day)).Values["weight_kg"]; !near(v.V, want) {
			t.Errorf("1 January + %d: weight %v, want %v", day-1, v.V, want)
		}
	}
	// Calibration is a switch of its own: the smoother still runs.
	if r.Smoother == nil || len(r.Calibrations) != 1 {
		t.Errorf("smoother %+v, calibrations %v", r.Smoother, r.Calibrations)
	}
}

func TestWithoutDexaCalibrationNothingIsCorrectedFromScans(t *testing.T) {
	scans, rs := switchWorld()
	without := Compute(nil, rs, Options{Today: d(1, 10), noCovariates: true, NoDexaCalibration: true})
	r := switchCompute(Options{NoDexaCalibration: true})
	if r.Smoother != nil || len(r.Calibrations) != 0 {
		t.Errorf("smoother %+v, calibrations %v", r.Smoother, r.Calibrations)
	}
	for _, day := range r.Days {
		if day.Date.Equal(d(1, 3)) {
			continue
		}
		// Every other day is what a user without the scan sees, but for the held A/G ratio.
		got := map[string]Value{}
		for k, v := range day.Values {
			if k != "ag_ratio" {
				got[k] = v
			}
		}
		if want := find(t, without, day.Date).Values; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", day.Date, got, want)
		}
		for _, key := range []string{ffmKey, "fat_mass_kg", "fat_ratio_pct", "lean_mass_kg"} {
			if v := day.Values[key]; v.SD != nil || v.Corrected || v.Scan != nil {
				t.Errorf("%s %s: %+v", day.Date, key, v)
			}
		}
		if v := day.Values["bone_mass_kg"]; v.V != 3.5 || v.SD == nil || !near(*v.SD, boneFormulaNoise*3.5) {
			t.Errorf("%s: bone %+v, want the scale's", day.Date, v)
		}
	}

	scan := find(t, r, d(1, 3)).Values
	for key, want := range map[string]*float64{"weight_kg": scans[0].WeightKg, ffmKey: scans[0].FatFreeMassKg, "bone_mass_kg": scans[0].BoneMassKg} {
		if v := scan[key]; v.V != *want || v.Origin != OriginDexa || v.Scan != nil {
			t.Errorf("scan day %s: %+v, want %v", key, v, *want)
		}
	}
	if v := scan["bone_mass_kg"]; v.SD == nil || !near(*v.SD, *boneScanSD(3)) {
		t.Errorf("scan day bone sd: %+v", v)
	}
	if v := find(t, r, d(1, 9)).Values["ag_ratio"]; !near(v.V, 0.8) || v.Origin != OriginHeld {
		t.Errorf("A/G after the scan: %+v", v)
	}
}

func TestWithBothSwitchesOffTheFatFreeMassIsTheReading(t *testing.T) {
	averaged := find(t, switchCompute(Options{NoDexaCalibration: true}), d(1, 2)).Values[ffmKey]
	v := find(t, switchCompute(Options{NoDexaCalibration: true, NoWeightSmoothing: true}), d(1, 2)).Values[ffmKey]
	if v.V != 65 || near(averaged.V, 65) {
		t.Errorf("fat-free mass %v (averaged %v), want the reading's 65", v.V, averaged.V)
	}
}
