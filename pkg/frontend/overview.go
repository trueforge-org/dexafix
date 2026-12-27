package frontend

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

const (
	// deltaDays is how far back a tile compares; deltaSlackDays is how much older than that the
	// comparison day may be before the change is left out.
	deltaDays      = 30
	deltaSlackDays = 7

	// maxHitColumns caps the hover targets in the chart. The line itself keeps every point.
	maxHitColumns = 240

	chartWidth      = 960.0
	chartHeight     = 300.0
	chartPad        = 12.0 // free space at the outer edge of the chart
	axisWidth       = 48.0 // room of one y-axis beside the plot
	chartTop        = 24.0
	chartBottom     = chartHeight - 30
	chartYTickCount = 5
	chartXTickCount = 4

	// maxChartFields is how many graphs one chart draws: one categorical colour each.
	maxChartFields = estimate.MaxChartFields

	tipMinWidth   = 150.0
	tipLineHeight = 20.0
	tipGap        = 12.0
	tipCharWidth  = 7.4 // average width of a tooltip character
)

// defaultChartFields is what the chart shows until the user chooses.
var defaultChartFields = []string{"weight_kg"}

// tileFields are the measurements summarised at the top of the estimates page.
var tileFields = []string{"weight_kg", "fat_ratio_pct", "fat_mass_kg", "fat_free_mass_kg"}

// chartRange is a selectable time window of the chart and the daily table.
type chartRange struct {
	Key, Label, Desc string
	Days             int
}

// chartRanges are the selectable windows. Days 0 means the whole series.
var chartRanges = []chartRange{
	{"30", "30d", "the last 30 days", 30},
	{"90", "90d", "the last 90 days", 90},
	{"365", "1y", "the last year", 365},
	{"all", "All", "all time", 0},
}

// overviewView is the summary shown above the estimates table.
type overviewView struct {
	Tiles  []tileView
	Graphs []graphOption
	Ranges []chartOption
	Chart  *chartView
	Note   string // shown instead of the chart when there is too little data
	// Skipped names the selected graphs that have too little data in the range to be drawn.
	Skipped string
	// Warning is shown when the chart mixes more kinds of values than two axes can carry.
	Warning      string
	ChartsAction string // where the graph picker posts
	RangeKey     string // the range the picker returns to
	MaxGraphs    int
	// HasSD says the estimates carry a standard deviation (the bone mass always does), so that the
	// uncertainty options are offered; SDChart and SDTiles are what the user chose to see.
	HasSD             bool
	SDChart, SDTiles  bool
	UncertaintyAction string // where the uncertainty options post
}

// uncertaintyView is what a user chose to see of the uncertainty of the estimates.
type uncertaintyView struct {
	Chart, Tiles bool
	Weight       units.Weight // the units the values are shown in
}

type tileView struct {
	Label  string
	Value  string
	Unit   string
	Origin string
	Arrow  string // empty when there is nothing to compare with
	Delta  string
	// PlusMinus is the standard deviation of the value, empty when it has none or the user hides it.
	PlusMinus string
}

// chartOption is a range link above the chart.
type chartOption struct {
	Label  string
	Href   string
	Active bool
}

// graphOption is one checkbox of the graph picker.
type graphOption struct {
	Key, Label, Unit string
	Checked          bool
	Disabled         bool // the chart is full and this one is not on it
}

// chartView holds a chart's geometry, ready to be written out as SVG.
type chartView struct {
	Summary string // text alternative of the chart

	Width, Height       float64
	PlotLeft, PlotRight float64
	PlotTop, PlotBottom float64
	PlotHeight          float64
	TipWidth            float64
	XLabelY             float64
	Axes                []axisView
	XTicks              []xTick
	Series              []seriesView
	Legend              []legendEntry // empty for a single series
	Hits                []hitColumn
	HasDashed           bool
	HasMarkers          bool
}

// axisView is one y-axis. The first one carries the grid.
type axisView struct {
	X, LabelX     float64
	Anchor        string
	Class         string // the colour of its only series, empty when it is shared
	Primary       bool
	Ticks         []yTick
	Caption       string
	CaptionX      float64
	CaptionY      float64
	CaptionAnchor string
}

type seriesView struct {
	Dots          []chartMark // a point at every value, when the series asks for them
	Class         string      // s0, s1, ...: the colour slot
	Solid, Dashed string      // SVG path data
	Band          string      // SVG path data of the band of one standard deviation, empty when it is not drawn
	Markers       []chartMark
}

type legendEntry struct{ Class, Text string }

type yTick struct {
	Y, LabelY float64
	Label     string
}

type xTick struct {
	X      float64
	Label  string
	Anchor string
}

type chartMark struct{ X, Y float64 }

// hitColumn is the hover target of one day, with the crosshair, dots and tooltip it reveals.
type hitColumn struct {
	Left, Width      float64
	X                float64
	TipX, TipY       float64
	TipHeight, TextX float64
	DateY            float64
	Date             string
	Dots             []hitDot
	Lines            []tipLine
}

type hitDot struct {
	Y     float64
	Class string
}

// tipLine is one series in a tooltip: a colour key, the value in bold and what it is.
type tipLine struct {
	Y, KeyX, KeyY, TextX float64
	Class                string
	Value, Rest          string
}

type chartPoint struct {
	date  time.Time
	value estimate.Value
}

// selectedRange returns the range with the given key, or 90 days for an unknown key.
func selectedRange(key string) chartRange {
	for _, r := range chartRanges {
		if r.Key == key {
			return r
		}
	}
	return chartRanges[1]
}

// pageDays is how many days of estimates the estimates page needs for a chart range, so that the
// rest need not cross the network: the range itself, and at least what the tiles compare with
// (deltaDays back, plus the slack, plus the newest day). 0 means every day.
func pageDays(r chartRange) int {
	if r.Days <= 0 {
		return 0
	}
	return max(r.Days, deltaDays+deltaSlackDays+1)
}

// daysInRange returns the part of days (newest first) within rangeDays of the newest day. A
// rangeDays of 0 returns all of them.
func daysInRange(days []estimate.DayEstimate, rangeDays int) []estimate.DayEstimate {
	return estimate.WithinDays(days, rangeDays)
}

// chartSelection returns the fields to draw for a saved choice: the known ones, once each, in the
// order of estimate.Fields and at most maxChartFields. A user who never chose (nil) gets the
// default; one who chose none (empty) gets none.
func chartSelection(saved []string) []estimate.Field {
	if saved == nil {
		saved = defaultChartFields
	}
	chosen := make(map[string]bool, len(saved))
	for _, k := range saved {
		chosen[k] = true
	}
	var fields []estimate.Field
	for _, f := range estimate.Fields {
		if chosen[f.Key] && len(fields) < maxChartFields {
			fields = append(fields, f)
		}
	}
	return fields
}

// buildOverview summarises a result for the saved graph choice and the given range. An unknown
// range falls back to the default, and nil is returned when there is nothing to summarise.
func buildOverview(res estimate.Result, userID int64, saved []string, rng string) *overviewView {
	return buildOverviewWith(res, userID, saved, rng, uncertaintyView{Chart: true, Tiles: true})
}

// buildOverviewWith is buildOverview for a user who chose what to see of the uncertainty.
func buildOverviewWith(res estimate.Result, userID int64, saved []string, rng string, show uncertaintyView) *overviewView {
	if len(res.Days) == 0 {
		return nil
	}
	window := selectedRange(rng)
	fields := chartSelection(saved)
	res.Days = daysIn(res.Days, show.Weight)
	shown := estimateFields(show.Weight)
	for i, f := range fields {
		fields[i].Unit = unitOf(f.Key, f.Unit, show.Weight.Mass())
	}

	ov := &overviewView{ChartsAction: userPath(userID, "estimates/charts"), RangeKey: window.Key, MaxGraphs: maxChartFields,
		UncertaintyAction: userPath(userID, "estimates/uncertainty"), SDChart: show.Chart, SDTiles: show.Tiles}
	for _, v := range res.Days[0].Values {
		ov.HasSD = ov.HasSD || v.SD != nil
	}
	for _, key := range tileFields {
		f := fieldOrDefault(key)
		f.Unit = unitOf(f.Key, f.Unit, show.Weight.Mass())
		if t, ok := buildTile(res.Days, f, textFor(f.Key, show.Weight)); ok {
			if !show.Tiles {
				t.PlusMinus = ""
			}
			ov.Tiles = append(ov.Tiles, t)
		}
	}
	checked := make(map[string]bool, len(fields))
	for _, f := range fields {
		checked[f.Key] = true
	}
	for _, f := range shown {
		ov.Graphs = append(ov.Graphs, graphOption{Key: f.Key, Label: f.Label, Unit: f.Unit,
			Checked: checked[f.Key], Disabled: !checked[f.Key] && len(fields) >= maxChartFields})
	}
	for _, r := range chartRanges {
		ov.Ranges = append(ov.Ranges, chartOption{Label: r.Label, Href: overviewHref(userID, r.Key), Active: r.Key == window.Key})
	}
	if len(fields) == 0 {
		ov.Note = "No graph is selected. Pick one under Graphs."
		return ov
	}

	var plots []plot
	var thin []string
	for i, f := range fields {
		pts := fieldSeries(res.Days, f.Key, window.Days)
		if len(pts) < 2 {
			thin = append(thin, strings.ToLower(f.Label))
			continue
		}
		p := plot{field: f, points: pts, class: fmt.Sprintf("s%d", i), band: show.Chart, text: textFor(f.Key, show.Weight)}
		if f.Key == weightKey && show.Weight.Mass() == units.Pound {
			p.format = "%.1f"
		}
		plots = append(plots, p)
	}
	if len(plots) == 0 {
		ov.Note = fmt.Sprintf("Not enough %s data in this range to draw a trend.", strings.Join(thin, ", "))
		return ov
	}
	if len(thin) > 0 {
		ov.Skipped = fmt.Sprintf("Not enough data in this range to draw: %s.", strings.Join(thin, ", "))
	}
	ov.Chart, ov.Warning = buildChart(plots, window.Desc)
	return ov
}

// fieldOrDefault finds a field by key, falling back to the first one (weight).
func fieldOrDefault(key string) estimate.Field {
	for _, f := range estimate.Fields {
		if f.Key == key {
			return f
		}
	}
	return estimate.Fields[0]
}

func overviewHref(userID int64, rng string) string {
	return userPath(userID, "estimates") + "?" + url.Values{"range": {rng}}.Encode()
}

// buildTile summarises the newest value of a field; days are newest first.
// days are what daysIn returned and f carries the unit they are in; text writes the value when two
// decimals are not how it is read.
func buildTile(days []estimate.DayEstimate, f estimate.Field, text valueText) (tileView, bool) {
	for i, d := range days {
		v, ok := d.Values[f.Key]
		if !ok {
			continue
		}
		t := tileView{Label: f.Label, Value: fmt.Sprintf("%.1f", v.V), Unit: f.Unit, Origin: tileOrigin(v)}
		if v.SD != nil {
			t.PlusMinus = fmt.Sprintf("%.2f", *v.SD)
		}
		if text != nil { // stones say their units themselves; the spread and the change stay in pounds
			t.Value, t.Unit = text(v.V), ""
			if t.PlusMinus != "" {
				t.PlusMinus += " " + f.Unit
			}
		}
		if prev, age, ok := valueAround(days[i+1:], d.Date, f.Key); ok {
			t.Arrow, t.Delta = describeDelta(v.V-prev, f.Unit, age)
		}
		return t, true
	}
	return tileView{}, false
}

func tileOrigin(v estimate.Value) string {
	var s string
	switch v.Origin {
	case estimate.OriginDexa:
		return "DEXA scan"
	case estimate.OriginHeld:
		if !v.Corrected {
			return "Held since last reading"
		}
		s = "Held"
	case estimate.OriginInterpolated:
		s = "Interpolated"
	default:
		s = "Measured"
	}
	if v.Corrected {
		s += ", corrected to DEXA"
	}
	return s
}

// valueAround finds the value about deltaDays before latest; older is newest first.
func valueAround(older []estimate.DayEstimate, latest time.Time, key string) (float64, int, bool) {
	target := latest.AddDate(0, 0, -deltaDays)
	for _, d := range older {
		if d.Date.After(target) {
			continue
		}
		if daysBetween(d.Date, target) > deltaSlackDays {
			return 0, 0, false
		}
		if v, ok := d.Values[key]; ok {
			return v.V, daysBetween(d.Date, latest), true
		}
	}
	return 0, 0, false
}

// describeDelta words a change without judging it: which direction is good depends on the goal.
func describeDelta(delta float64, unit string, age int) (arrow, text string) {
	size := fmt.Sprintf("%.1f", math.Abs(delta))
	if size == "0.0" {
		return "→", fmt.Sprintf("No change in %d days", age)
	}
	arrow = "↑"
	if delta < 0 {
		arrow = "↓"
	}
	if unit != "" {
		size += " " + unit
	}
	return arrow, fmt.Sprintf("%s in %d days", size, age)
}

// fieldSeries returns a field's values oldest first, limited to the last rangeDays days of that
// field (0 means all of them). days are newest first.
func fieldSeries(days []estimate.DayEstimate, key string, rangeDays int) []chartPoint {
	var pts []chartPoint
	for i := len(days) - 1; i >= 0; i-- {
		if v, ok := days[i].Values[key]; ok {
			pts = append(pts, chartPoint{days[i].Date, v})
		}
	}
	if rangeDays <= 0 || len(pts) == 0 {
		return pts
	}
	cutoff := pts[len(pts)-1].date.AddDate(0, 0, -(rangeDays - 1))
	// The newest point is never before the cutoff, so there is always one.
	return pts[slices.IndexFunc(pts, func(p chartPoint) bool { return !p.date.Before(cutoff) }):]
}

// plot is one series of the chart: a field, its points oldest first and its colour slot.
type plot struct {
	field  estimate.Field
	points []chartPoint
	class  string
	band   bool // draw the standard deviation as a band, and say it in the tooltip
	// gap is how many days may lie between two points that the line still joins; 0 means 1 (a line
	// through consecutive days only). dots draws a point at every value, for data that is sparse.
	gap  int
	dots bool
	// format is how a value is written in the tooltip; empty means "%.2f".
	format string
	// text writes a value with its units when the format cannot (stones and pounds).
	text valueText
}

// axisGroup is the series that share one y-axis: those with the same unit. A field without a unit
// (an index or a ratio) has a scale of its own, so it is a group of its own too.
type axisGroup struct {
	caption  string
	unitless bool
	members  []int // indexes into the plots
	side     string
	slot     int // 0 is next to the plot, 1 is the next one out
	ticks    []float64
	decimals int
}

// groupAxes puts the series on axes. Series of one unit share an axis. The axes are ordered with
// the ones that carry most series first and those without a unit last, because the first ones sit
// next to the plot; they alternate left, right, left, right ... and stack outwards beyond two.
func groupAxes(plots []plot) []*axisGroup {
	byKey := map[string]*axisGroup{}
	var groups []*axisGroup
	for i, p := range plots {
		key, caption := p.field.Unit, p.field.Unit
		if key == "" {
			key, caption = p.field.Key, p.field.Label
		}
		g := byKey[key]
		if g == nil {
			g = &axisGroup{caption: caption, unitless: p.field.Unit == ""}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.members = append(g.members, i)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		a, b := groups[i], groups[j]
		if a.unitless != b.unitless {
			return !a.unitless
		}
		return len(a.members) > len(b.members)
	})
	for i, g := range groups {
		g.side, g.slot = "left", i/2
		if i%2 == 1 {
			g.side = "right"
		}
	}
	return groups
}

func ordinal(n int) string {
	return []string{"", "2nd ", "3rd ", "4th "}[n]
}

// buildChart draws the series over one shared x-axis and one y-axis per unit. The second result
// is the warning shown when more than two kinds of values are mixed.
func buildChart(plots []plot, rangeDesc string) (*chartView, string) {
	groups := groupAxes(plots)
	var nLeft, nRight int
	for _, g := range groups {
		if g.side == "left" {
			nLeft++
		} else {
			nRight++
		}
	}
	plotLeft := chartPad + axisWidth*float64(nLeft)
	plotRight := chartWidth - chartPad - axisWidth*float64(nRight)

	first, last := plots[0].points[0].date, plots[0].points[len(plots[0].points)-1].date
	for _, p := range plots {
		if d := p.points[0].date; d.Before(first) {
			first = d
		}
		if d := p.points[len(p.points)-1].date; d.After(last) {
			last = d
		}
	}
	span := max(1, daysBetween(first, last))
	xOf := func(d time.Time) float64 {
		return round1(plotLeft + float64(daysBetween(first, d))/float64(span)*(plotRight-plotLeft))
	}

	c := &chartView{
		Width: chartWidth, Height: chartHeight,
		PlotLeft: plotLeft, PlotRight: plotRight,
		PlotTop: chartTop, PlotBottom: chartBottom, PlotHeight: chartBottom - chartTop,
		XLabelY: chartBottom + 20,
		Series:  make([]seriesView, len(plots)),
	}
	yOfs := make([]func(float64) float64, len(plots))
	where := make([]string, len(plots))
	var captions []string
	for gi, g := range groups {
		lo, hi := plots[g.members[0]].points[0].value.V, plots[g.members[0]].points[0].value.V
		for _, i := range g.members {
			for _, p := range plots[i].points {
				lo, hi = math.Min(lo, p.value.V), math.Max(hi, p.value.V)
			}
		}
		ticks, decimals := niceTicks(lo, hi, chartYTickCount)
		yMin, yMax := ticks[0], ticks[len(ticks)-1]
		yOf := func(v float64) float64 {
			return round1(chartBottom - (v-yMin)/(yMax-yMin)*(chartBottom-chartTop))
		}
		ax := axisView{Primary: gi == 0, Caption: g.caption}
		if g.side == "left" {
			ax.X = plotLeft - axisWidth*float64(g.slot)
			ax.LabelX, ax.Anchor = ax.X-8, "end"
		} else {
			ax.X = plotRight + axisWidth*float64(g.slot)
			ax.LabelX, ax.Anchor = ax.X+8, "start"
		}
		ax.CaptionX, ax.CaptionY, ax.CaptionAnchor = ax.X, chartTop-10, ax.Anchor
		if len(g.members) == 1 {
			ax.Class = plots[g.members[0]].class
		}
		for _, t := range ticks {
			y := yOf(t)
			ax.Ticks = append(ax.Ticks, yTick{Y: y, LabelY: y + 4, Label: fmt.Sprintf("%.*f", decimals, t)})
		}
		c.Axes = append(c.Axes, ax)
		for _, i := range g.members {
			yOfs[i] = yOf
			where[i] = ordinal(g.slot) + g.side + " axis"
		}
		captions = append(captions, g.caption)
	}

	var summaries []string
	for i, p := range plots {
		sv := &c.Series[i]
		sv.Class = p.class
		sv.Solid, sv.Dashed = linePaths(p.points, xOf, yOfs[i], p.gap)
		if p.dots {
			for _, pt := range p.points {
				sv.Dots = append(sv.Dots, chartMark{xOf(pt.date), yOfs[i](pt.value.V)})
			}
		}
		if p.band {
			sv.Band = bandPath(p.points, xOf, yOfs[i])
		}
		c.HasDashed = c.HasDashed || sv.Dashed != ""
		lo, hi := p.points[0].value.V, p.points[0].value.V
		for _, pt := range p.points {
			lo, hi = math.Min(lo, pt.value.V), math.Max(hi, pt.value.V)
			if pt.value.Origin == estimate.OriginDexa {
				at := pt.value.V
				if pt.value.Scan != nil { // the Kalman smoother's value is not the scan's: mark the scan
					at = *pt.value.Scan
				}
				sv.Markers = append(sv.Markers, chartMark{xOf(pt.date), yOfs[i](at)})
			}
		}
		c.HasMarkers = c.HasMarkers || len(sv.Markers) > 0
		summaries = append(summaries, chartSummary(p.points, p.field, rangeDesc, lo, hi, p.text))
		if len(plots) > 1 {
			text := p.field.Label
			if p.field.Unit != "" {
				text += " (" + p.field.Unit + ")"
			}
			c.Legend = append(c.Legend, legendEntry{Class: p.class, Text: text + " · " + where[i]})
		}
	}
	c.Summary = strings.Join(summaries, " ")
	c.XTicks = buildXTicks(first, span, xOf)
	c.Hits, c.TipWidth = buildHits(plots, c, xOf, yOfs)

	var warning string
	if len(groups) > 2 {
		warning = fmt.Sprintf("This chart mixes %d kinds of values (%s), so some scales are stacked beside it. Read exact values from the tooltip.", len(groups), strings.Join(captions, ", "))
	}
	return c, warning
}

func chartSummary(pts []chartPoint, f estimate.Field, rangeDesc string, lo, hi float64, text valueText) string {
	withUnit := func(v float64) string {
		if text != nil {
			return text(v)
		}
		return strings.TrimSpace(fmt.Sprintf("%.2f %s", v, f.Unit))
	}
	a, b := pts[0], pts[len(pts)-1]
	return fmt.Sprintf("%s over %s: from %s on %s to %s on %s, lowest %s, highest %s.",
		f.Label, rangeDesc, withUnit(a.value.V), a.date.Format(dateLayout),
		withUnit(b.value.V), b.date.Format(dateLayout), withUnit(lo), withUnit(hi))
}

func buildXTicks(first time.Time, span int, xOf func(time.Time) float64) []xTick {
	layout := "2 Jan"
	if span > 365 {
		layout = "Jan 2006"
	}
	n := min(span, chartXTickCount)
	ticks := make([]xTick, 0, n+1)
	for i := 0; i <= n; i++ {
		d := first.AddDate(0, 0, int(math.Round(float64(span)*float64(i)/float64(n))))
		anchor := "middle"
		switch i {
		case 0:
			anchor = "start"
		case n:
			anchor = "end"
		}
		ticks = append(ticks, xTick{X: xOf(d), Label: d.Format(layout), Anchor: anchor})
	}
	return ticks
}

// linePaths draws the series as two paths: solid between measured days and dashed where either
// end of a segment is interpolated or held. Days without a value leave a gap.
func linePaths(pts []chartPoint, xOf func(time.Time) float64, yOf func(float64) float64, gap int) (solid, dashed string) {
	var sb, db strings.Builder
	sEnd, dEnd := -1, -1
	gap = max(gap, 1)
	for i := 1; i < len(pts); i++ {
		if d := daysBetween(pts[i-1].date, pts[i].date); d < 1 || d > gap {
			continue
		}
		b, end := &sb, &sEnd
		if isFilled(pts[i-1].value) || isFilled(pts[i].value) {
			b, end = &db, &dEnd
		}
		if *end != i-1 {
			fmt.Fprintf(b, "M%.1f %.1f", xOf(pts[i-1].date), yOf(pts[i-1].value.V))
		}
		fmt.Fprintf(b, "L%.1f %.1f", xOf(pts[i].date), yOf(pts[i].value.V))
		*end = i
	}
	return sb.String(), db.String()
}

// bandPath draws the band of one standard deviation around a series: for every run of consecutive
// days that have one, a closed shape along the upper edge and back along the lower. The edges are
// kept inside the plot.
func bandPath(pts []chartPoint, xOf func(time.Time) float64, yOf func(float64) float64) string {
	var sb strings.Builder
	clamp := func(y float64) float64 { return math.Min(math.Max(y, chartTop), chartBottom) }
	flush := func(run []chartPoint) {
		if len(run) < 2 {
			return
		}
		for i, p := range run {
			cmd := "L"
			if i == 0 {
				cmd = "M"
			}
			fmt.Fprintf(&sb, "%s%.1f %.1f", cmd, xOf(p.date), clamp(yOf(p.value.V+*p.value.SD)))
		}
		for i := len(run) - 1; i >= 0; i-- {
			fmt.Fprintf(&sb, "L%.1f %.1f", xOf(run[i].date), clamp(yOf(run[i].value.V-*run[i].value.SD)))
		}
		sb.WriteString("Z")
	}
	var run []chartPoint
	for _, p := range pts {
		if p.value.SD == nil || (len(run) > 0 && daysBetween(run[len(run)-1].date, p.date) != 1) {
			flush(run)
			run = run[:0]
		}
		if p.value.SD != nil {
			run = append(run, p)
		}
	}
	flush(run)
	return sb.String()
}

func isFilled(v estimate.Value) bool {
	return v.Origin == estimate.OriginInterpolated || v.Origin == estimate.OriginHeld
}

// buildHits makes the hover targets over the days any series has a value on, at most
// maxHitColumns of them, and the width the tooltips need.
func buildHits(plots []plot, c *chartView, xOf func(time.Time) float64, yOfs []func(float64) float64) ([]hitColumn, float64) {
	byDay := make([]map[int64]estimate.Value, len(plots))
	dates := map[int64]time.Time{}
	for i, p := range plots {
		byDay[i] = make(map[int64]estimate.Value, len(p.points))
		for _, pt := range p.points {
			byDay[i][pt.date.Unix()] = pt.value
			dates[pt.date.Unix()] = pt.date
		}
	}
	days := make([]time.Time, 0, len(dates))
	for _, d := range dates {
		days = append(days, d)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Before(days[j]) })

	stride := max(1, (len(days)+maxHitColumns-1)/maxHitColumns)
	var idx []int
	for i := len(days) - 1; i >= 0; i -= stride {
		idx = append([]int{i}, idx...)
	}
	mid := (c.PlotLeft + c.PlotRight) / 2
	tipWidth := tipMinWidth
	hits := make([]hitColumn, 0, len(idx))
	for k, i := range idx {
		x := xOf(days[i])
		left, right := c.PlotLeft, c.PlotRight
		if k > 0 {
			left = round1((xOf(days[idx[k-1]]) + x) / 2)
		}
		if k < len(idx)-1 {
			right = round1((xOf(days[idx[k+1]]) + x) / 2)
		}
		h := hitColumn{Left: left, Width: round1(right - left), X: x, Date: days[i].Format(dateLayout)}
		var sumY float64
		var values, rests []string
		var classes []string
		for s, p := range plots {
			v, ok := byDay[s][days[i].Unix()]
			if !ok {
				continue
			}
			y := yOfs[s](v.V)
			sumY += y
			h.Dots = append(h.Dots, hitDot{Y: y, Class: p.class})
			format := cmp.Or(p.format, "%.2f")
			value := fmt.Sprintf(format+" %s", v.V, p.field.Unit)
			if p.band && v.SD != nil {
				value = fmt.Sprintf(format+" ± %.2f %s", v.V, *v.SD, p.field.Unit)
			}
			if p.text != nil {
				value = p.text(v.V)
				if p.band && v.SD != nil {
					value += fmt.Sprintf(" ± %.2f %s", *v.SD, p.field.Unit)
				}
			}
			values = append(values, strings.TrimSpace(value))
			rests = append(rests, tipRest(p.field.Label, v, p.text))
			classes = append(classes, p.class)
		}
		for l := range values {
			tipWidth = math.Max(tipWidth, tipCharWidth*float64(len(values[l])+len(rests[l])+2)+44)
		}
		h.TipHeight = tipLineHeight + float64(len(values))*tipLineHeight + 12
		h.TipX = x + tipGap // moved left of the day below, once the tooltip width is known
		h.TipY = round1(math.Max(chartTop, math.Min(sumY/float64(len(values))-h.TipHeight/2, chartBottom-h.TipHeight)))
		h.DateY = h.TipY + 20
		for l := range values {
			y := h.DateY + float64(l+1)*tipLineHeight
			h.Lines = append(h.Lines, tipLine{Y: y, KeyY: y - 4, Class: classes[l], Value: values[l], Rest: rests[l]})
		}
		hits = append(hits, h)
	}
	// The tooltip sits right of the day, or left of it in the right half of the plot.
	for k := range hits {
		h := &hits[k]
		if h.X > mid {
			h.TipX = h.X - tipGap - tipWidth
		}
		h.TextX = h.TipX + 12
		for l := range h.Lines {
			h.Lines[l].KeyX = h.TextX + 4
			h.Lines[l].TextX = h.TextX + 16
		}
	}
	return hits, tipWidth
}

// tipRest words what a tooltip line says after its value: the field and where the value is from.
func tipRest(label string, v estimate.Value, text valueText) string {
	var s string
	switch v.Origin {
	case estimate.OriginDexa:
		s = "DEXA"
	case estimate.OriginHeld:
		s = "held"
	case estimate.OriginInterpolated:
		s = "interpolated"
	}
	if v.Corrected {
		if s != "" {
			s += ", "
		}
		s += "corrected"
	}
	if v.Scan != nil {
		if s != "" {
			s += ", "
		}
		s += "scan " + text.write(*v.Scan)
	}
	if s == "" {
		return label
	}
	return label + " · " + s
}

// niceTicks returns round tick values covering lo..hi and the decimals needed to print them.
func niceTicks(lo, hi float64, count int) ([]float64, int) {
	// A range that is only a few float ULPs wide (identical readings averaged in different
	// window sizes) would give a step near 1e-16 and a tick count that never finishes.
	if hi-lo < 1e-9*math.Max(1, math.Max(math.Abs(lo), math.Abs(hi))) {
		mid := (lo + hi) / 2
		lo, hi = mid-1, mid+1
	}
	pad := (hi - lo) * 0.05
	if lo >= 0 {
		lo = math.Max(0, lo-pad)
	} else {
		lo -= pad
	}
	hi += pad

	step := niceStep((hi - lo) / float64(count-1))
	start := math.Floor(lo/step + 1e-9)
	end := math.Ceil(hi/step - 1e-9)
	decimals := max(0, -int(math.Floor(math.Log10(step)+1e-9)))
	scale := math.Pow(10, float64(decimals))
	count = min(int(end-start)+1, 50)
	ticks := make([]float64, 0, count)
	for i := 0; i < count; i++ {
		ticks = append(ticks, math.Round((start+float64(i))*step*scale)/scale)
	}
	return ticks, decimals
}

func niceStep(raw float64) float64 {
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, m := range []float64{1, 2, 5} {
		if raw <= m*mag {
			return m * mag
		}
	}
	return 10 * mag
}

func daysBetween(a, b time.Time) int {
	return int(math.Round(b.Sub(a).Hours() / 24))
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
