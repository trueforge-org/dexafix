package frontend

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The charts of a Sleep mat night: a hypnogram of the stages and timelines of the values, at their
// real times. A minute that is missing, or whose value is outside the usable range, leaves a break
// in the line: never is a gap drawn as awake or as a value.

const (
	sleepHRMinTenths, sleepHRMaxTenths = 350, 1500
	sleepRRMinTenths, sleepRRMaxTenths = 60, 400
	sleepHRVMin, sleepHRVMax           = 5, 250
	sleepAFibMin, sleepAFibMax         = 0, 100
	// sleepChartGap is how far apart two minutes may be and still be joined by the line.
	sleepChartGap = 90 * time.Second
	// sleepChartDots is the most points a chart draws a dot for.
	sleepChartDots = 600
)

type sleepChartPoint struct {
	At time.Time
	V  float64
}

type sleepChartSeries struct {
	Label, Unit string
	Class       string
	Points      []sleepChartPoint
}

func sleepHR(m models.SleepMinute) (float64, bool) {
	if m.HRTenths == nil || *m.HRTenths < sleepHRMinTenths || *m.HRTenths > sleepHRMaxTenths {
		return 0, false
	}
	return float64(*m.HRTenths) / 10, true
}

func sleepRR(m models.SleepMinute) (float64, bool) {
	if m.RRTenths == nil || *m.RRTenths < sleepRRMinTenths || *m.RRTenths > sleepRRMaxTenths {
		return 0, false
	}
	return float64(*m.RRTenths) / 10, true
}

func sleepHRVValue(v, quality *int) (float64, bool) {
	if quality != nil && *quality <= 0 {
		return 0, false
	}
	if v == nil || *v < sleepHRVMin || *v > sleepHRVMax {
		return 0, false
	}
	return float64(*v), true
}

func sleepAFib(m models.SleepMinute) (float64, bool) {
	if m.AFib == nil || *m.AFib < sleepAFibMin || *m.AFib > sleepAFibMax {
		return 0, false
	}
	return float64(*m.AFib), true
}

func sleepNonNegative(v *int) (float64, bool) {
	if v == nil || *v < 0 {
		return 0, false
	}
	return float64(*v), true
}

func sleepSnoring(m models.SleepMinute) (float64, bool) {
	if m.Snoring == nil || *m.Snoring < 0 {
		return 0, false
	}
	if *m.Snoring > 0 {
		return 1, true
	}
	return 0, true
}

// sleepMinuteIssues names every value of a minute that is not shown as a measurement: an unknown
// stage code or a raw sentinel outside the usable range. They are listed as sent, never turned into
// a number or a diagnosis.
func sleepMinuteIssues(m models.SleepMinute) []string {
	var out []string
	if m.Stage != nil {
		switch *m.Stage {
		case 0, 1, 2, 3, 15:
		default:
			out = append(out, "stage "+strconv.Itoa(*m.Stage))
		}
	}
	raw := func(name string, v *int, ok bool) {
		if v != nil && !ok {
			out = append(out, name+" raw "+strconv.Itoa(*v))
		}
	}
	if _, ok := sleepHR(m); m.HRTenths != nil && !ok {
		raw("heart rate", m.HRTenths, ok)
	}
	if _, ok := sleepRR(m); m.RRTenths != nil && !ok {
		raw("breathing rate", m.RRTenths, ok)
	}
	if _, ok := sleepHRVValue(m.RMSSD, m.HRVQuality); m.RMSSD != nil && !ok {
		raw("RMSSD", m.RMSSD, ok)
	}
	if _, ok := sleepHRVValue(m.SDNN, m.HRVQuality); m.SDNN != nil && !ok {
		raw("SDNN", m.SDNN, ok)
	}
	if _, ok := sleepAFib(m); m.AFib != nil && !ok {
		raw("AFib", m.AFib, ok)
	}
	if m.HRVQuality != nil && *m.HRVQuality <= 0 {
		out = append(out, "HRV quality "+strconv.Itoa(*m.HRVQuality))
	}
	for name, v := range map[string]*int{
		"AHI": m.AHI, "breathing probability": m.BreathingProb, "snoring": m.Snoring,
		"movement": m.Movement, "pressure": m.Pressure,
	} {
		if _, ok := sleepNonNegative(v); v != nil && !ok {
			raw(name, v, ok)
		}
	}
	sort.Strings(out)
	return out
}

func sleepPoints(minutes []models.SleepMinute, start, end time.Time, val func(models.SleepMinute) (float64, bool)) []sleepChartPoint {
	out := make([]sleepChartPoint, 0, len(minutes))
	for _, m := range minutes {
		at := time.Unix(m.At, 0).UTC()
		if at.Before(start) || !at.Before(end) {
			continue
		}
		v, ok := val(m)
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		out = append(out, sleepChartPoint{At: at, V: v})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	// One value per minute: of two rows for the same minute the later wins.
	n := 0
	for _, p := range out {
		if n > 0 && out[n-1].At.Equal(p.At) {
			out[n-1] = p
			continue
		}
		out[n] = p
		n++
	}
	return out[:n]
}

func sleepSeries(minutes []models.SleepMinute, start, end time.Time, label, class string, val func(models.SleepMinute) (float64, bool)) sleepChartSeries {
	return sleepChartSeries{Label: label, Class: class, Points: sleepPoints(minutes, start, end, val)}
}

func sleepLinePath(pts []sleepChartPoint, xOf func(time.Time) float64, yOf func(float64) float64) (string, []chartMark) {
	var sb strings.Builder
	endIdx := -1
	for i := 1; i < len(pts); i++ {
		if pts[i].At.Sub(pts[i-1].At) > sleepChartGap {
			continue
		}
		if endIdx != i-1 {
			fmt.Fprintf(&sb, "M%.1f %.1f", xOf(pts[i-1].At), yOf(pts[i-1].V))
		}
		fmt.Fprintf(&sb, "L%.1f %.1f", xOf(pts[i].At), yOf(pts[i].V))
		endIdx = i
	}
	var dots []chartMark
	if len(pts) <= sleepChartDots {
		for _, p := range pts {
			dots = append(dots, chartMark{xOf(p.At), yOf(p.V)})
		}
	}
	return sb.String(), dots
}

func sleepXTicks(start, end time.Time, loc *time.Location, xOf func(time.Time) float64) []xTick {
	span := end.Sub(start)
	ticks := make([]xTick, 0, chartXTickCount+1)
	for i := 0; i <= chartXTickCount; i++ {
		t := start.Add(time.Duration(float64(span) * float64(i) / float64(chartXTickCount))).In(loc)
		anchor := "middle"
		switch i {
		case 0:
			anchor = "start"
		case chartXTickCount:
			anchor = "end"
		}
		ticks = append(ticks, xTick{X: xOf(t), Label: t.Format("15:04"), Anchor: anchor})
	}
	return ticks
}

func sleepGeometry() (plotLeft, plotRight float64) {
	return chartPad + axisWidth, chartWidth - chartPad
}

// buildSleepChart draws one timeline over the night, with breaks where minutes are missing.
func buildSleepChart(title, unit string, lines []sleepChartSeries, start, end time.Time, loc *time.Location) (chartCard, bool) {
	kept := lines[:0]
	lo, hi := math.Inf(1), math.Inf(-1)
	total := 0
	for _, l := range lines {
		if len(l.Points) == 0 {
			continue
		}
		kept = append(kept, l)
		for _, p := range l.Points {
			lo, hi = math.Min(lo, p.V), math.Max(hi, p.V)
		}
		total += len(l.Points)
	}
	if len(kept) == 0 || total == 0 {
		return chartCard{}, false
	}
	ticks, decimals := niceTicks(lo, hi, chartYTickCount)
	yMin, yMax := ticks[0], ticks[len(ticks)-1]
	plotLeft, plotRight := sleepGeometry()
	xOf := func(t time.Time) float64 {
		return round1(plotLeft + float64(t.Sub(start))/float64(end.Sub(start))*(plotRight-plotLeft))
	}
	yOf := func(v float64) float64 {
		return round1(chartBottom - (v-yMin)/(yMax-yMin)*(chartBottom-chartTop))
	}
	c := &chartView{
		Width: chartWidth, Height: chartHeight, PlotLeft: plotLeft, PlotRight: plotRight,
		PlotTop: chartTop, PlotBottom: chartBottom, PlotHeight: chartBottom - chartTop,
		XLabelY: chartBottom + 20, Series: make([]seriesView, len(kept)),
	}
	ax := axisView{X: plotLeft, LabelX: plotLeft - 8, Anchor: "end", Primary: true, Caption: unit, CaptionX: plotLeft, CaptionY: chartTop - 10, CaptionAnchor: "end"}
	if len(kept) == 1 {
		ax.Class = kept[0].Class
	}
	for _, t := range ticks {
		y := yOf(t)
		ax.Ticks = append(ax.Ticks, yTick{Y: y, LabelY: y + 4, Label: fmt.Sprintf("%.*f", decimals, t)})
	}
	c.Axes = []axisView{ax}
	for i, l := range kept {
		sv := &c.Series[i]
		sv.Class = l.Class
		sv.Solid, sv.Dots = sleepLinePath(l.Points, xOf, yOf)
		if len(kept) > 1 {
			text := l.Label
			if unit != "" {
				text += " (" + unit + ")"
			}
			c.Legend = append(c.Legend, legendEntry{Class: l.Class, Text: text})
		}
	}
	c.XTicks = sleepXTicks(start, end, loc, xOf)
	c.Summary = fmt.Sprintf("%s for the night of %s: %d points; gaps where minutes are missing are left empty.", title, start.In(loc).Format("2 Jan 2006"), total)
	return chartCard{Title: title, Chart: c}, true
}

var sleepStages = []struct {
	Code  int
	Label string
	Value float64
	Class string
}{
	{3, "REM", 0, "s0"},
	{2, "Deep", 1, "s1"},
	{1, "Light", 2, "s2"},
	{0, "Awake", 3, "s3"},
}

// buildSleepHypnogram draws the stages of the night: each stage is its own line at its level, and a
// missing minute or an unknown stage code leaves the line empty.
func buildSleepHypnogram(minutes []models.SleepMinute, start, end time.Time, loc *time.Location) *chartView {
	plotLeft, plotRight := sleepGeometry()
	xOf := func(t time.Time) float64 {
		return round1(plotLeft + float64(t.Sub(start))/float64(end.Sub(start))*(plotRight-plotLeft))
	}
	yOf := func(v float64) float64 {
		return round1(chartBottom - (v/3)*(chartBottom-chartTop))
	}
	c := &chartView{
		Width: chartWidth, Height: chartHeight, PlotLeft: plotLeft, PlotRight: plotRight,
		PlotTop: chartTop, PlotBottom: chartBottom, PlotHeight: chartBottom - chartTop,
		XLabelY: chartBottom + 20, Series: make([]seriesView, len(sleepStages)),
	}
	ax := axisView{X: plotLeft, LabelX: plotLeft - 8, Anchor: "end", Primary: true, Caption: "Stage", CaptionX: plotLeft, CaptionY: chartTop - 10, CaptionAnchor: "end"}
	for _, st := range sleepStages {
		y := yOf(st.Value)
		ax.Ticks = append(ax.Ticks, yTick{Y: y, LabelY: y + 4, Label: st.Label})
	}
	c.Axes = []axisView{ax}
	total := 0
	for i, st := range sleepStages {
		code := st.Code
		pts := sleepPoints(minutes, start, end, func(m models.SleepMinute) (float64, bool) {
			if m.Stage == nil || *m.Stage != code {
				return 0, false
			}
			return st.Value, true
		})
		total += len(pts)
		sv := &c.Series[i]
		sv.Class = st.Class
		sv.Solid, sv.Dots = sleepLinePath(pts, xOf, yOf)
		c.Legend = append(c.Legend, legendEntry{Class: st.Class, Text: st.Label})
	}
	c.XTicks = sleepXTicks(start, end, loc, xOf)
	c.Summary = fmt.Sprintf("Hypnogram for the night of %s: %d stage minutes; missing minutes and unknown stages are left empty.", start.In(loc).Format("2 Jan 2006"), total)
	return c
}

// buildSleepCharts draws the timelines of a night, each from the minutes that have a usable value.
func buildSleepCharts(minutes []models.SleepMinute, start, end time.Time, loc *time.Location) []chartCard {
	var cards []chartCard
	add := func(title, unit string, lines ...sleepChartSeries) {
		if card, ok := buildSleepChart(title, unit, lines, start, end, loc); ok {
			cards = append(cards, card)
		}
	}
	add("Heart rate", "bpm",
		sleepSeries(minutes, start, end, "Heart rate", "s0", sleepHR))
	add("Breathing rate", "br/min",
		sleepSeries(minutes, start, end, "Breathing rate", "s0", sleepRR))
	add("Heart rate variability", "ms",
		sleepSeries(minutes, start, end, "RMSSD", "s0", func(m models.SleepMinute) (float64, bool) { return sleepHRVValue(m.RMSSD, m.HRVQuality) }),
		sleepSeries(minutes, start, end, "SDNN", "s1", func(m models.SleepMinute) (float64, bool) { return sleepHRVValue(m.SDNN, m.HRVQuality) }))
	add("Snoring", "",
		sleepSeries(minutes, start, end, "Snoring (1 = snoring)", "s0", sleepSnoring))
	add("AFib probability", "%",
		sleepSeries(minutes, start, end, "AFib probability", "s0", sleepAFib))
	add("Apnea-hypopnea index (as sent)", "",
		sleepSeries(minutes, start, end, "AHI", "s0", func(m models.SleepMinute) (float64, bool) { return sleepNonNegative(m.AHI) }))
	add("Breathing probability (as sent)", "",
		sleepSeries(minutes, start, end, "Breathing probability", "s0", func(m models.SleepMinute) (float64, bool) { return sleepNonNegative(m.BreathingProb) }))
	add("Movement (as sent)", "",
		sleepSeries(minutes, start, end, "Movement", "s0", func(m models.SleepMinute) (float64, bool) { return sleepNonNegative(m.Movement) }))
	add("Pressure (as sent)", "",
		sleepSeries(minutes, start, end, "Pressure", "s0", func(m models.SleepMinute) (float64, bool) { return sleepNonNegative(m.Pressure) }))
	return cards
}
