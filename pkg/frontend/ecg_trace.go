package frontend

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// An ECG is drawn like the paper it replaces: strips of ecgStripSeconds under one another, on a grid
// whose large box is 0.2 s wide (and as high). The unit of the signal is not known, so the height is
// scaled to the recording and the grid carries no millivolts.

const (
	ecgStripSeconds = 5.0
	ecgPxPerSecond  = 192.0 // a strip is 960 px wide
	ecgMinorBox     = 0.04 * ecgPxPerSecond
	ecgMajorBox     = 0.2 * ecgPxPerSecond
	ecgStripHeight  = 3 * ecgMajorBox
	ecgStripPad     = 10.0
	ecgMaxStrips    = 12
)

// ecgStrip is one strip of the trace.
type ecgStrip struct {
	Path   string
	Label  string // the second the strip starts at
	LabelY float64
}

// ecgTrace is the geometry of a drawn recording.
type ecgTrace struct {
	Width, Height, MinorBox, MajorBox float64
	Strips                            []ecgStrip
	Summary                           string
}

// buildECGTrace draws the samples of a recording taken at hz. It returns nil for a recording it
// cannot draw (no samples, no frequency).
func buildECGTrace(samples []float64, hz float64) *ecgTrace {
	if len(samples) == 0 || hz <= 0 || math.IsNaN(hz) {
		return nil
	}
	duration := float64(len(samples)) / hz
	n := int(math.Ceil(duration / ecgStripSeconds))
	n = min(max(n, 1), ecgMaxStrips)
	mid, half := ecgScale(samples)
	scale := (ecgStripHeight/2 - ecgStripPad) / half
	t := &ecgTrace{Width: ecgStripSeconds * ecgPxPerSecond, Height: float64(n) * ecgStripHeight, MinorBox: ecgMinorBox, MajorBox: ecgMajorBox}
	perStrip := int(math.Round(ecgStripSeconds * hz))
	for s := 0; s < n; s++ {
		from, to := s*perStrip, min((s+1)*perStrip, len(samples))
		if from >= len(samples) {
			break
		}
		top := float64(s) * ecgStripHeight
		centre := top + ecgStripHeight/2
		var sb strings.Builder
		// More samples than pixels: keep the lowest and the highest of each pixel column.
		bucket := max(1, int(math.Floor(float64(perStrip)/t.Width)))
		first := true
		emit := func(i int, v float64) {
			x := (float64(i-from) / hz) * ecgPxPerSecond
			y := math.Min(math.Max(centre-(v-mid)*scale, top+2), top+ecgStripHeight-2)
			cmd := "L"
			if first {
				cmd, first = "M", false
			}
			fmt.Fprintf(&sb, "%s%.1f %.1f", cmd, x, y)
		}
		for i := from; i < to; i += bucket {
			end := min(i+bucket, to)
			if bucket == 1 {
				emit(i, samples[i])
				continue
			}
			lo, hi := i, i
			for j := i; j < end; j++ {
				if samples[j] < samples[lo] {
					lo = j
				}
				if samples[j] > samples[hi] {
					hi = j
				}
			}
			a, b := lo, hi
			if a > b {
				a, b = b, a
			}
			emit(a, samples[a])
			if b != a {
				emit(b, samples[b])
			}
		}
		t.Strips = append(t.Strips, ecgStrip{Path: sb.String(), Label: fmt.Sprintf("%.0f s", float64(s)*ecgStripSeconds), LabelY: top + 14})
	}
	t.Summary = fmt.Sprintf("An ECG of %.0f seconds at %.0f samples per second, drawn in %d strips of %.0f seconds.", duration, hz, len(t.Strips), ecgStripSeconds)
	return t
}

// ecgScale returns the middle of a recording and the distance from it to the edge of the drawing:
// the 0.5th and 99.5th percentiles, so that one spike does not flatten the rest.
func ecgScale(samples []float64) (mid, half float64) {
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	lo := sorted[int(float64(len(sorted)-1)*0.005)]
	hi := sorted[int(math.Ceil(float64(len(sorted)-1)*0.995))]
	mid = (lo + hi) / 2
	half = (hi - lo) / 2
	if half < 1e-9 {
		half = 1
	}
	return mid, half
}

// ecgView is one ECG recording as the page shows it.
type ecgView struct {
	ID                            int64
	When, Class, HeartRate        string
	Duration, Frequency, Position string
	Trace                         *ecgTrace
	Path, DeletePath              string
}

// newECGView describes a recording; with its samples it also draws the trace.
func newECGView(userID int64, x models.Series, loc *time.Location, withTrace bool) ecgView {
	v := ecgView{
		ID: x.ID, When: x.MeasuredAt.In(loc).Format("2006-01-02 15:04"), Class: "–", HeartRate: "–",
		Path: userPath(userID, fmt.Sprintf("heart/ecg/%d", x.ID)), DeletePath: userPath(userID, fmt.Sprintf("heart/ecg/%d/delete", x.ID)),
	}
	if c, ok := x.Values["ecg_afib_class"]; ok {
		v.Class = models.AfibLabel("ecg_afib_class", c)
	}
	if hr, ok := x.Values["ecg_heart_rate_bpm"]; ok {
		v.HeartRate = fmt.Sprintf("%.0f bpm", hr)
	}
	if x.SamplingHz > 0 {
		v.Duration = fmt.Sprintf("%.0f s", float64(x.N)/x.SamplingHz)
		v.Frequency = fmt.Sprintf("%.0f Hz", x.SamplingHz)
	}
	if x.WearPosition != nil {
		v.Position = models.PositionLabel(*x.WearPosition)
	}
	if withTrace {
		v.Trace = buildECGTrace(x.Samples, x.SamplingHz)
	}
	return v
}

// heartDayView is the heart rate through one day: the chart and the links to the days around it.
type heartDayView struct {
	Day, Prev, Next, First, Last string
	HasDays                      bool
	Chart                        *chartView
	RangeKey                     string
}

// buildDayChart draws the samples of one day against the time of day in loc. A gap of more than
// dayGapMinutes in the samples breaks the line.
func buildDayChart(x *models.Series, loc *time.Location, day string) *chartView {
	if x == nil || len(x.Points) == 0 {
		return nil
	}
	pts := x.Points
	d, err := time.ParseInLocation(dateLayout, day, loc)
	if err != nil {
		return nil
	}
	lo, hi := pts[0].V, pts[0].V
	for _, p := range pts {
		lo, hi = math.Min(lo, p.V), math.Max(hi, p.V)
	}
	ticks, decimals := niceTicks(lo, hi, chartYTickCount)
	yMin, yMax := ticks[0], ticks[len(ticks)-1]
	plotLeft, plotRight := chartPad+axisWidth, chartWidth-chartPad
	secondsOf := func(t int64) float64 { return math.Min(math.Max(float64(t-d.Unix()), 0), 86400) }
	xOf := func(t int64) float64 { return round1(plotLeft + secondsOf(t)/86400*(plotRight-plotLeft)) }
	yOf := func(v float64) float64 { return round1(chartBottom - (v-yMin)/(yMax-yMin)*(chartBottom-chartTop)) }

	c := &chartView{
		Width: chartWidth, Height: chartHeight, PlotLeft: plotLeft, PlotRight: plotRight,
		PlotTop: chartTop, PlotBottom: chartBottom, PlotHeight: chartBottom - chartTop, XLabelY: chartBottom + 20, TipWidth: tipMinWidth,
	}
	ax := axisView{X: plotLeft, LabelX: plotLeft - 8, Anchor: "end", Class: "s0", Primary: true, Caption: "bpm",
		CaptionX: plotLeft, CaptionY: chartTop - 10, CaptionAnchor: "end"}
	for _, t := range ticks {
		y := yOf(t)
		ax.Ticks = append(ax.Ticks, yTick{Y: y, LabelY: y + 4, Label: fmt.Sprintf("%.*f", decimals, t)})
	}
	c.Axes = []axisView{ax}
	for h := 0; h <= 24; h += 4 {
		anchor := "middle"
		switch h {
		case 0:
			anchor = "start"
		case 24:
			anchor = "end"
		}
		c.XTicks = append(c.XTicks, xTick{X: xOf(d.Unix() + int64(h)*3600), Label: fmt.Sprintf("%02d:00", h%24), Anchor: anchor})
	}
	var sb strings.Builder
	var prev int64
	for i, p := range pts {
		cmd := "L"
		if i == 0 || p.T-prev > dayGapMinutes*60 {
			cmd = "M"
		}
		fmt.Fprintf(&sb, "%s%.1f %.1f", cmd, xOf(p.T), yOf(p.V))
		prev = p.T
	}
	c.Series = []seriesView{{Class: "s0", Solid: sb.String()}}
	if len(pts) == 1 {
		c.Series[0].Dots = []chartMark{{xOf(pts[0].T), yOf(pts[0].V)}}
	}

	stride := max(1, (len(pts)+maxHitColumns-1)/maxHitColumns)
	var idx []int
	for i := len(pts) - 1; i >= 0; i -= stride {
		idx = append([]int{i}, idx...)
	}
	mid := (plotLeft + plotRight) / 2
	for k, i := range idx {
		p := pts[i]
		x := xOf(p.T)
		left, right := plotLeft, plotRight
		if k > 0 {
			left = round1((xOf(pts[idx[k-1]].T) + x) / 2)
		}
		if k < len(idx)-1 {
			right = round1((xOf(pts[idx[k+1]].T) + x) / 2)
		}
		y := yOf(p.V)
		h := hitColumn{Left: left, Width: round1(right - left), X: x, Date: time.Unix(p.T, 0).In(loc).Format("15:04"), Dots: []hitDot{{Y: y, Class: "s0"}}}
		h.TipHeight = 2*tipLineHeight + 12
		h.TipX = x + tipGap
		if x > mid {
			h.TipX = x - tipGap - c.TipWidth
		}
		h.TipY = round1(math.Max(chartTop, math.Min(y-h.TipHeight/2, chartBottom-h.TipHeight)))
		h.DateY = h.TipY + 20
		h.TextX = h.TipX + 12
		ly := h.DateY + tipLineHeight
		h.Lines = []tipLine{{Y: ly, KeyX: h.TextX + 4, KeyY: ly - 4, TextX: h.TextX + 16, Class: "s0", Value: fmt.Sprintf("%.0f bpm", p.V), Rest: "Heart rate"}}
		c.Hits = append(c.Hits, h)
	}
	c.Summary = fmt.Sprintf("Heart rate on %s: %d samples, lowest %.0f bpm, highest %.0f bpm.", day, len(pts), lo, hi)
	return c
}

// dayGapMinutes is the gap in the samples of a day that breaks the line.
const dayGapMinutes = 20
