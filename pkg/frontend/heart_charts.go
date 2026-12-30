package frontend

import (
	"fmt"
	"sort"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The charts of the Heart, Sleep and Wellbeing pages: one per metric, above the table of its section. A chart
// draws the mean of each day's values, with a point at each, and joins days that lie at most
// pointGapDays apart: blood pressure and the like are measured a few times a week, not daily.

// pointGapDays is how far apart two days may lie and still be joined by the line.
const pointGapDays = 14

// chartLine is one line of a chart: a key of the values, its name and unit, and the factor that turns
// the stored value into the unit (zero means 1).
type chartLine struct {
	Key, Label, Unit string
	Scale            float64
}

// chartDef is one chart: a title and its lines (those that share a unit share an axis).
type chartDef struct {
	Title string
	Lines []chartLine
}

// sectionCharts are the charts of each section, in the order they are drawn. A metric with no
// numbers to chart (the AFib classification) has none.
var sectionCharts = map[string][]chartDef{
	"blood-pressure": {{"Blood pressure", []chartLine{{"systolic_bp_mmhg", "Systolic", "mmHg", 0}, {"diastolic_bp_mmhg", "Diastolic", "mmHg", 0}}}},
	"heart-rate":     {{"Pulse", []chartLine{{"heart_pulse_bpm", "Pulse", "bpm", 0}}}},
	"daily-heart-rate": {
		{"Heart rate through the day", []chartLine{{"activity_hr_average_bpm", "Average", "bpm", 0}, {"activity_hr_min_bpm", "Min", "bpm", 0}, {"activity_hr_max_bpm", "Max", "bpm", 0}}},
		{"Time in heart rate zones", []chartLine{{"activity_hr_zone_0_s", "Zone 0 (light)", "min", 1.0 / 60}, {"activity_hr_zone_1_s", "Zone 1 (moderate)", "min", 1.0 / 60}, {"activity_hr_zone_2_s", "Zone 2 (intense)", "min", 1.0 / 60}, {"activity_hr_zone_3_s", "Zone 3 (maximal)", "min", 1.0 / 60}}},
	},
	"sleep-heart-rate": {{"Heart rate in sleep", []chartLine{{"sleep_hr_average_bpm", "Average", "bpm", 0}, {"sleep_hr_min_bpm", "Min", "bpm", 0}, {"sleep_hr_max_bpm", "Max", "bpm", 0}}}},
	"pulse-wave": {
		{"Pulse wave velocity", []chartLine{{"pulse_wave_velocity_m_s", "Pulse wave velocity", "m/s", 0}}},
		{"Vascular age", []chartLine{{"vascular_age", "Vascular age", "", 0}}},
	},
	"ecg": {
		{"Heart rate during ECG", []chartLine{{"ecg_heart_rate_bpm", "Heart rate", "bpm", 0}}},
		{"QRS interval", []chartLine{{"qrs_interval", "QRS", "", 0}}},
		{"PR interval", []chartLine{{"pr_interval", "PR", "", 0}}},
		{"QT interval", []chartLine{{"qt_interval", "QT", "", 0}}},
		{"Corrected QT interval", []chartLine{{"qtc_interval", "QTc", "", 0}}},
	},
	"blood-oxygen": {
		{"Blood oxygen", []chartLine{{"spo2_pct", "SpO2", "%", 0}, {"spo2_meter_pct", "SpO2 (oximeter)", "%", 0}}},
		{"Pulse (oximeter)", []chartLine{{"heart_pulse_meter_bpm", "Pulse (oximeter)", "bpm", 0}}},
	},
	"fitness":     {{"VO2 max", []chartLine{{"vo2_max_ml_min_kg", "VO2 max", "ml/min/kg", 0}}}},
	"temperature": {{"Temperature", []chartLine{{"body_temperature_c", "Body", "°C", 0}, {"skin_temperature_c", "Skin", "°C", 0}, {"temperature_c", "Other", "°C", 0}}}},
	"breathing":   {{"Breathing rate in sleep", []chartLine{{"sleep_rr_average", "Average", "br/min", 0}, {"sleep_rr_min", "Min", "br/min", 0}, {"sleep_rr_max", "Max", "br/min", 0}}}},
}

// chartCard is a drawn chart with its title, for the template.
type chartCard struct {
	Title   string
	Chart   *chartView
	Warning string
}

// dailyMeans averages the values of each key per calendar day in loc. A day is a UTC midnight of
// that date, which is what the chart's day arithmetic uses.
func dailyMeans(pts []apiclient.ChartPoint, loc *time.Location) map[string][]chartPoint {
	type acc struct {
		sum float64
		n   int
	}
	sums := map[string]map[time.Time]*acc{}
	for _, p := range pts {
		t := p.T.In(loc)
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		if sums[p.Key] == nil {
			sums[p.Key] = map[time.Time]*acc{}
		}
		a := sums[p.Key][day]
		if a == nil {
			a = &acc{}
			sums[p.Key][day] = a
		}
		a.sum += p.V
		a.n++
	}
	out := make(map[string][]chartPoint, len(sums))
	for key, days := range sums {
		list := make([]chartPoint, 0, len(days))
		for day, a := range days {
			list = append(list, chartPoint{date: day, value: estimate.Value{V: a.sum / float64(a.n), Origin: estimate.OriginMeasured}})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].date.Before(list[j].date) })
		out[key] = list
	}
	return out
}

// chartsFor draws the charts of a section from the daily means, within the range: the days from
// the newest value of the chart back.
func chartsFor(section string, daily map[string][]chartPoint, rng chartRange) []chartCard {
	var cards []chartCard
	for _, def := range sectionCharts[section] {
		var plots []plot
		enough := false
		for _, l := range def.Lines {
			pts := scaled(daily[l.Key], l.Scale)
			plots = append(plots, plot{field: estimate.Field{Key: l.Key, Label: l.Label, Unit: l.Unit}, points: pts,
				class: fmt.Sprintf("s%d", len(plots)), gap: pointGapDays, dots: true, format: "%.1f"})
		}
		plots = inRange(plots, rng.Days)
		plots = slicesDeleteEmpty(plots)
		for i := range plots {
			plots[i].class = fmt.Sprintf("s%d", i)
			enough = enough || len(plots[i].points) >= 2
		}
		if !enough {
			continue
		}
		c, warning := buildChart(plots, rng.Desc)
		cards = append(cards, chartCard{Title: def.Title, Chart: c, Warning: warning})
	}
	return cards
}

// scaled returns the points with their values multiplied by scale (zero or one: as they are).
func scaled(pts []chartPoint, scale float64) []chartPoint {
	if scale == 0 || scale == 1 {
		return pts
	}
	out := make([]chartPoint, len(pts))
	for i, p := range pts {
		out[i] = chartPoint{date: p.date, value: estimate.Value{V: p.value.V * scale, Origin: estimate.OriginMeasured}}
	}
	return out
}

// inRange keeps, for all the lines of one chart, the points within days of the newest of them (every
// point when days is 0).
func inRange(plots []plot, days int) []plot {
	if days <= 0 {
		return plots
	}
	var newest time.Time
	for _, p := range plots {
		if n := len(p.points); n > 0 && p.points[n-1].date.After(newest) {
			newest = p.points[n-1].date
		}
	}
	cutoff := newest.AddDate(0, 0, -(days - 1))
	for i := range plots {
		var kept []chartPoint
		for _, pt := range plots[i].points {
			if !pt.date.Before(cutoff) {
				kept = append(kept, pt)
			}
		}
		plots[i].points = kept
	}
	return plots
}

// slicesDeleteEmpty drops the lines that have no point left.
func slicesDeleteEmpty(plots []plot) []plot {
	out := plots[:0]
	for _, p := range plots {
		if len(p.points) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// rangeOptions are the range links above the charts of a page.
func rangeOptions(basePath string, selected chartRange) []chartOption {
	opts := make([]chartOption, 0, len(chartRanges))
	for _, r := range chartRanges {
		opts = append(opts, chartOption{Label: r.Label, Href: basePath + "?range=" + r.Key, Active: r.Key == selected.Key})
	}
	return opts
}

// sectionNames lists the names of the sections of a page, for the points call.
func sectionNames(secs []section) []string {
	names := make([]string, 0, len(secs))
	for _, s := range secs {
		if len(s.columns) != 0 {
			names = append(names, s.name)
		}
	}
	return names
}
