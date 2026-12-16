package frontend

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
)

var overviewStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// weightDays builds n consecutive days, newest first, the way estimate.Compute returns them.
func weightDays(n int, value func(i int) estimate.Value) []estimate.DayEstimate {
	days := make([]estimate.DayEstimate, 0, n)
	for i := n - 1; i >= 0; i-- {
		days = append(days, estimate.DayEstimate{
			Date:   overviewStart.AddDate(0, 0, i),
			Values: map[string]estimate.Value{"weight_kg": value(i)},
		})
	}
	return days
}

func measured(v float64) estimate.Value {
	return estimate.Value{V: v, Origin: estimate.OriginMeasured}
}

func rising(i int) estimate.Value { return measured(80 + float64(i)*0.1) }

func TestOverviewEmpty(t *testing.T) {
	if ov := buildOverview(estimate.Result{}, 1, nil, ""); ov != nil {
		t.Fatalf("want nil, got %+v", ov)
	}
}

func TestTileLatestAndDelta(t *testing.T) {
	ov := buildOverview(estimate.Result{Days: weightDays(40, rising)}, 1, nil, "")
	if len(ov.Tiles) != 1 {
		t.Fatalf("tiles: %+v", ov.Tiles)
	}
	got := ov.Tiles[0]
	if got.Label != "Weight" || got.Value != "83.9" || got.Unit != "kg" || got.Origin != "Measured" {
		t.Errorf("tile: %+v", got)
	}
	if got.Arrow != "↑" || got.Delta != "3.0 kg in 30 days" {
		t.Errorf("delta: %q %q", got.Arrow, got.Delta)
	}
}

func TestTileWithoutComparison(t *testing.T) {
	ov := buildOverview(estimate.Result{Days: weightDays(10, rising)}, 1, nil, "")
	if got := ov.Tiles[0]; got.Arrow != "" || got.Delta != "" {
		t.Errorf("want no delta, got %+v", got)
	}
}

func TestTileOrigin(t *testing.T) {
	tests := []struct {
		value estimate.Value
		want  string
	}{
		{estimate.Value{Origin: estimate.OriginDexa}, "DEXA scan"},
		{estimate.Value{Origin: estimate.OriginMeasured, Corrected: true}, "Measured, corrected to DEXA"},
		{estimate.Value{Origin: estimate.OriginHeld}, "Held since last reading"},
		{estimate.Value{Origin: estimate.OriginHeld, Corrected: true}, "Held, corrected to DEXA"},
	}
	for _, tt := range tests {
		if got := tileOrigin(tt.value); got != tt.want {
			t.Errorf("tileOrigin(%+v) = %q, want %q", tt.value, got, tt.want)
		}
	}
}

func TestDescribeDelta(t *testing.T) {
	if a, d := describeDelta(-1.26, "kg", 30); a != "↓" || d != "1.3 kg in 30 days" {
		t.Errorf("down: %q %q", a, d)
	}
	if a, d := describeDelta(0.01, "kg", 31); a != "→" || d != "No change in 31 days" {
		t.Errorf("flat: %q %q", a, d)
	}
}

func TestLinePathsSplitsByOriginAndGaps(t *testing.T) {
	interpolated := estimate.Value{V: 80, Origin: estimate.OriginInterpolated}
	var pts []chartPoint
	for _, p := range []struct {
		day   int
		value estimate.Value
	}{{0, measured(80)}, {1, measured(80)}, {2, interpolated}, {3, measured(80)}, {5, measured(80)}, {6, measured(80)}} {
		pts = append(pts, chartPoint{overviewStart.AddDate(0, 0, p.day), p.value})
	}
	x := func(d time.Time) float64 { return float64(daysBetween(overviewStart, d)) }
	y := func(float64) float64 { return 1 }

	solid, dashed := linePaths(pts, x, y, 1)
	if want := "M0.0 1.0L1.0 1.0M5.0 1.0L6.0 1.0"; solid != want {
		t.Errorf("solid = %q, want %q", solid, want)
	}
	if want := "M1.0 1.0L2.0 1.0L3.0 1.0"; dashed != want {
		t.Errorf("dashed = %q, want %q", dashed, want)
	}
}

func TestFieldSeriesRange(t *testing.T) {
	days := weightDays(200, rising)
	if got := fieldSeries(days, "weight_kg", 0); len(got) != 200 {
		t.Errorf("all: %d", len(got))
	}
	got := fieldSeries(days, "weight_kg", 90)
	if len(got) != 90 {
		t.Fatalf("90 days: %d", len(got))
	}
	if want := overviewStart.AddDate(0, 0, 199); !got[89].date.Equal(want) || got[0].date.After(got[89].date) {
		t.Errorf("order or end: first %s, last %s", got[0].date, got[89].date)
	}
	if got := fieldSeries(days, "hydration_kg", 90); len(got) != 0 {
		t.Errorf("missing field: %d", len(got))
	}
}

func TestOverviewSelectionFallsBack(t *testing.T) {
	ov := buildOverview(estimate.Result{Days: weightDays(10, rising)}, 7, nil, "nope")
	var checked []string
	for _, g := range ov.Graphs {
		if g.Checked {
			checked = append(checked, g.Key)
		}
	}
	if !reflect.DeepEqual(checked, []string{"weight_kg"}) {
		t.Errorf("a user who never chose gets the weight: %v", checked)
	}
	for _, o := range ov.Ranges {
		if o.Active != (o.Label == "90d") {
			t.Errorf("range %q active = %v", o.Label, o.Active)
		}
	}
	if !strings.HasPrefix(ov.Ranges[0].Href, "/u/7/estimates?") || strings.Contains(ov.Ranges[0].Href, "metric") {
		t.Errorf("href = %q", ov.Ranges[0].Href)
	}
	if ov.ChartsAction != "/u/7/estimates/charts" || ov.RangeKey != "90" || ov.MaxGraphs != estimate.MaxChartFields {
		t.Errorf("picker: %q %q %d", ov.ChartsAction, ov.RangeKey, ov.MaxGraphs)
	}
}

func TestChartSelection(t *testing.T) {
	keys := func(fs []estimate.Field) []string {
		out := []string{}
		for _, f := range fs {
			out = append(out, f.Key)
		}
		return out
	}
	all := make([]string, 0, len(estimate.Fields))
	for i := len(estimate.Fields) - 1; i >= 0; i-- {
		all = append(all, estimate.Fields[i].Key)
	}
	for name, tc := range map[string]struct {
		saved []string
		want  []string
	}{
		"never chosen":        {nil, []string{"weight_kg"}},
		"chose none":          {[]string{}, []string{}},
		"in field order":      {[]string{"bmi", "weight_kg", "weight_kg", "bogus"}, []string{"weight_kg", "bmi"}},
		"capped":              {all, keys(estimate.Fields[:estimate.MaxChartFields])},
		"only unknown fields": {[]string{"bogus"}, []string{}},
	} {
		if got := keys(chartSelection(tc.saved)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// days builds consecutive days, newest first, each holding the given fields.
func multiDays(n int, values func(i int) map[string]estimate.Value) []estimate.DayEstimate {
	out := make([]estimate.DayEstimate, 0, n)
	for i := n - 1; i >= 0; i-- {
		out = append(out, estimate.DayEstimate{Date: overviewStart.AddDate(0, 0, i), Values: values(i)})
	}
	return out
}

func allFields(i int) map[string]estimate.Value {
	vals := map[string]estimate.Value{}
	for k, f := range estimate.Fields {
		vals[f.Key] = measured(float64(10*(k+1)) + float64(i)*0.1)
	}
	return vals
}

func overviewOf(t *testing.T, days int, saved ...string) *overviewView {
	t.Helper()
	ov := buildOverview(estimate.Result{Days: multiDays(days, allFields)}, 1, saved, "all")
	if ov == nil || ov.Chart == nil {
		t.Fatalf("no chart for %v: %+v", saved, ov)
	}
	return ov
}

func TestSeriesWithTheSameUnitShareAnAxis(t *testing.T) {
	ov := overviewOf(t, 20, "weight_kg", "fat_mass_kg", "fat_free_mass_kg")
	c := ov.Chart
	if len(c.Axes) != 1 || len(c.Series) != 3 || ov.Warning != "" {
		t.Fatalf("axes %d, series %d, warning %q", len(c.Axes), len(c.Series), ov.Warning)
	}
	ax := c.Axes[0]
	if !ax.Primary || ax.Class != "" || ax.Caption != "kg" || ax.Anchor != "end" || ax.X != c.PlotLeft {
		t.Errorf("axis: %+v", ax)
	}
	if len(c.Legend) != 3 || !strings.HasSuffix(c.Legend[0].Text, "(kg) · left axis") {
		t.Errorf("legend: %+v", c.Legend)
	}
	for i, s := range c.Series {
		if want := fmt.Sprintf("s%d", i); s.Class != want {
			t.Errorf("series %d class %q", i, s.Class)
		}
	}
	if c.PlotRight != chartWidth-chartPad || c.PlotLeft != chartPad+axisWidth {
		t.Errorf("plot %v..%v", c.PlotLeft, c.PlotRight)
	}
}

func TestAUnitWithMostSeriesGoesLeftTheNextRightAndFurtherOnesStackOutwards(t *testing.T) {
	// kg x2 (left), % (right), m/s (outer left), index without unit (outer right, last).
	ov := overviewOf(t, 20, "weight_kg", "fat_ratio_pct", "bone_mass_kg", "visceral_fat_index", "pulse_wave_velocity_m_s")
	c := ov.Chart
	if len(c.Axes) != 4 {
		t.Fatalf("axes: %+v", c.Axes)
	}
	type pos struct {
		caption, anchor string
		x               float64
	}
	var got []pos
	for _, a := range c.Axes {
		got = append(got, pos{a.Caption, a.Anchor, a.X})
	}
	want := []pos{
		{"kg", "end", c.PlotLeft},
		{"%", "start", c.PlotRight},
		{"m/s", "end", c.PlotLeft - axisWidth},
		{"Visceral fat index", "start", c.PlotRight + axisWidth},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("axes\n got %+v\nwant %+v", got, want)
	}
	if c.PlotLeft != chartPad+2*axisWidth || c.PlotRight != chartWidth-chartPad-2*axisWidth {
		t.Errorf("plot %v..%v", c.PlotLeft, c.PlotRight)
	}
	for i, a := range c.Axes {
		if a.Primary != (i == 0) {
			t.Errorf("axis %d primary = %v", i, a.Primary)
		}
	}
	if c.Axes[0].Class != "" || c.Axes[1].Class == "" || c.Axes[3].Class == "" {
		t.Errorf("an axis takes the colour of its only series: %q %q %q", c.Axes[0].Class, c.Axes[1].Class, c.Axes[3].Class)
	}
	if !strings.Contains(ov.Warning, "4 kinds of values (kg, %, m/s, Visceral fat index)") {
		t.Errorf("warning: %q", ov.Warning)
	}
	where := map[string]bool{}
	for _, l := range c.Legend {
		where[l.Text[strings.LastIndex(l.Text, "· ")+len("· "):]] = true
	}
	for _, w := range []string{"left axis", "right axis", "2nd left axis", "2nd right axis"} {
		if !where[w] {
			t.Errorf("legend lacks %q: %+v", w, c.Legend)
		}
	}
}

func TestEveryFieldWithoutAUnitGetsItsOwnAxisAndTwoUnitsGiveNoWarning(t *testing.T) {
	ov := overviewOf(t, 20, "weight_kg", "fat_ratio_pct")
	if len(ov.Chart.Axes) != 2 || ov.Warning != "" {
		t.Errorf("two units: %d axes, warning %q", len(ov.Chart.Axes), ov.Warning)
	}
	ov = overviewOf(t, 20, "visceral_fat_index", "physique_score", "ag_ratio")
	if len(ov.Chart.Axes) != 3 || ov.Warning == "" {
		t.Errorf("three scales: %d axes, warning %q", len(ov.Chart.Axes), ov.Warning)
	}
	// a plot never collapses, however many axes there are
	ov = overviewOf(t, 20, "weight_kg", "fat_ratio_pct", "bmi", "visceral_fat_index", "physique_score", "ag_ratio", "pulse_wave_velocity_m_s", "hydration_kg")
	if w := ov.Chart.PlotRight - ov.Chart.PlotLeft; len(ov.Chart.Axes) != 7 || w < 400 {
		t.Fatalf("%d axes, plot is %v wide", len(ov.Chart.Axes), w)
	}
}

func TestOverviewPickerFillsUpAndLeavesNothingToDrawWhenNoneIsChosen(t *testing.T) {
	ov := overviewOf(t, 20, "weight_kg", "fat_ratio_pct", "fat_mass_kg", "fat_free_mass_kg", "bone_mass_kg", "lean_mass_kg", "hydration_kg", "visceral_fat_index", "bmi")
	var checked, disabled int
	for _, g := range ov.Graphs {
		if g.Checked {
			checked++
		}
		if g.Disabled {
			disabled++
			if g.Checked {
				t.Errorf("a checked graph is never disabled: %+v", g)
			}
		}
	}
	if checked != estimate.MaxChartFields || disabled != len(estimate.Fields)-estimate.MaxChartFields {
		t.Errorf("%d checked, %d disabled", checked, disabled)
	}
	none := buildOverview(estimate.Result{Days: multiDays(20, allFields)}, 1, []string{}, "all")
	if none.Chart != nil || !strings.Contains(none.Note, "No graph is selected") || len(none.Tiles) == 0 {
		t.Errorf("none chosen: %+v", none)
	}
}

func TestAGraphWithTooLittleDataIsLeftOutAndNamed(t *testing.T) {
	days := multiDays(20, func(i int) map[string]estimate.Value {
		vals := map[string]estimate.Value{"weight_kg": measured(80)}
		if i == 19 {
			vals["bmi"] = measured(25)
		}
		return vals
	})
	ov := buildOverview(estimate.Result{Days: days}, 1, []string{"weight_kg", "bmi"}, "all")
	if ov.Chart == nil || len(ov.Chart.Series) != 1 || ov.Skipped != "Not enough data in this range to draw: bmi." {
		t.Fatalf("overview: %+v", ov)
	}
	if ov.Chart.Series[0].Class != "s0" || len(ov.Chart.Legend) != 0 {
		t.Errorf("one series: %+v %+v", ov.Chart.Series, ov.Chart.Legend)
	}
	both := buildOverview(estimate.Result{Days: days}, 1, []string{"bmi"}, "all")
	if both.Chart != nil || both.Note != "Not enough bmi data in this range to draw a trend." {
		t.Errorf("nothing drawable: %+v", both)
	}
}

func TestTooltipsListEverySeriesOfTheDayAndFitTheChart(t *testing.T) {
	days := multiDays(10, func(i int) map[string]estimate.Value {
		vals := map[string]estimate.Value{"weight_kg": measured(80 + float64(i)), "fat_ratio_pct": {V: 20, Origin: estimate.OriginInterpolated, Corrected: true}}
		if i >= 5 { // PWV starts later
			vals["pulse_wave_velocity_m_s"] = estimate.Value{V: 7.25, Origin: estimate.OriginDexa}
		}
		if i == 9 {
			vals["fat_ratio_pct"] = estimate.Value{V: 20, Origin: estimate.OriginHeld}
		}
		return vals
	})
	ov := buildOverview(estimate.Result{Days: days}, 1, []string{"weight_kg", "fat_ratio_pct", "pulse_wave_velocity_m_s"}, "all")
	c := ov.Chart
	byDate := map[string]hitColumn{}
	for _, h := range c.Hits {
		byDate[h.Date] = h
	}
	early, late := byDate[overviewStart.Format(dateLayout)], byDate[overviewStart.AddDate(0, 0, 9).Format(dateLayout)]
	if len(early.Lines) != 2 || len(early.Dots) != 2 {
		t.Errorf("a day before PWV has two lines: %+v", early.Lines)
	}
	if len(late.Lines) != 3 || len(late.Dots) != 3 {
		t.Fatalf("the last day has three lines: %+v", late.Lines)
	}
	if got := late.Lines[1].Rest; got != "Body fat · held" {
		t.Errorf("held: %q", got)
	}
	if got := late.Lines[2].Value + "|" + late.Lines[2].Rest; got != "7.25 m/s|PWV · DEXA" {
		t.Errorf("dexa: %q", got)
	}
	if got := early.Lines[1].Rest; got != "Body fat · interpolated, corrected" {
		t.Errorf("interpolated and corrected: %q", got)
	}
	for _, h := range c.Hits {
		if h.TipHeight != tipLineHeight*float64(len(h.Lines)+1)+12 || h.TipY < chartTop || h.TipY+h.TipHeight > chartBottom+0.1 {
			t.Fatalf("tooltip outside the plot: %+v", h)
		}
		if h.TipX < 0 || h.TipX+c.TipWidth > chartWidth {
			t.Fatalf("tooltip outside the chart: x %v width %v", h.TipX, c.TipWidth)
		}
		for _, l := range h.Lines {
			if l.TextX <= l.KeyX || l.Y > h.TipY+h.TipHeight {
				t.Fatalf("line outside the tooltip: %+v in %+v", l, h)
			}
		}
	}
	if !c.HasMarkers || !strings.Contains(c.Summary, "Weight over all time") || !strings.Contains(c.Summary, "PWV over all time") {
		t.Errorf("markers %v, summary %q", c.HasMarkers, c.Summary)
	}
	if !c.HasDashed {
		t.Error("an interpolated series draws dashed")
	}
}

func TestOverviewTooFewPoints(t *testing.T) {
	ov := buildOverview(estimate.Result{Days: weightDays(1, rising)}, 1, nil, "")
	if ov.Chart != nil || ov.Note == "" || len(ov.Tiles) != 1 {
		t.Errorf("overview: %+v", ov)
	}
}

func TestChartCapsHitColumns(t *testing.T) {
	ov := buildOverview(estimate.Result{Days: weightDays(1000, rising)}, 1, nil, "all")
	hits := ov.Chart.Hits
	if len(hits) > maxHitColumns {
		t.Fatalf("hits: %d", len(hits))
	}
	if want := overviewStart.AddDate(0, 0, 999).Format(dateLayout); hits[len(hits)-1].Date != want {
		t.Errorf("last hit %s, want %s", hits[len(hits)-1].Date, want)
	}
	for _, h := range hits {
		if h.Left < ov.Chart.PlotLeft || h.Left+h.Width > ov.Chart.PlotRight+0.2 {
			t.Fatalf("hit outside plot: %+v", h)
		}
	}
}

func TestNiceTicksCoverRange(t *testing.T) {
	for _, r := range [][2]float64{{78.2, 83.9}, {80, 80}, {0.4, 0.9}, {0, 120}} {
		ticks, _ := niceTicks(r[0], r[1], chartYTickCount)
		if ticks[0] > r[0] || ticks[len(ticks)-1] < r[1] || len(ticks) < 2 {
			t.Errorf("niceTicks(%v) = %v", r, ticks)
		}
		if ticks[0] < 0 {
			t.Errorf("niceTicks(%v) goes negative: %v", r, ticks)
		}
	}
}

// A range a few ULPs wide (identical readings averaged over different window sizes) used to make
// niceTicks loop forever.
func TestNiceTicksTinyRange(t *testing.T) {
	lo := 2.9999999999999996
	for _, r := range [][2]float64{{lo, 3.0}, {0.1 + 0.1 + 0.1, 0.3}, {1e-12, 2e-12}} {
		done := make(chan []float64, 1)
		go func() { ticks, _ := niceTicks(r[0], r[1], chartYTickCount); done <- ticks }()
		select {
		case ticks := <-done:
			if len(ticks) < 2 || len(ticks) > 50 {
				t.Errorf("niceTicks(%v) = %v", r, ticks)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("niceTicks(%v) did not finish", r)
		}
	}
}

func TestInitial(t *testing.T) {
	for in, want := range map[string]string{"bob": "B", "  ann": "A", "élan": "É", "": "?"} {
		if got := initial(in); got != want {
			t.Errorf("initial(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDaysInRange(t *testing.T) {
	days := weightDays(200, func(int) estimate.Value { return estimate.Value{} })
	for _, tt := range []struct{ rangeDays, want int }{{30, 30}, {90, 90}, {365, 200}, {0, 200}} {
		got := daysInRange(days, tt.rangeDays)
		if len(got) != tt.want || !got[0].Date.Equal(days[0].Date) {
			t.Errorf("range %d: %d days starting %v", tt.rangeDays, len(got), got[0].Date)
		}
	}
	if got := daysInRange(nil, 30); len(got) != 0 {
		t.Errorf("no days: %d", len(got))
	}
}

func TestAFieldThatIsNotKnownFallsBackToTheFirstOne(t *testing.T) {
	if got := fieldOrDefault("no_such_field"); got.Key != estimate.Fields[0].Key {
		t.Fatalf("got %q, want %q", got.Key, estimate.Fields[0].Key)
	}
	if got := fieldOrDefault(estimate.Fields[1].Key); got.Key != estimate.Fields[1].Key {
		t.Fatalf("a known field: %q", got.Key)
	}
}

func TestTheChartSpansTheEarliestAndLatestPointOfAnySeries(t *testing.T) {
	day := func(n int) chartPoint {
		return chartPoint{date: overviewStart.AddDate(0, 0, n), value: measured(float64(80 + n))}
	}
	// The first series covers the middle; the second starts before it and ends after it.
	plots := []plot{
		{field: estimate.Fields[0], class: "s0", points: []chartPoint{day(10), day(20)}},
		{field: estimate.Fields[1], class: "s1", points: []chartPoint{day(0), day(30)}},
	}
	c, _ := buildChart(plots, "30 days")
	if c == nil || len(c.Series) != 2 {
		t.Fatalf("the chart: %+v", c)
	}
	// The x-axis runs over all 30 days: the second series' first point is at the left edge of the
	// plot and its last at the right edge.
	if len(c.XTicks) < 2 {
		t.Fatalf("ticks: %+v", c.XTicks)
	}
	firstTick, lastTick := c.XTicks[0], c.XTicks[len(c.XTicks)-1]
	if firstTick.Label != "1 Jan" || lastTick.Label != "31 Jan" || firstTick.X >= lastTick.X {
		t.Errorf("the axis does not span the earliest to the latest point: %+v", c.XTicks)
	}
}
