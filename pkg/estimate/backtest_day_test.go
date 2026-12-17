package estimate

// Backtest of the reading choices (ideas 1, 2 and 9): a world whose scale reads the fat-free share
// lower in the evening, with some days that have only an evening reading, and a guest now and then.
// The truth is a body that does not change, so any wobble of the estimate is error.

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

const (
	dayWorldDays        = 240
	dayWorldEveningDrop = 0.02 // fat-free share the evening reads lower: 1.6 pp of body fat at 80 kg
)

func dayWorld(seed uint64) ([]models.ScaleReading, []models.DexaScan) {
	rng := rand.New(rand.NewPCG(seed, 11))
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var rs []models.ScaleReading
	add := func(at time.Time, w, share float64) {
		rs = append(rs, models.ScaleReading{MeasuredAt: at, WeightKg: f(w), FatFreeMassKg: f(w * share), Method: models.MethodScale})
	}
	for i := 0; i < dayWorldDays; i++ {
		date := start.AddDate(0, 0, i)
		morning := rng.Float64() < 0.6
		if morning || i == 30 {
			add(date.Add(7*time.Hour+30*time.Minute), 80+rng.NormFloat64()*0.3, 0.8+rng.NormFloat64()*0.004)
		}
		if !morning || rng.Float64() < 0.5 {
			add(date.Add(19*time.Hour), 80+rng.NormFloat64()*0.3, 0.8-dayWorldEveningDrop+rng.NormFloat64()*0.004)
		}
		if rng.Float64() < 0.03 { // a guest
			add(date.Add(12*time.Hour), 40+rng.NormFloat64(), 0.7)
		}
	}
	at := start.AddDate(0, 0, 30).Add(7*time.Hour + 40*time.Minute)
	scan := models.DexaScan{ID: 1, MeasuredAt: start.AddDate(0, 0, 30), TakenAt: &at, WeightKg: f(80), FatFreeMassKg: f(64), FatMassKg: f(16), FatRatioPct: f(20)}
	return rs, []models.DexaScan{scan}
}

// dayWorldMAE is the mean absolute error of the estimated body fat % (the truth is 20) after the scan.
func dayWorldMAE(m method) float64 {
	sum, n := 0.0, 0
	for seed := uint64(1); seed <= 8; seed++ {
		rs, scans := dayWorld(seed)
		for _, e := range m.compute(scans, rs).Days {
			if v, ok := e.Values["fat_ratio_pct"]; ok && e.Date.After(scans[0].MeasuredAt) {
				sum += math.Abs(v.V - 20)
				n++
			}
		}
	}
	return sum / float64(n)
}

func TestBacktestGuestsAndEveningReadingsAreWorthTheirCorrections(t *testing.T) {
	def := dayWorldMAE(method{opts: Options{noCovariates: true, noForbes: true}})
	keep := dayWorldMAE(method{opts: Options{KeepOutliers: true, noCovariates: true, noForbes: true}})
	cov := dayWorldMAE(method{opts: Options{noForbes: true}})
	t.Logf("MAE of body fat %% on a world with evening bias and guests: default %.3f, outliers kept %.3f, covariates %.3f", def, keep, cov)
	if def >= keep {
		t.Errorf("dropping outliers did not lower the error: %.3f against %.3f", def, keep)
	}
	if cov >= def {
		t.Errorf("the covariates did not lower the error on a world with an evening bias: %.3f against %.3f", cov, def)
	}
}
