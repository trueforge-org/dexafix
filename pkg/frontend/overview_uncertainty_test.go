package frontend

import (
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

func fp(v float64) *float64 { return &v }

// sdDays are n days of body fat % with a standard deviation of sd on each, except where skip says no.
func sdDays(n int, sd float64, skip func(i int) bool) []estimate.DayEstimate {
	ds := weightDays(n, func(i int) estimate.Value { return estimate.Value{V: 80, Origin: estimate.OriginMeasured} })
	for i := range ds {
		idx := len(ds) - 1 - i // the days are newest first
		v := estimate.Value{V: 20 + float64(idx)*0.1, Origin: estimate.OriginMeasured}
		if skip == nil || !skip(idx) {
			v.SD = fp(sd)
		}
		ds[i].Values["fat_ratio_pct"] = v
	}
	return ds
}

func bodyFatOverview(t *testing.T, ds []estimate.DayEstimate, show uncertaintyView) *overviewView {
	t.Helper()
	ov := buildOverviewWith(estimate.Result{Days: ds}, 3, []string{"fat_ratio_pct"}, "all", show)
	if ov == nil || ov.Chart == nil {
		t.Fatalf("no chart: %+v", ov)
	}
	return ov
}

func TestTheOverviewOffersTheUncertaintyOnlyWhenTheEstimatesHaveOne(t *testing.T) {
	with := bodyFatOverview(t, sdDays(10, 0.5, nil), uncertaintyView{Chart: true, Tiles: false})
	if !with.HasSD || !with.SDChart || with.SDTiles || with.UncertaintyAction != "/u/3/estimates/uncertainty" {
		t.Errorf("options: %+v", with)
	}
	without := buildOverview(estimate.Result{Days: weightDays(10, rising)}, 3, nil, "all")
	if without.HasSD || without.Chart.Series[0].Band != "" {
		t.Errorf("no standard deviation, yet the options or a band: %+v", without)
	}
}

func TestTheOverviewOffersTheUncertaintyForAnSDOnTheBoneMassAlone(t *testing.T) {
	ds := weightDays(10, rising)
	for i := range ds {
		ds[i].Values["bone_mass_kg"] = estimate.Value{V: 3, Origin: estimate.OriginHeld, SD: fp(0.03)}
	}
	ov := buildOverviewWith(estimate.Result{Days: ds}, 3, []string{"bone_mass_kg"}, "all", uncertaintyView{Chart: true})
	if ov == nil || !ov.HasSD {
		t.Errorf("a bone mass sd should offer the options: %+v", ov)
	}
}

func TestTheTilesShowThePlusMinusUnlessTheUserHidesIt(t *testing.T) {
	ds := sdDays(10, 0.5, nil)
	on := buildOverviewWith(estimate.Result{Days: ds}, 3, nil, "all", uncertaintyView{Tiles: true})
	off := buildOverviewWith(estimate.Result{Days: ds}, 3, nil, "all", uncertaintyView{})
	var shown, hidden []string
	for _, tile := range on.Tiles {
		shown = append(shown, tile.Label+"="+tile.PlusMinus)
	}
	for _, tile := range off.Tiles {
		hidden = append(hidden, tile.Label+"="+tile.PlusMinus)
	}
	if got := strings.Join(shown, " "); !strings.Contains(got, "Body fat=0.50") || !strings.Contains(got, "Weight=") || strings.Contains(got, "Weight=0") {
		t.Errorf("shown: %s", got)
	}
	if got := strings.Join(hidden, " "); strings.Contains(got, "0.50") {
		t.Errorf("hidden: %s", got)
	}
}

func TestTheBandIsOneShapePerRunOfDaysWithAStandardDeviation(t *testing.T) {
	ov := bodyFatOverview(t, sdDays(12, 0.5, func(i int) bool { return i == 5 || i == 11 }), uncertaintyView{Chart: true})
	band := ov.Chart.Series[0].Band
	// Days 0-4 are one run, day 5 has none, days 6-10 another, and day 11 alone makes no shape.
	if strings.Count(band, "M") != 2 || strings.Count(band, "Z") != 2 || !strings.HasSuffix(band, "Z") {
		t.Errorf("band: %s", band)
	}
	hidden := bodyFatOverview(t, sdDays(12, 0.5, nil), uncertaintyView{})
	if hidden.Chart.Series[0].Band != "" {
		t.Error("a hidden band was drawn")
	}
	// A deviation larger than the plot is kept inside it.
	huge := bandPath([]chartPoint{{overviewStart, estimate.Value{V: 1, SD: fp(1)}}, {overviewStart.AddDate(0, 0, 1), estimate.Value{V: 1, SD: fp(1)}}},
		func(time.Time) float64 { return 100 }, func(v float64) float64 { return v * 5000 })
	if !strings.Contains(huge, " 270.0") || strings.Contains(huge, "5000") {
		t.Errorf("not clamped: %s", huge)
	}
}

func TestTheTooltipSaysTheDeviationAndTheScanAndTheMarkerIsAtTheScan(t *testing.T) {
	ds := sdDays(10, 0.5, nil)
	scan := 23.0
	ds[3].Values["fat_ratio_pct"] = estimate.Value{V: 21, Origin: estimate.OriginDexa, SD: fp(0.5), Scan: &scan}
	ov := bodyFatOverview(t, ds, uncertaintyView{Chart: true})
	var tip, key string
	for _, h := range ov.Chart.Hits {
		for _, l := range h.Lines {
			if strings.Contains(l.Rest, "scan 23.00") {
				tip, key = l.Value, l.Rest
			}
		}
	}
	if !strings.Contains(tip, "± 0.50") || !strings.Contains(key, "DEXA, scan 23.00") {
		t.Errorf("tooltip: %q %q", tip, key)
	}
	if got := ov.Chart.Series[0].Markers; len(got) != 1 {
		t.Fatalf("markers: %+v", got)
	}
	var dotY float64
	for _, h := range ov.Chart.Hits {
		if h.Date == ds[3].Date.Format(dateLayout) {
			dotY = h.Dots[0].Y
		}
	}
	if m := ov.Chart.Series[0].Markers[0]; !(m.Y < dotY) {
		t.Errorf("the scan said 23, the model 21: the marker (y %.1f) should be above the dot (y %.1f)", m.Y, dotY)
	}
	plain := bodyFatOverview(t, sdDays(10, 0.5, nil), uncertaintyView{})
	for _, h := range plain.Chart.Hits {
		for _, l := range h.Lines {
			if strings.Contains(l.Value, "±") {
				t.Fatalf("a hidden deviation is in the tooltip: %q", l.Value)
			}
		}
	}
}

func TestTheSmootherCardWordsTheBiasOfEachScale(t *testing.T) {
	fit := &estimate.SmootherFit{Scans: 2, Iterations: 9, Groups: []estimate.SmootherGroup{
		{Method: "scale", Bias: 0.027, BiasSD: 0.004, Noise: 0.0045},
		{Method: "scale", AthleteMode: true, Bias: -0.01, BiasSD: 0.006, Noise: 0.005},
	}}
	lines := smootherLines(fit, nil, units.Kilogram)
	if len(lines) != 3 || !strings.Contains(lines[0], "2 scans, 9 fitting rounds") || !strings.Contains(lines[0], "fat-free mass as a share of your weight") {
		t.Fatalf("lines: %q", lines)
	}
	if !strings.Contains(lines[1], "reads the fat-free share of the weight 2.7 ± 0.4 points higher than DEXA, and one reading varies by about 0.4 points from day to day") || strings.Contains(lines[1], " kg") {
		t.Errorf("without a weight the bias is in points only: %q", lines[1])
	}
	if !strings.Contains(lines[2], "athlete") || !strings.Contains(lines[2], "1.0 ± 0.6 points lower than DEXA") {
		t.Errorf("athlete scale: %q", lines[2])
	}
	w := 80.0
	lines = smootherLines(fit, &w, units.Kilogram)
	if !strings.Contains(lines[1], "higher than DEXA: fat-free mass 2.2 ± 0.3 kg higher at 80.0 kg, so fat mass 2.2 kg and body fat 2.7 points lower, and one reading varies by about 0.4 points (0.4 kg) from day to day") {
		t.Errorf("a scale that reads the share high reads fat mass and body fat low: %q", lines[1])
	}
	if !strings.Contains(lines[2], "1.0 ± 0.6 points lower than DEXA: fat-free mass 0.8 ± 0.5 kg lower at 80.0 kg, so fat mass 0.8 kg and body fat 1.0 points higher") {
		t.Errorf("athlete scale in kilograms: %q", lines[2])
	}
	zero := 0.0
	if got := smootherLines(fit, &zero, units.Kilogram); strings.Contains(got[1], " kg") {
		t.Errorf("a weight of zero is no weight: %q", got[1])
	}
}
