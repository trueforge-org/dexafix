package frontend

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestAnEcgIsDrawnInStripsOfFiveSecondsInsideTheirBounds(t *testing.T) {
	samples := make([]float64, 5000) // ten seconds at 500 Hz
	for i := range samples {
		samples[i] = 1000 * math.Sin(float64(i)/15)
	}
	samples[2500] = 1e9 // one spike must not flatten the rest
	tr := buildECGTrace(samples, 500)
	if tr == nil || len(tr.Strips) != 2 || tr.Width != 960 || tr.Height != 2*ecgStripHeight {
		t.Fatalf("trace: %+v", tr)
	}
	num := regexp.MustCompile(`[ML]([\d.]+) ([\d.]+)`)
	for s, strip := range tr.Strips {
		if !strings.HasPrefix(strip.Path, "M") || strip.Label != strconv.Itoa(5*s)+" s" {
			t.Errorf("strip %d: %.30s %q", s, strip.Path, strip.Label)
		}
		top, bottom := float64(s)*ecgStripHeight, float64(s+1)*ecgStripHeight
		spread := 0.0
		for _, m := range num.FindAllStringSubmatch(strip.Path, -1) {
			x, _ := strconv.ParseFloat(m[1], 64)
			y, _ := strconv.ParseFloat(m[2], 64)
			if x < 0 || x > tr.Width || y < top || y > bottom {
				t.Fatalf("strip %d has a point outside it: %v %v", s, x, y)
			}
			spread = math.Max(spread, math.Abs(y-(top+ecgStripHeight/2)))
		}
		if spread < ecgStripHeight/4 {
			t.Errorf("strip %d is flattened by the spike: %.1f", s, spread)
		}
	}
	if !strings.Contains(tr.Summary, "10 seconds at 500 samples per second") {
		t.Errorf("summary %q", tr.Summary)
	}
}

func TestAnEcgThatCannotBeDrawnGivesNoTraceAndALongOneIsCut(t *testing.T) {
	for name, c := range map[string]struct {
		samples []float64
		hz      float64
	}{"no samples": {nil, 500}, "no frequency": {[]float64{1, 2}, 0}, "a frequency that is no number": {[]float64{1, 2}, math.NaN()}} {
		if buildECGTrace(c.samples, c.hz) != nil {
			t.Errorf("%s: a trace", name)
		}
	}
	flat := buildECGTrace([]float64{5, 5, 5, 5}, 1) // all the same: no division by nothing
	if flat == nil || len(flat.Strips) != 1 || strings.Contains(flat.Strips[0].Path, "NaN") {
		t.Errorf("a flat signal: %+v", flat)
	}
	long := buildECGTrace(make([]float64, 20000), 10) // 2000 s: more strips than are drawn
	if long == nil || len(long.Strips) != ecgMaxStrips {
		t.Errorf("a very long recording is drawn in %d strips, want %d", len(long.Strips), ecgMaxStrips)
	}
}

func TestAnEcgViewTellsTheResultTheLengthAndWhereItWasWorn(t *testing.T) {
	wear := 0
	x := models.Series{ID: 9, MeasuredAt: time.Date(2026, 3, 2, 23, 30, 0, 0, time.UTC), N: 15000, SamplingHz: 500, WearPosition: &wear,
		Values: map[string]float64{"ecg_afib_class": 2, "ecg_heart_rate_bpm": 71.6}, Samples: []float64{1, 2, 3}}
	loc, _ := time.LoadLocation("Europe/Amsterdam")
	v := newECGView(3, x, loc, true)
	if v.When != "2026-03-03 00:30" || v.Class != "Inconclusive" || v.HeartRate != "72 bpm" || v.Duration != "30 s" || v.Frequency != "500 Hz" || v.Position != "right wrist" || v.Trace == nil ||
		v.Path != "/u/3/heart/ecg/9" || v.DeletePath != "/u/3/heart/ecg/9/delete" {
		t.Errorf("view: %+v", v)
	}
	bare := newECGView(3, models.Series{ID: 1}, time.UTC, false)
	if bare.Class != "–" || bare.HeartRate != "–" || bare.Duration != "" || bare.Trace != nil {
		t.Errorf("a recording about which nothing is known: %+v", bare)
	}
}

func TestTheHeartRateOfADayIsDrawnAgainstTheTimeOfDayAndBreaksAtGaps(t *testing.T) {
	loc := time.UTC
	day := time.Date(2026, 3, 2, 0, 0, 0, 0, loc)
	pts := []models.SeriesPoint{
		{T: day.Add(time.Hour).Unix(), V: 60}, {T: day.Add(70 * time.Minute).Unix(), V: 64},
		{T: day.Add(20 * time.Hour).Unix(), V: 90}, // more than 20 minutes later: a new line
	}
	c := buildDayChart(&models.Series{Points: pts}, loc, "2026-03-02")
	if c == nil || len(c.Series) != 1 || strings.Count(c.Series[0].Solid, "M") != 2 || len(c.XTicks) != 7 || c.XTicks[0].Label != "00:00" || c.XTicks[6].Label != "00:00" ||
		len(c.Hits) != 3 || c.Hits[0].Date != "01:00" || !strings.Contains(c.Summary, "lowest 60 bpm, highest 90 bpm") {
		t.Fatalf("chart: %+v", c)
	}
	if c.Hits[2].TipX >= c.Hits[2].X { // late in the day: the tooltip sits left of the point
		t.Errorf("tooltip at %v for a point at %v", c.Hits[2].TipX, c.Hits[2].X)
	}
	one := buildDayChart(&models.Series{Points: pts[:1]}, loc, "2026-03-02")
	if one == nil || len(one.Series[0].Dots) != 1 {
		t.Error("a single sample is drawn as a point")
	}
	many := make([]models.SeriesPoint, 1000)
	for i := range many {
		many[i] = models.SeriesPoint{T: day.Add(time.Duration(i) * time.Minute).Unix(), V: 70}
	}
	if c := buildDayChart(&models.Series{Points: many}, loc, "2026-03-02"); len(c.Hits) > maxHitColumns {
		t.Errorf("%d hover targets, at most %d", len(c.Hits), maxHitColumns)
	}
	for name, s := range map[string]*models.Series{"nothing": nil, "no points": {}} {
		if buildDayChart(s, loc, "2026-03-02") != nil {
			t.Errorf("%s: a chart", name)
		}
	}
	if buildDayChart(&models.Series{Points: pts}, loc, "not a day") != nil {
		t.Error("a day that is not a date: a chart")
	}
}

func TestAnEcgWhoseStripsAreRoundedUpDrawsNoEmptyStrip(t *testing.T) {
	// At 0.3 Hz a strip holds 2 samples (1.5 rounded) though five seconds hold 1.5: the count of
	// strips from the duration is then one more than the samples fill.
	tr := buildECGTrace([]float64{1, 2, 3, 4, 5, 6}, 0.3)
	if tr == nil || len(tr.Strips) != 3 {
		t.Fatalf("trace: %+v", tr)
	}
}

func TestTheChartRangeKeepsEveryPointWhenNoDaysAreAsked(t *testing.T) {
	day := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	plots := []plot{{points: []chartPoint{{date: day.AddDate(0, 0, -100)}, {date: day}}}}
	for _, days := range []int{0, -1} {
		if got := inRange(plots, days); len(got[0].points) != 2 {
			t.Errorf("%d days: %d points, want all", days, len(got[0].points))
		}
	}
	if got := inRange(plots, 30); len(got[0].points) != 1 {
		t.Errorf("30 days: %d points, want the newest only", len(got[0].points))
	}
}
