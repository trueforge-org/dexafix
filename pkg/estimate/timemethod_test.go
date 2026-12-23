package estimate

// The time method: the baseline the backtests compare the Kalman smoother with. It is the production
// estimate of before the smoother became the only method, copied here so the comparison stays; no
// production code can switch back to it.

import (
	"sort"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// point is the calibration factor found at a scan.
type point struct {
	date  time.Time
	value float64
}

// weight is the blend weight for the later calibration at fraction t (0..1) of the gap.
func weight(t float64) float64 { return t * t * (3 - 2*t) }

// computeTimeMethod is the estimate as it was before the Kalman smoother became the only method:
// the fat-free mass is multiplied by the factor of its scan (blended with a smoothstep between two
// scans) before the 7-day average. It is kept in the tests as the baseline of the backtests.
func computeTimeMethod(scans []models.DexaScan, readings []models.ScaleReading, o Options) Result {
	rk := newRanker(o)
	if !o.KeepOutliers {
		readings = dropOutliers(readings)
	}
	if !o.noCovariates {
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
		if f.Key == ffmKey {
			byDay = make(map[time.Time]map[group]float64, len(raw))
			for d, byGroup := range raw {
				byDay[d] = make(map[group]float64, len(byGroup))
				for g, v := range byGroup {
					byDay[d][g] = v * factorAt(g, d)
				}
			}
		}
		all[f.Key] = buildSeries(byDay, rk, today, true)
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
	res := Result{Calibrations: cals}
	for d := range days {
		est := DayEstimate{Date: d, Values: map[string]Value{}}
		for _, f := range Fields {
			if v, ok := dexaDay[d][f.Key]; ok {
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
				if f.Key == ffmKey { // the series holds the corrected reading; show what the scale said
					raw = byField[f.Key][d][sd.grp]
				}
				v.Raw = &raw
			}
			v.Corrected = f.Key == ffmKey && calibrated(sd)
			est.Values[f.Key] = v
		}
		if len(boneDays) == 0 {
			boneFormulaSD(est.Values)
		}
		deriveFromFFM(est.Values)
		deriveLeanMass(est.Values)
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
