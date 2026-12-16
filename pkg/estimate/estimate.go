// Package estimate builds one estimated result per day from DEXA scans and scale/body-composition
// readings. Stored readings are only ever read, never changed.
//
// Per field, the estimate is built in these steps:
//
//  1. Per day and per group (measurement method + athlete mode) the first reading at or after
//     MorningHour (04:00) is used, not the average of the day: food, drink and exercise move the
//     impedance, so the morning's readings speak about the same conditions as each other and as a
//     scan (a scan with a time is compared with the reading nearest to it instead, within PairWindow,
//     see nearestReading). Weight follows the same rule, so weight and fat-free mass belong together. A day with
//     no reading after MorningHour averages what it has.
//     Before that, a reading far from the other readings of its group around it, in weight or in
//     fat-free share (a guest on the scale), is left out (see dropOutliers).
//  2. For every day the most accurate group wins, using the user's method ranking.
//  3. DEXA scans calibrate the fat-free mass, the one value a bioimpedance scale really estimates
//     (from the body's water). The scale's weight is the basis and is not corrected, so the factor
//     compares shares, not kilograms: (DEXA fat-free mass / DEXA weight) / (the group's fat-free
//     mass reading / its weight that day). Fat-free mass times that factor, taken from the scale's
//     weight, then has DEXA's fat-free share; a weight difference between the two devices does not
//     end up in the fat mass. Without a weight on either side the factor is the plain ratio of the
//     two fat-free masses. It is stored per group, because e.g. an athlete-mode scale reading is
//     biased differently from a normal-mode one. A group needs its own reading on the scan day to
//     get a factor; the 7-day average is not used. A reading's fat-free mass is its own value, or
//     the weight minus its fat mass, or the weight times (1 − body fat %), so a reading with only a
//     body fat % counts too (a reading without a weight takes the day's mean weight).
//  4. Between two calibrations the factor is blended with a smoothstep curve, so the first half of
//     the gap stays close to the earlier DEXA scan and the second half moves towards the later one.
//     Days before a group's first calibration use its factor, days after the last one use that one.
//     Each daily reading is multiplied by the factor of its own group and day before step 5.
//  5. A day with a reading and at least MinWindowReadings real readings in its centred 7-day
//     window gets the average of those readings; interpolated days are never part of an average.
//     Any other day with a reading keeps that reading. Peaks are kept, not capped. (For fat-free
//     mass this runs on the corrected readings, so the smoothing comes after the calibration.)
//  6. Days without a reading are only a straight line between the days with a reading (the values
//     from step 5), and the last of those is held up to today. Together this is our per-day series.
//  7. Only fat-free mass is calibrated. Fat mass is the day's weight minus that fat-free mass, and
//     body fat % is that fat mass over the weight, so the three add up and are never smoothed
//     themselves. The scale's own values of these two are only used when they can't be calculated.
//  8. Bone mass is not calibrated. The scale's bone mass is a straight line in its fat-free mass, not a
//     measurement, so once a scan has a bone value, every day takes bone from the scans: a straight
//     line between two scans and the nearest scan's value before the first and after the last.
//     Without such a scan the scale's value is used as it is. Lean mass is the fat-free mass minus
//     the bone mass. The bone mass always has a standard deviation (sd): a scan's error and the drift
//     of the true bone since it, or, without a scan, the miss of the scale's formula, which is much
//     larger (see boneAt and boneFormulaSD). With the Kalman smoother the fat-free mass, fat mass,
//     body fat %, lean mass, FMI, LMI, FFMI and Physique Score have one too; BMI never does.
//
// For every field a DEXA value on its own day wins over the calibrated series.
package estimate

import (
	"math"
	"sort"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// WindowDays is the number of days on each side of a day that the rolling average covers
// (3 + 1 + 3 = a 7-day window).
const WindowDays = 3

// MinWindowReadings is how many days with a real reading a window needs before it is averaged.
const MinWindowReadings = 3

// Origin tells where an estimated value came from.
type Origin string

const (
	OriginDexa         Origin = "dexa"         // a DEXA scan on this day
	OriginMeasured     Origin = "measured"     // a reading exists for this day
	OriginInterpolated Origin = "interpolated" // between two days with readings
	OriginHeld         Origin = "held"         // after the last reading, repeating it
)

// Field describes one estimated measurement.
type Field struct {
	Key   string
	Label string
	Unit  string
	// Comparable fields are corrected with a DEXA factor: only fat-free mass. Fat mass and body
	// fat % are calculated from the corrected fat-free mass instead, weight is deliberately left
	// uncorrected, and bone mass is not scaled but taken from the scans (see boneAt).
	Comparable bool
}

// ffmKey is the only field that DEXA scans calibrate.
const ffmKey = "fat_free_mass_kg"

// Fields lists the estimated measurements in display order.
var Fields = []Field{
	{"weight_kg", "Weight", "kg", false},
	{"fat_ratio_pct", "Body fat", "%", false},
	{"fat_mass_kg", "Fat mass", "kg", false},
	{"fat_free_mass_kg", "Fat-free mass", "kg", true},
	{"bone_mass_kg", "Bone mass", "kg", false},
	{"lean_mass_kg", "Lean mass", "kg", false},
	{"hydration_kg", "Hydration", "kg", false},
	{"visceral_fat_index", "Visceral fat index", "", false},
	{"bmi", "BMI", "kg/m²", false},
	{"fmi", "FMI", "kg/m²", false},
	{"lmi", "LMI", "kg/m²", false},
	{"ffmi", "Height-adjusted FFMI", "kg/m²", false},
	{"physique_score", "Physique Score", "", false},
	{"ag_ratio", "A/G ratio", "", false},
	{"pulse_wave_velocity_m_s", "PWV", "m/s", false},
}

// MaxChartFields is how many graphs the estimates chart draws at once: one categorical colour
// each.
const MaxChartFields = 8

// measurementFields are the estimated fields that come from stored measurements (a source's
// measure groups) instead of scale readings. They are never corrected with a DEXA offset.
var measurementFields = []string{"pulse_wave_velocity_m_s"}

// HasMeasurementField reports whether a measurement holds a value of a field that is estimated.
func HasMeasurementField(m *models.Measurement) bool {
	for _, k := range measurementFields {
		if _, ok := m.Values[k]; ok {
			return true
		}
	}
	return false
}

// Options configure Compute.
type Options struct {
	// Today is the last day of the series (the day it falls on in Location); the last known value
	// is held up to it. The zero value ends each series at its last reading.
	Today time.Time
	// Location is the user's time zone: it decides which calendar day a scale reading belongs to.
	// Nil means UTC. DEXA scans are plain dates and are not moved by it.
	Location *time.Location
	// Ranking lists methods, most accurate first. Empty means models.DefaultRanking.
	Ranking []string
	// AthleteDefault breaks ties between the normal and athlete group of the same method.
	AthleteDefault bool
	// Measurements are the user's stored measurements; only the values of measurementFields are used.
	Measurements []models.Measurement
	// HeightCm is needed for BMI, FMI, LMI, FFMI and the Physique Score. Without it they are left out.
	HeightCm *float64
	// KeepOutliers keeps readings that are far from the other readings of their group (see
	// dropOutliers). By default they are left out. It exists for the backtest.
	KeepOutliers bool
	// Covariates moves readings to the conditions of a morning reading with a small per-group
	// regression on the hour, the weekday and the water (see adjustForCovariates). Off by default.
	Covariates bool
	// Water holds the stored measurements that carry extracellular water, for Covariates. They are
	// not estimated fields.
	Water []models.Measurement
	// Kalman replaces the factor, the smoothstep blend, the 7-day average and the straight-line
	// filling of the fat-free mass with a Kalman smoother (see kalman.go). Off by default.
	Kalman bool
}

// Value is an estimated value with its origin.
type Value struct {
	V      float64 `json:"value"`
	Origin Origin  `json:"origin"`
	// Raw is the selected raw daily reading, set only on days with a reading.
	Raw *float64 `json:"raw,omitempty"`
	// Method and AthleteMode name the reading group the value is based on (empty for DEXA).
	Method      string `json:"method,omitempty"`
	AthleteMode bool   `json:"athlete_mode,omitempty"`
	// Corrected is set only on a value a DEXA factor was applied to (the fat-free mass). Values
	// calculated from it are not marked.
	Corrected bool `json:"corrected,omitempty"`
	// SD is the standard deviation of the value. The bone mass always has one (see boneAt and
	// boneFormulaSD); the fat-free mass, fat mass, body fat %, lean mass, FMI, LMI, FFMI and Physique
	// Score have one only with the Kalman smoother. BMI never has one: the weight is exact.
	SD *float64 `json:"sd,omitempty"`
	// Scan is the scan's own value on a scan day where the Kalman smoother's estimate took its
	// place (the origin is still dexa).
	Scan *float64 `json:"scan,omitempty"`
}

// DayEstimate is the estimate for a single day.
type DayEstimate struct {
	Date   time.Time        `json:"date"`
	Values map[string]Value `json:"values"`
}

// Calibration is the reading-to-DEXA factor observed at a DEXA scan, for one reading group: the
// scan's fat-free share of its weight over the group's reading's (see the package comment).
type Calibration struct {
	Date        time.Time          `json:"date"`
	Method      string             `json:"method"`
	AthleteMode bool               `json:"athlete_mode"`
	Factors     map[string]float64 `json:"factors"`
	// Offsets is deprecated: calibrations used to be an offset on body fat %. It is always empty
	// and only kept so that clients reading it keep working.
	Offsets map[string]float64 `json:"offsets"`
}

// Result is the output of Compute.
type Result struct {
	Days         []DayEstimate `json:"days"`         // newest first
	Calibrations []Calibration `json:"calibrations"` // oldest first
	// Smoother is what the Kalman smoother learned, set only when it ran.
	Smoother *SmootherFit `json:"smoother,omitempty"`
}

// WithinDays returns the part of days (newest first) within n days of the newest day, the newest
// day counting as the first. An n of 0 or less returns all of them. The result shares the slice.
func WithinDays(days []DayEstimate, n int) []DayEstimate {
	if n <= 0 || len(days) == 0 {
		return days
	}
	cutoff := days[0].Date.AddDate(0, 0, -(n - 1))
	k := 0
	for k < len(days) && !days[k].Date.Before(cutoff) {
		k++
	}
	return days[:k]
}

const dayDur = 24 * time.Hour

// day is the calendar date of t in UTC, as a UTC midnight. It is used for DEXA scans, which are
// stored as plain dates.
func day(t time.Time) time.Time { return t.UTC().Truncate(dayDur) }

// localDay is the calendar date of t in loc, as a UTC midnight, so days from different time zones
// can be compared and stepped through in whole 24-hour units.
func localDay(t time.Time, loc *time.Location) time.Time {
	if loc == nil {
		return day(t)
	}
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// weight is the blend weight for the later calibration at fraction t (0..1) of the gap.
func weight(t float64) float64 { return t * t * (3 - 2*t) }

// scaleGet is a reading's value of a field. dayWeight is the mean weight of the reading's day, for
// a reading that has none of its own (see ffmKey).
func scaleGet(r *models.ScaleReading, key string, dayWeight *float64) *float64 {
	switch key {
	case "weight_kg":
		return r.WeightKg
	case "fat_ratio_pct":
		return r.FatRatioPct
	case "fat_mass_kg":
		return r.FatMassKg
	case ffmKey:
		// Not every reading has one: a caliper gives a body fat % (and no weight) and a scale a fat
		// mass. The weight of the day stands in for a reading without one, so that the method
		// ranking still decides which body fat % is used.
		w := r.WeightKg
		if w == nil {
			w = dayWeight
		}
		switch {
		case r.FatFreeMassKg != nil:
			return r.FatFreeMassKg
		case w != nil && r.FatMassKg != nil:
			v := *w - *r.FatMassKg
			return &v
		case w != nil && r.FatRatioPct != nil:
			v := *w * (1 - *r.FatRatioPct/100)
			return &v
		}
	case "bone_mass_kg":
		return r.BoneMassKg
	case "hydration_kg":
		return r.HydrationKg
	case "visceral_fat_index":
		return r.VisceralFatIndex
	}
	return nil
}

func dexaGet(d *models.DexaScan, key string) *float64 {
	switch key {
	case "weight_kg":
		return d.WeightKg
	case "fat_ratio_pct":
		return d.FatRatioPct
	case "fat_mass_kg":
		return d.FatMassKg
	case "fat_free_mass_kg":
		return d.FatFreeMassKg
	case "bone_mass_kg":
		return d.BoneMassKg
	case "lean_mass_kg":
		return d.LeanMassKg
	case "ag_ratio":
		if d.AndroidFatPct != nil && d.GynoidFatPct != nil && *d.GynoidFatPct > 0 {
			ratio := *d.AndroidFatPct / *d.GynoidFatPct
			return &ratio
		}
	}
	return nil
}

// group is a measurement method combined with athlete mode.
type group struct {
	method  string
	athlete bool
}

// ranker orders groups by accuracy.
type ranker struct {
	idx            map[string]int
	athleteDefault bool
}

func newRanker(o Options) ranker {
	keys := models.NormalizeRanking(o.Ranking)
	r := ranker{idx: make(map[string]int, len(keys)), athleteDefault: o.AthleteDefault}
	for i, k := range keys {
		r.idx[k] = i
	}
	return r
}

func (r ranker) rank(m string) int {
	if i, ok := r.idx[m]; ok {
		return i
	}
	return len(r.idx)
}

// better reports whether a is more accurate than b. Same method: the athlete mode matching the
// user default wins. Remaining ties are broken deterministically.
func (r ranker) better(a, b group) bool {
	if ra, rb := r.rank(a.method), r.rank(b.method); ra != rb {
		return ra < rb
	}
	if a.method != b.method {
		return a.method < b.method
	}
	if a.athlete != b.athlete {
		return a.athlete == r.athleteDefault
	}
	return false
}

// MorningHour is the hour (local time) from which a reading counts as the morning's. Food, drink
// and exercise move bioimpedance during the day, so of the readings of one day the first one at or
// after this hour is used, not their average. Readings before it (a night-time weigh-in) only count
// on a day without a later one.
const MorningHour = 4

// obs is one reading's value of a field.
type obs struct {
	at time.Time
	v  float64
}

// pickMorning reduces the values of one field, group and day to the one the estimates use: the
// earliest at or after MorningHour (several at the same moment are averaged), and on a day with none
// of those the average of all of them.
func pickMorning(list []obs, loc *time.Location) float64 {
	if loc == nil {
		loc = time.UTC
	}
	var first time.Time
	found := false
	for _, o := range list {
		if o.at.In(loc).Hour() >= MorningHour && (!found || o.at.Before(first)) {
			first, found = o.at, true
		}
	}
	sum, n := 0.0, 0
	for _, o := range list {
		if !found || o.at.Equal(first) {
			sum += o.v
			n++
		}
	}
	return sum / float64(n)
}

// dayWeights is the weight of every local day that has a reading with a weight: the morning's
// (see pickMorning).
func dayWeights(readings []models.ScaleReading, loc *time.Location) map[time.Time]*float64 {
	lists := map[time.Time][]obs{}
	for i := range readings {
		if readings[i].WeightKg == nil {
			continue
		}
		d := localDay(readings[i].MeasuredAt, loc)
		lists[d] = append(lists[d], obs{readings[i].MeasuredAt, *readings[i].WeightKg})
	}
	out := make(map[time.Time]*float64, len(lists))
	for d, l := range lists {
		w := pickMorning(l, loc)
		out[d] = &w
	}
	return out
}

// daily picks one value of each field per day and group: the morning reading's (see pickMorning),
// ignoring missing values. Stored measurements (not scale readings) are averaged.
// Result: field key → day → group → value.
func daily(readings []models.ScaleReading, measurements []models.Measurement, loc *time.Location) map[string]map[time.Time]map[group]float64 {
	lists := map[string]map[time.Time]map[group][]obs{}
	add := func(key string, d time.Time, g group, o obs) {
		if lists[key] == nil {
			lists[key] = map[time.Time]map[group][]obs{}
		}
		if lists[key][d] == nil {
			lists[key][d] = map[group][]obs{}
		}
		lists[key][d][g] = append(lists[key][d][g], o)
	}
	dayWeight := dayWeights(readings, loc)
	for i := range readings {
		r := &readings[i]
		d := localDay(r.MeasuredAt, loc)
		g := group{r.Method, r.AthleteMode}
		if g.method == "" {
			g.method = models.MethodScale
		}
		for _, f := range Fields {
			if v := scaleGet(r, f.Key, dayWeight[d]); v != nil {
				add(f.Key, d, g, obs{r.MeasuredAt, *v})
			}
		}
	}
	measured := map[string]bool{}
	for _, k := range measurementFields {
		measured[k] = true
	}
	for i := range measurements {
		m := &measurements[i]
		d := localDay(m.MeasuredAt, loc)
		g := group{method: m.Method}
		if g.method == "" {
			g.method = models.MethodDevice
		}
		for _, key := range measurementFields {
			if v, ok := m.Values[key]; ok {
				add(key, d, g, obs{m.MeasuredAt, v})
			}
		}
	}
	out := make(map[string]map[time.Time]map[group]float64, len(lists))
	for k, byDay := range lists {
		out[k] = map[time.Time]map[group]float64{}
		for d, byGroup := range byDay {
			out[k][d] = map[group]float64{}
			for g, l := range byGroup {
				if measured[k] {
					sum := 0.0
					for _, o := range l {
						sum += o.v
					}
					out[k][d][g] = sum / float64(len(l))
				} else {
					out[k][d][g] = pickMorning(l, loc)
				}
			}
		}
	}
	return out
}

// seriesDay is one day of a field's per-day series.
type seriesDay struct {
	origin Origin
	raw    float64 // selected raw daily reading, valid when origin == OriginMeasured
	smooth float64 // average of the real readings in the window, or interpolated between such days
	grp    group   // group the value is based on (window group for non-measured days)
	// mix counts the groups of the real readings in the window, when more than one group is in
	// it. The offset then is the average of those groups' own offsets, not that of grp alone.
	mix map[group]int
}

// series is a field's per-day series from first up to the end day.
type series struct {
	first time.Time
	days  []seriesDay
}

func (s *series) at(d time.Time) (*seriesDay, bool) {
	if s == nil || d.Before(s.first) {
		return nil, false
	}
	i := int(d.Sub(s.first) / dayDur)
	if i >= len(s.days) {
		return nil, false
	}
	return &s.days[i], true
}

// MaxSeriesDays is the longest series of days one field is computed over: about 50 years.
const MaxSeriesDays = 50 * 366

// buildSeries selects the best reading per day, fills missing days and smooths the result.
func buildSeries(byDay map[time.Time]map[group]float64, rk ranker, today time.Time) *series {
	if len(byDay) == 0 {
		return nil
	}
	var known []time.Time
	for d := range byDay {
		known = append(known, d)
	}
	sort.Slice(known, func(i, j int) bool { return known[i].Before(known[j]) })
	// The series has a value for every day from the first reading to the last (or today), so one
	// reading in year 1 would make it 700,000 days. Readings later than tomorrow and further back
	// than MaxSeriesDays are left out: stored data from before the dates were checked cannot cost
	// more than a normal series, and cannot push real readings out either.
	if !today.IsZero() {
		t := day(today)
		lo, hi := t.Add(-(MaxSeriesDays-1)*dayDur), t.Add(dayDur)
		kept := known[:0]
		for _, d := range known {
			if !d.Before(lo) && !d.After(hi) {
				kept = append(kept, d)
			}
		}
		if known = kept; len(known) == 0 {
			return nil
		}
	}
	first, last := known[0], known[len(known)-1]
	end := last
	if !today.IsZero() && day(today).After(end) {
		end = day(today)
	}
	if cut := end.Add(-(MaxSeriesDays - 1) * dayDur); first.Before(cut) { // no today to go by: keep the latest
		i := sort.Search(len(known), func(i int) bool { return !known[i].Before(cut) })
		known = known[i:]
		first = known[0]
	}
	n := int(end.Sub(first)/dayDur) + 1
	s := &series{first: first, days: make([]seriesDay, n)}

	// Step 2: most accurate group per measured day.
	var mi []int // indices of measured days
	for _, d := range known {
		i := int(d.Sub(first) / dayDur)
		var best group
		haveBest := false
		for g := range byDay[d] {
			if !haveBest || rk.better(g, best) {
				best, haveBest = g, true
			}
		}
		v := byDay[d][best]
		s.days[i] = seriesDay{origin: OriginMeasured, raw: v, grp: best}
		mi = append(mi, i)
	}

	// Days without a reading are interpolated between readings, or held after the last one.
	for k := 0; k+1 < len(mi); k++ {
		for i := mi[k] + 1; i < mi[k+1]; i++ {
			s.days[i].origin = OriginInterpolated
		}
	}
	for i := mi[len(mi)-1] + 1; i < n; i++ {
		s.days[i].origin = OriginHeld
	}

	// Step 3: anchor days. A day with enough real readings in its window gets their average; any
	// other day with a reading keeps that reading. Filled days never enter an average.
	var anchors []int
	for i := range s.days {
		if s.days[i].origin != OriginMeasured {
			continue
		}
		sum, count := 0.0, 0
		for j := max(0, i-WindowDays); j <= min(n-1, i+WindowDays); j++ {
			if s.days[j].origin == OriginMeasured {
				sum += s.days[j].raw
				count++
			}
		}
		if count >= MinWindowReadings {
			s.days[i].smooth = sum / float64(count)
		} else {
			s.days[i].smooth = s.days[i].raw
		}
		anchors = append(anchors, i)
	}

	// Step 4: the remaining days are a straight line between anchors, then the last anchor is held.
	for k := 0; k+1 < len(anchors); k++ {
		a, b := anchors[k], anchors[k+1]
		for i := a + 1; i < b; i++ {
			t := float64(i-a) / float64(b-a)
			s.days[i].smooth = s.days[a].smooth + t*(s.days[b].smooth-s.days[a].smooth)
		}
	}
	lastAnchor := anchors[len(anchors)-1]
	for i := lastAnchor + 1; i < n; i++ {
		s.days[i].smooth = s.days[lastAnchor].smooth
	}

	// Window group for filled days: most common measured group within the window, ties to the more
	// accurate one; with no measured day in the window, the group of the nearest measured day.
	for i := range s.days {
		counts := map[group]int{}
		total := 0
		for j := max(0, i-WindowDays); j <= min(n-1, i+WindowDays); j++ {
			if s.days[j].origin == OriginMeasured {
				counts[s.days[j].grp]++
				total++
			}
		}
		if s.days[i].origin == OriginMeasured {
			// A measured day below the window minimum keeps its own reading, so no mix.
			if total >= MinWindowReadings && len(counts) > 1 {
				s.days[i].mix = counts
			}
			continue
		}
		if len(counts) > 1 {
			s.days[i].mix = counts
		}
		var best group
		bestN := 0
		for g, c := range counts {
			if c > bestN || (c == bestN && rk.better(g, best)) {
				best, bestN = g, c
			}
		}
		if bestN == 0 {
			dist := n + 1
			for _, j := range mi {
				d := j - i
				if d < 0 {
					d = -d
				}
				if d < dist {
					dist, best = d, s.days[j].grp
				}
			}
		}
		s.days[i].grp = best
	}
	return s
}

// PairWindow is how far from a scan's time a reading may be to be compared with it.
const PairWindow = 3 * time.Hour

// pairing is the reading a scan is compared with.
type pairing struct {
	ffm, weight float64
	haveWeight  bool
}

// nearestReading is the reading of group g nearest to at, within PairWindow, that has a fat-free
// mass (see scaleGet). Of two equally near readings the earlier one wins.
func nearestReading(readings []models.ScaleReading, g group, at time.Time, dayWeight map[time.Time]*float64, loc *time.Location) (pairing, bool) {
	var best pairing
	var bestDist time.Duration
	var bestAt time.Time
	found := false
	for i := range readings {
		r := &readings[i]
		rg := group{r.Method, r.AthleteMode}
		if rg.method == "" {
			rg.method = models.MethodScale
		}
		dist := r.MeasuredAt.Sub(at)
		if dist < 0 {
			dist = -dist
		}
		if rg != g || dist > PairWindow {
			continue
		}
		v := scaleGet(r, ffmKey, dayWeight[localDay(r.MeasuredAt, loc)])
		if v == nil || (found && (dist > bestDist || (dist == bestDist && !r.MeasuredAt.Before(bestAt)))) {
			continue
		}
		best = pairing{ffm: *v}
		if r.WeightKg != nil {
			best.weight, best.haveWeight = *r.WeightKg, true
		}
		bestDist, bestAt, found = dist, r.MeasuredAt, true
	}
	return best, found
}

// point is the calibration factor found at a scan.
type point struct {
	date  time.Time
	value float64
}

// deriveFromFFM makes a day's fat-free mass, fat mass and body fat % agree with its weight, the way
// a bioimpedance scale gets them: fat mass is the weight minus the fat-free mass, and body fat % is
// the fat mass over the weight. The scale's own values of these are replaced; a DEXA value of one
// itself is kept (a DEXA fat mass without a DEXA fat-free mass makes the fat-free mass the weight
// minus it). The fat-free mass of a calibrated day is already corrected, and is never more than
// the weight. A day without a fat-free mass starts from its fat mass or its body fat %, so a
// caliper reading still gives all three. Without a weight nothing changes.
func deriveFromFFM(vals map[string]Value) {
	w, haveW := vals["weight_kg"]
	if !haveW {
		return
	}
	fm, haveFM := vals["fat_mass_kg"]
	ffm, haveFFM := vals[ffmKey]
	fat, haveFat := vals["fat_ratio_pct"]
	switch {
	case haveFM && fm.Origin == OriginDexa && ffm.Origin != OriginDexa:
		ffm = calculatedValue(fm, max(w.V-fm.V, 0))
	case haveFFM:
		if ffm.Origin != OriginDexa {
			ffm.V = min(max(ffm.V, 0), w.V)
		}
	case haveFM:
		ffm = calculatedValue(fm, max(w.V-fm.V, 0))
	case haveFat:
		ffm = calculatedValue(fat, w.V*(1-fat.V/100))
	default:
		return
	}
	vals[ffmKey] = ffm
	if fm.Origin != OriginDexa {
		fm = calculatedValue(ffm, max(w.V-ffm.V, 0))
		fm.SD = derivedSD(ffm.SD, 1)
		vals["fat_mass_kg"] = fm
	}
	if fat.Origin != OriginDexa && w.V > 0 {
		fat = calculatedValue(fm, fm.V/w.V*100)
		fat.SD = derivedSD(ffm.SD, 100/w.V)
		vals["fat_ratio_pct"] = fat
	}
}

// derivedSD is the standard deviation of a value calculated from one that has sd, times scale; nil
// when the source has none.
func derivedSD(sd *float64, scale float64) *float64 {
	if sd == nil {
		return nil
	}
	v := *sd * scale
	return &v
}

// dexaWeight is the weight of a scan day: the scan's own, or its fat-free mass (ffm) plus its fat
// mass. It is what the scan's fat-free share is taken of.
func dexaWeight(v map[string]float64, ffm float64) (float64, bool) {
	w, ok := v["weight_kg"]
	if fm, haveFM := v["fat_mass_kg"]; !ok && haveFM {
		w, ok = ffm+fm, true
	}
	return w, ok && w > 0
}

// dexaFFM is the fat-free mass of a scan day: the scan's own, else lean mass plus bone mass, else
// weight minus fat mass, else weight times (1 − body fat %). It is what the scale's fat-free mass is
// calibrated to (by its share of the weight, see dexaWeight).
func dexaFFM(v map[string]float64) (float64, bool) {
	w, haveW := v["weight_kg"]
	ffm, ok := v[ffmKey]
	lean, haveLean := v["lean_mass_kg"]
	bone, haveBone := v["bone_mass_kg"]
	fm, haveFM := v["fat_mass_kg"]
	fat, haveFat := v["fat_ratio_pct"]
	switch {
	case ok:
	case haveLean && haveBone:
		ffm = lean + bone
	case haveW && haveFM:
		ffm = w - fm
	case haveW && haveFat:
		ffm = w * (1 - fat/100)
	default:
		return 0, false
	}
	return ffm, ffm > 0
}

// What the standard deviation of the bone mass is made of, all as shares of the value. A scan reads
// bone with a precision of about 1 % (DEXA, whole body); true bone drifts by about 1 % a year, as a
// random walk; and the scale's bone value, a straight line in its fat-free mass, misses a person's
// real bone by about 10 %. The last is an assumption: it is to be measured as the gap between the
// scale's bone and the scan's on scan days.
const (
	boneScanNoise    = 0.01
	boneDrift        = 0.01
	boneFormulaNoise = 0.10
	boneFormulaSlope = 0.046 // the scale's bone mass per kg of fat-free mass (see boneFormulaSD)
)

// boneAt is the bone mass on day d from the scans that have one (scanDays, oldest first; valueOn
// gives a scan day's value, and d is not one of them). Bone mass changes slowly and the scale's
// value is only a line in its fat-free mass, so between two scans it is a straight line, and before
// the first and after the last scan it is that scan's value. Its standard deviation is that of a
// scan's error and of the drift of the true bone since the scan: between two scans the error of the
// straight line (the two scans' errors, weighted, and a Brownian bridge for the drift), outside them
// the error of one scan and a drift that grows with the days since it.
func boneAt(scanDays []time.Time, valueOn func(time.Time) float64, d time.Time) Value {
	next := sort.Search(len(scanDays), func(i int) bool { return scanDays[i].After(d) })
	days := func(a, b time.Time) float64 { return float64(b.Sub(a)) / float64(dayDur) }
	var v Value
	var variance float64 // as a share of the value, squared
	switch {
	case next == 0:
		v = Value{V: valueOn(scanDays[0]), Origin: OriginHeld}
		variance = boneScanNoise*boneScanNoise + boneDrift*boneDrift/365*days(d, scanDays[0])
	case next == len(scanDays):
		v = Value{V: valueOn(scanDays[next-1]), Origin: OriginHeld}
		variance = boneScanNoise*boneScanNoise + boneDrift*boneDrift/365*days(scanDays[next-1], d)
	default:
		d0, d1 := scanDays[next-1], scanDays[next]
		v0, v1 := valueOn(d0), valueOn(d1)
		t := float64(d.Sub(d0)) / float64(d1.Sub(d0))
		v = Value{V: v0 + t*(v1-v0), Origin: OriginInterpolated}
		variance = boneScanNoise*boneScanNoise*((1-t)*(1-t)+t*t) +
			boneDrift*boneDrift/365*days(d0, d)*days(d, d1)/days(d0, d1)
	}
	sd := math.Sqrt(variance) * math.Abs(v.V)
	v.SD = &sd
	return v
}

// boneScanSD is the standard deviation of the bone mass v on a scan day.
func boneScanSD(v float64) *float64 {
	sd := boneScanNoise * math.Abs(v)
	return &sd
}

// boneFormulaSD gives the scale's bone mass of a day (a user with no scan that has bone mass) a
// standard deviation: how far the formula is from a person's real bone, and, when the day's fat-free
// mass has one, the part of its error that the formula carries over (the bone is a straight line in it).
func boneFormulaSD(vals map[string]Value) {
	bone, ok := vals["bone_mass_kg"]
	if !ok {
		return
	}
	variance := math.Pow(boneFormulaNoise*bone.V, 2)
	if sd := vals[ffmKey].SD; sd != nil {
		variance += math.Pow(boneFormulaSlope**sd, 2)
	}
	sd := math.Sqrt(variance)
	bone.SD = &sd
	vals["bone_mass_kg"] = bone
}

// deriveLeanMass sets a day's lean mass to its fat-free mass minus its bone mass. A DEXA value of
// the lean mass itself is kept. Without both inputs nothing is calculated. The lean mass has a
// standard deviation only when the fat-free mass has one (the Kalman smoother), the two errors being
// independent; the bone mass's alone would claim a certainty the lean mass does not have.
func deriveLeanMass(vals map[string]Value) {
	ffm, haveFFM := vals["fat_free_mass_kg"]
	bone, haveBone := vals["bone_mass_kg"]
	if !haveFFM || !haveBone || vals["lean_mass_kg"].Origin == OriginDexa {
		return
	}
	lean := calculatedValue(ffm, ffm.V-bone.V)
	if ffm.SD != nil && bone.SD != nil {
		sd := math.Hypot(*ffm.SD, *bone.SD)
		lean.SD = &sd
	}
	vals["lean_mass_kg"] = lean
}

// deriveBodyIndices sets BMI, FMI, LMI and FFMI: weight, fat mass, lean mass and fat-free mass
// divided by height squared. FMI, LMI and FFMI carry the standard deviation of their source divided
// by the height squared; BMI has none, as the weight is exact. FFMI is height-adjusted as in the research papers (Kouri et al.,
// 1995): FFMI + 6.1 × (1.8 − H), with H the height in metres.
func deriveBodyIndices(vals map[string]Value, heightCm *float64) {
	if heightCm == nil || *heightCm <= 0 {
		return
	}
	metres := *heightCm / 100
	for _, index := range []struct{ key, from string }{
		{"bmi", "weight_kg"}, {"fmi", "fat_mass_kg"}, {"lmi", "lean_mass_kg"},
	} {
		if source, ok := vals[index.from]; ok {
			v := calculatedValue(source, source.V/(metres*metres))
			if index.key != "bmi" { // the weight is exact, so BMI has no sd
				v.SD = derivedSD(source.SD, 1/(metres*metres))
			}
			vals[index.key] = v
		}
	}
	if source, ok := vals["fat_free_mass_kg"]; ok {
		ffmi := source.V/(metres*metres) + 6.1*(1.8-metres)
		v := calculatedValue(source, ffmi)
		v.SD = derivedSD(source.SD, 1/(metres*metres))
		vals["ffmi"] = v
	}
}

// derivePhysiqueScore sets the Physique Score:
//
//	FFMI × exp(−1.5 × [(BF / (1 − BF)) − (0.12 / 0.88)])
//
// with FFMI the day's height-adjusted FFMI, that is FFMI + 6.1 × (1.8 − H) (H the height in metres),
// and BF the body fat as a fraction (12% is 0.12). So it needs the height, FFMI and body fat %. It
// is left out at 100% body fat, where BF / (1 − BF) is undefined.
//
// Its standard deviation, when FFMI and body fat % both have one, follows from the Kalman smoother's
// single share s: a higher s raises FFMI and lowers BF by the same step, and both raise the score, so
// the two terms of the first-order error add (they are fully correlated, not independent):
//
//	sd = E × sd(FFMI) + FFMI × E × 1.5 / (1 − BF)² × sd(BF)
//
// with E the exponential factor of the formula and sd(BF) as a fraction.
func derivePhysiqueScore(vals map[string]Value, heightCm *float64) {
	ffmi, haveFFMI := vals["ffmi"]
	fat, haveFat := vals["fat_ratio_pct"]
	if heightCm == nil || *heightCm <= 0 || !haveFFMI || !haveFat || fat.V >= 100 {
		return
	}
	bf := fat.V / 100
	factor := math.Exp(-1.5 * ((bf / (1 - bf)) - (0.12 / 0.88)))
	v := calculatedValue(ffmi, ffmi.V*factor)
	if ffmi.SD != nil && fat.SD != nil {
		sdFFMI, sdBF := *ffmi.SD, *fat.SD/100
		sd := factor*sdFFMI + ffmi.V*factor*1.5/((1-bf)*(1-bf))*sdBF
		v.SD = &sd
	}
	vals["physique_score"] = v
}

// calculatedValue returns value as a Value calculated from source: it takes over the origin and
// group of source. It is never marked corrected: only the value a factor was applied to is.
func calculatedValue(source Value, value float64) Value {
	// The number is calculated from source, so its origin, group and raw reading are source's too:
	// an own reading of the same field (a scale's fat mass) would otherwise be shown next to a
	// value it did not produce.
	v := Value{Origin: source.Origin, Method: source.Method, AthleteMode: source.AthleteMode}
	if v.Origin == OriginDexa {
		v.Origin = OriginMeasured // calculated, not a value of the scan itself
	}
	v.V = value
	return v
}

// Compute returns the per-day estimates and the calibrations used. The inputs are not modified.
func Compute(scans []models.DexaScan, readings []models.ScaleReading, o Options) Result {
	rk := newRanker(o)
	if !o.KeepOutliers {
		readings = dropOutliers(readings)
	}
	if o.Covariates {
		readings = adjustForCovariates(readings, waterByTime(o.Water), o.Location)
	}
	byField := daily(readings, o.Measurements, o.Location)
	var today time.Time
	if !o.Today.IsZero() {
		today = localDay(o.Today, o.Location)
	}

	sorted := append([]models.DexaScan(nil), scans...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := day(sorted[i].MeasuredAt), day(sorted[j].MeasuredAt)
		if !a.Equal(b) {
			return a.Before(b)
		}
		return sorted[i].ID < sorted[j].ID
	})

	// DEXA values per day; a later scan on the same day overrides per field.
	dexaDay := map[time.Time]map[string]float64{}
	takenAt := map[time.Time]time.Time{} // the moment of a scan day's latest scan that has one
	for i := range sorted {
		s := &sorted[i]
		d := day(s.MeasuredAt)
		if s.TakenAt != nil {
			takenAt[d] = *s.TakenAt
		}
		if dexaDay[d] == nil {
			dexaDay[d] = map[string]float64{}
		}
		for _, f := range Fields {
			if v := dexaGet(s, f.Key); v != nil {
				dexaDay[d][f.Key] = *v
			}
		}
	}

	// Calibrations: the factor between each scan's fat-free mass and the group's own reading on that
	// day. A group without a reading on the scan day gets no calibration from that scan.
	points := map[group][]point{}
	type calID struct {
		date time.Time
		grp  group
	}
	calFactors := map[calID]float64{}
	var dexaDays []time.Time
	for d := range dexaDay {
		dexaDays = append(dexaDays, d)
	}
	sort.Slice(dexaDays, func(i, j int) bool { return dexaDays[i].Before(dexaDays[j]) })
	dayWeight := dayWeights(readings, o.Location)
	for _, d := range dexaDays {
		target, ok := dexaFFM(dexaDay[d])
		if !ok {
			continue
		}
		dexaW, haveDexaW := dexaWeight(dexaDay[d], target)
		for g, measured := range byField[ffmKey][d] {
			// The reading the scan is compared with: the one nearest to its time, when the scan has
			// one and there is a reading within PairWindow; else the day's morning reading.
			scaleW, haveScaleW := byField["weight_kg"][d][g]
			if at, ok := takenAt[d]; ok {
				if p, ok := nearestReading(readings, g, at, dayWeight, o.Location); ok {
					measured, scaleW, haveScaleW = p.ffm, p.weight, p.haveWeight
				}
			}
			if measured <= 0 {
				continue
			}
			factor := target / measured
			// Compare shares of the weight when both devices have one: factor = (F_dexa / W_dexa) /
			// (F_scale / W_scale), so that scale weight × scale share × factor is DEXA's share.
			if m := dayWeight[d]; !haveScaleW && m != nil {
				scaleW, haveScaleW = *m, true
			}
			if haveDexaW && haveScaleW && scaleW > 0 {
				factor *= scaleW / dexaW
			}
			points[g] = append(points[g], point{d, factor})
			calFactors[calID{d, g}] = factor
		}
	}
	// The Kalman smoother, when it is on and has an observation, takes the place of the factor, the
	// blend, the 7-day average and the filling for the fat-free mass (the calibrations above are then
	// only reported).
	var sm *shareSmoother
	if o.Kalman {
		sm = smoothShare(shareInputs{
			ffm: byField[ffmKey], weight: byField["weight_kg"], dayWeight: dayWeight, scans: dexaDay,
			takenAt: takenAt, readings: readings, loc: o.Location, today: today,
		})
	}
	var cals []Calibration
	for id, factor := range calFactors {
		cals = append(cals, Calibration{
			Date: id.date, Method: id.grp.method, AthleteMode: id.grp.athlete,
			Factors: map[string]float64{ffmKey: factor}, Offsets: map[string]float64{},
		})
	}
	sort.Slice(cals, func(i, j int) bool {
		a, b := cals[i], cals[j]
		if !a.Date.Equal(b.Date) {
			return a.Date.Before(b.Date)
		}
		if a.Method != b.Method {
			return a.Method < b.Method
		}
		return !a.AthleteMode && b.AthleteMode
	})

	// factorAt returns the blended factor for a group on day d; 1 for a group without calibration.
	factorAt := func(g group, d time.Time) float64 {
		pts := points[g]
		var c1, c2 *point
		for i := range pts {
			if !pts[i].date.After(d) {
				c1 = &pts[i]
			} else if c2 == nil {
				c2 = &pts[i]
			}
		}
		switch {
		case c1 == nil && c2 == nil:
			return 1
		case c1 == nil: // before the group's first calibration
			return c2.value
		case c2 == nil:
			return c1.value
		}
		t := float64(d.Sub(c1.date)) / float64(c2.date.Sub(c1.date))
		w := weight(t)
		return (1-w)*c1.value + w*c2.value
	}
	// calibrated reports whether a day's value is based on a group with a calibration, or on a window
	// that mixes groups of which one has.
	calibrated := func(sd *seriesDay) bool {
		if len(points[sd.grp]) > 0 {
			return true
		}
		for g := range sd.mix {
			if len(points[g]) > 0 {
				return true
			}
		}
		return false
	}

	// The calibration comes before the smoothing: every daily reading gets the factor of its own
	// group and day, and only then are the readings averaged and the gaps filled.
	all := map[string]*series{}
	for _, f := range Fields {
		raw := byField[f.Key]
		byDay := raw
		if f.Comparable && sm == nil {
			byDay = make(map[time.Time]map[group]float64, len(raw))
			for d, byGroup := range raw {
				byDay[d] = make(map[group]float64, len(byGroup))
				for g, v := range byGroup {
					byDay[d][g] = v * factorAt(g, d)
				}
			}
		}
		all[f.Key] = buildSeries(byDay, rk, today)
	}
	if sm != nil {
		sm.claim(all[ffmKey])
	}

	// Bone mass comes from the scans that have it, not from the scale (see boneAt).
	var boneDays []time.Time
	for _, d := range dexaDays {
		if _, ok := dexaDay[d]["bone_mass_kg"]; ok {
			boneDays = append(boneDays, d)
		}
	}

	days := map[time.Time]bool{}
	for _, s := range all {
		if s == nil {
			continue
		}
		for i := range s.days {
			days[s.first.Add(time.Duration(i)*dayDur)] = true
		}
	}
	for d := range dexaDay {
		days[d] = true
	}
	res := Result{Calibrations: cals, Smoother: sm.summary()}
	for d := range days {
		est := DayEstimate{Date: d, Values: map[string]Value{}}
		for _, f := range Fields {
			if v, ok := dexaDay[d][f.Key]; ok && !sm.takes(d, f.Key) {
				val := Value{V: v, Origin: OriginDexa}
				if f.Key == "bone_mass_kg" {
					val.SD = boneScanSD(v)
				}
				est.Values[f.Key] = val
				continue
			}
			if f.Key == "bone_mass_kg" && len(boneDays) > 0 {
				est.Values[f.Key] = boneAt(boneDays, func(t time.Time) float64 { return dexaDay[t][f.Key] }, d)
				continue
			}
			sd, ok := all[f.Key].at(d)
			if !ok {
				continue
			}
			v := Value{V: sd.smooth, Origin: sd.origin, Method: sd.grp.method, AthleteMode: sd.grp.athlete}
			if sd.origin == OriginMeasured {
				raw := sd.raw
				if f.Comparable { // the series holds the corrected reading; show what the scale said
					raw = byField[f.Key][d][sd.grp]
				}
				v.Raw = &raw
			}
			v.Corrected = f.Comparable && sm == nil && calibrated(sd)
			if f.Key == ffmKey && sm != nil {
				w, haveW := est.Values["weight_kg"] // weight comes first in Fields
				v = sm.ffmValue(v, d, w, haveW)
			}
			est.Values[f.Key] = v
		}
		if len(boneDays) == 0 {
			boneFormulaSD(est.Values)
		}
		deriveFromFFM(est.Values)
		deriveLeanMass(est.Values)
		sm.markScan(est.Values, d, dexaDay[d])
		deriveBodyIndices(est.Values, o.HeightCm)
		derivePhysiqueScore(est.Values, o.HeightCm)
		if _, ok := est.Values["ag_ratio"]; !ok {
			// A/G is only measured by DEXA: keep the latest earlier scan's ratio.
			for i := len(dexaDays) - 1; i >= 0; i-- {
				if v, has := dexaDay[dexaDays[i]]["ag_ratio"]; has && dexaDays[i].Before(d) {
					est.Values["ag_ratio"] = Value{V: v, Origin: OriginHeld}
					break
				}
			}
		}
		if len(est.Values) > 0 {
			res.Days = append(res.Days, est)
		}
	}
	sort.Slice(res.Days, func(i, j int) bool { return res.Days[i].Date.After(res.Days[j].Date) })
	return res
}
