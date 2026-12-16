package estimate

import (
	"math"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// boneWorld is steadyWorld with two scans that have bone (3 kg), on days 20 and 100.
func boneWorld() ([]models.DexaScan, []models.ScaleReading) {
	_, rs := steadyWorld()
	return []models.DexaScan{
		scanOf(1, d(1, 1).AddDate(0, 0, 20), 80, 23),
		scanOf(2, d(1, 1).AddDate(0, 0, 100), 80, 23),
	}, rs
}

func TestTheBoneMassFromScansHasAStandardDeviationEvenWithoutTheSmoother(t *testing.T) {
	scans, rs := boneWorld()
	r := Compute(scans, rs, Options{Today: d(1, 1).AddDate(0, 0, 119)})
	day := func(n int) Value { return find(t, r, d(1, 1).AddDate(0, 0, n)).Values["bone_mass_kg"] }
	sd := func(n int) float64 {
		v := day(n)
		if v.SD == nil {
			t.Fatalf("day %d: bone %+v has no sd", n, v)
		}
		return *v.SD
	}
	const perDay = boneDrift * boneDrift / 365
	// On a scan: the scan's own error, 1 % of 3 kg.
	if v := day(20); v.Origin != OriginDexa || v.V != 3 || !near(sd(20), 0.03) {
		t.Errorf("scan day: %+v", v)
	}
	// Halfway between two scans: both errors, half each, and a Brownian bridge for the drift.
	want := 3 * math.Sqrt(boneScanNoise*boneScanNoise*0.5+perDay*40*40/80)
	if v := day(60); v.Origin != OriginInterpolated || !near(sd(60), want) {
		t.Errorf("midway: %+v, want sd %v", v, want)
	}
	// Next to a scan the line is nearly that scan's value, so it is nearly as unsure as the scan; halfway
	// the two scans' errors average out, which beats the drift that has had time to add up.
	if !(sd(60) < sd(21) && sd(21) < sd(20)) {
		t.Errorf("sd midway %v, next to the scan %v, on it %v", sd(60), sd(21), sd(20))
	}
	// After the last scan the value is held and the drift grows with the days.
	want = 3 * math.Sqrt(boneScanNoise*boneScanNoise+perDay*19)
	if v := day(119); v.Origin != OriginHeld || !near(sd(119), want) || !(sd(119) > sd(110)) {
		t.Errorf("after the last scan: %+v, want sd %v", v, want)
	}
	// Before the first scan, the same from the other side.
	want = 3 * math.Sqrt(boneScanNoise*boneScanNoise+perDay*5)
	if v := day(15); v.Origin != OriginHeld || !near(sd(15), want) {
		t.Errorf("before the first scan: %+v, want sd %v", v, want)
	}
	// Without the smoother only the bone mass has one: lean mass would claim a certainty it lacks.
	for _, k := range []string{ffmKey, "fat_mass_kg", "fat_ratio_pct", "lean_mass_kg"} {
		if v := find(t, r, d(1, 1).AddDate(0, 0, 60)).Values[k]; v.SD != nil {
			t.Errorf("%s has an sd without the smoother: %+v", k, v)
		}
	}
}

func TestTheLeanMassCombinesTheErrorsOfFatFreeMassAndBoneWithTheSmoother(t *testing.T) {
	scans, rs := boneWorld()
	r := Compute(scans, rs, Options{Today: d(1, 1).AddDate(0, 0, 119), Kalman: true})
	v := find(t, r, d(1, 1).AddDate(0, 0, 60)).Values
	ffm, bone, lean := v[ffmKey], v["bone_mass_kg"], v["lean_mass_kg"]
	if ffm.SD == nil || bone.SD == nil || lean.SD == nil {
		t.Fatalf("ffm %+v, bone %+v, lean %+v", ffm, bone, lean)
	}
	if want := math.Hypot(*ffm.SD, *bone.SD); !near(*lean.SD, want) || !(*lean.SD > *ffm.SD) {
		t.Errorf("lean sd %v, want %v", *lean.SD, want)
	}
}

// scaleBoneWorld is readings that carry the scale's bone mass (3.7 kg, 80 kg at 20 % fat) and one scan
// without bone.
func scaleBoneWorld() ([]models.DexaScan, []models.ScaleReading) {
	scans, rs := steadyWorld()
	for i := range rs {
		rs[i].BoneMassKg = f(3.7)
		rs[i].FatFreeMassKg = f(64)
	}
	scans[0].BoneMassKg = nil
	return scans, rs
}

func TestTheScalesBoneMassHasAWideStandardDeviation(t *testing.T) {
	scans, rs := scaleBoneWorld()
	day := d(1, 1).AddDate(0, 0, 10)

	off := find(t, Compute(scans, rs, Options{Today: d(1, 1).AddDate(0, 0, 119)}), day).Values
	bone := off["bone_mass_kg"]
	if !near(bone.V, 3.7) || bone.SD == nil || !near(*bone.SD, 0.1*bone.V) {
		t.Errorf("without a bone scan the sd is the formula's 10 %%: %+v", bone)
	}
	if off["lean_mass_kg"].SD != nil {
		t.Errorf("lean mass has an sd without the smoother: %+v", off["lean_mass_kg"])
	}

	on := find(t, Compute(scans, rs, Options{Today: d(1, 1).AddDate(0, 0, 119), Kalman: true}), day).Values
	ffm, bone, lean := on[ffmKey], on["bone_mass_kg"], on["lean_mass_kg"]
	if ffm.SD == nil || bone.SD == nil || lean.SD == nil {
		t.Fatalf("ffm %+v, bone %+v, lean %+v", ffm, bone, lean)
	}
	want := math.Hypot(0.1*bone.V, boneFormulaSlope**ffm.SD)
	if !near(*bone.SD, want) || !(*bone.SD > 0.1*bone.V) {
		t.Errorf("with the smoother the sd also carries the fat-free mass's: %v, want %v", *bone.SD, want)
	}
	if want := math.Hypot(*ffm.SD, *bone.SD); !near(*lean.SD, want) {
		t.Errorf("lean sd %v, want %v", *lean.SD, want)
	}
}

func TestADayWithoutBoneMassHasNoBoneStandardDeviation(t *testing.T) {
	vals := map[string]Value{ffmKey: {V: 60}}
	boneFormulaSD(vals)
	if _, ok := vals["bone_mass_kg"]; ok {
		t.Errorf("a bone mass appeared: %+v", vals)
	}
	if got := boneScanSD(-3); !near(*got, 0.03) {
		t.Errorf("sd of a negative value: %v", *got)
	}
}
