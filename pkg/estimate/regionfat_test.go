package estimate

import (
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func fp(v float64) *float64 { return &v }

func TestUserRegionSharesUsesTheMedianOfTheScansThatHaveBoth(t *testing.T) {
	def := RegionShares{Android: 0.1, Gynoid: 0.2}
	scans := []models.DexaScan{
		// android: 3 / 0.30 / 100 = 0.10, gynoid: 6 / 0.30 / 100 = 0.20
		{WeightKg: fp(100), AndroidFatPct: fp(30), AndroidFatMassKg: fp(3), GynoidFatPct: fp(30), GynoidFatMassKg: fp(6)},
		// android: 4.8 / 0.40 / 80 = 0.15
		{WeightKg: fp(80), AndroidFatPct: fp(40), AndroidFatMassKg: fp(4.8)},
		// android: 5.4 / 0.30 / 100 = 0.18
		{WeightKg: fp(100), AndroidFatPct: fp(30), AndroidFatMassKg: fp(5.4)},
		// no mass, no weight, a zero percentage and an impossible share are all ignored
		{WeightKg: fp(80), AndroidFatPct: fp(40)},
		{AndroidFatPct: fp(40), AndroidFatMassKg: fp(5)},
		{WeightKg: fp(80), AndroidFatPct: fp(0), AndroidFatMassKg: fp(5)},
		{WeightKg: fp(80), AndroidFatPct: fp(10), AndroidFatMassKg: fp(70)},
	}
	got := UserRegionShares(scans, def)
	if d := got.Android - 0.15; d > 1e-9 || d < -1e-9 {
		t.Errorf("android share = %v, want the median 0.15", got.Android)
	}
	if d := got.Gynoid - 0.2; d > 1e-9 || d < -1e-9 {
		t.Errorf("gynoid share = %v, want 0.2", got.Gynoid)
	}
}

func TestUserRegionSharesAveragesTheTwoMiddleOnesOfAnEvenCount(t *testing.T) {
	scans := []models.DexaScan{
		{WeightKg: fp(100), AndroidFatPct: fp(50), AndroidFatMassKg: fp(5)},   // 0.10
		{WeightKg: fp(100), AndroidFatPct: fp(50), AndroidFatMassKg: fp(7.5)}, // 0.15
	}
	got := UserRegionShares(scans, RegionShares{Android: 0.9, Gynoid: 0.3})
	if d := got.Android - 0.125; d > 1e-9 || d < -1e-9 {
		t.Errorf("android share = %v, want 0.125", got.Android)
	}
	if got.Gynoid != 0.3 {
		t.Errorf("gynoid share = %v, want the default 0.3 when no scan has it", got.Gynoid)
	}
}

func TestFillRegionFatMassOnlyFillsWhatIsMissingAndMarksIt(t *testing.T) {
	sh := RegionShares{Android: 0.10, Gynoid: 0.20}
	scans := []models.DexaScan{
		{WeightKg: fp(80), AndroidFatPct: fp(35), GynoidFatPct: fp(40)},                            // both filled
		{WeightKg: fp(80), AndroidFatPct: fp(35), AndroidFatMassKg: fp(3.1), GynoidFatPct: fp(40)}, // android kept
		{AndroidFatPct: fp(35)}, // no weight
		{WeightKg: fp(80)},      // no percentage
	}
	FillRegionFatMass(scans, sh)

	if g := scans[0].AndroidFatMassKg; g == nil || *g != 2.8 || !scans[0].AndroidFatMassEstimated {
		t.Errorf("android of scan 0 = %v (estimated %v), want 2.8 estimated", g, scans[0].AndroidFatMassEstimated)
	}
	if g := scans[0].GynoidFatMassKg; g == nil || *g != 6.4 || !scans[0].GynoidFatMassEstimated {
		t.Errorf("gynoid of scan 0 = %v (estimated %v), want 6.4 estimated", g, scans[0].GynoidFatMassEstimated)
	}
	if g := scans[1].AndroidFatMassKg; g == nil || *g != 3.1 || scans[1].AndroidFatMassEstimated {
		t.Errorf("a stored android mass must stay as it is, got %v (estimated %v)", g, scans[1].AndroidFatMassEstimated)
	}
	if !scans[1].GynoidFatMassEstimated {
		t.Error("the missing gynoid mass of scan 1 should be filled")
	}
	for _, i := range []int{2, 3} {
		if scans[i].AndroidFatMassKg != nil || scans[i].AndroidFatMassEstimated {
			t.Errorf("scan %d has no weight or no percentage and must stay empty", i)
		}
	}
}

func TestFillRegionFatMassDoesNothingWithoutAShare(t *testing.T) {
	scans := []models.DexaScan{{WeightKg: fp(80), AndroidFatPct: fp(35), GynoidFatPct: fp(40)}}
	FillRegionFatMass(scans, RegionShares{})
	if scans[0].AndroidFatMassKg != nil || scans[0].GynoidFatMassKg != nil {
		t.Error("an unknown share must not produce a value")
	}
}
