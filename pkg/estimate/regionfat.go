package estimate

import (
	"math"
	"sort"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// RegionShares is how much the android and the gynoid region of the DEXA scan weigh, as a fraction of the
// body weight (fat, lean and bone together). A region's fat percentage is its fat mass divided by this
// mass, so the share is what turns the percentage into kilograms. 0 means unknown.
type RegionShares struct {
	Android, Gynoid float64
}

// DefaultRegionShares is what a user with no scan that has both the percentage and the mass of a region
// gets. It is empty on purpose: no published source gives the weight of the android and gynoid regions as
// a share of body weight (the GE and Hologic regions are drawn differently, and the papers report fat
// ratios, not region mass), so nothing is estimated until the user enters one scan with the masses.
var DefaultRegionShares = RegionShares{}

// maxRegionShare drops a share that cannot be right (a region heavier than half the body).
const maxRegionShare = 0.5

// UserRegionShares is the median share of the scans that have both the percentage and the mass of a
// region, taken from the user's own scans, so it follows the scanner and the way the regions were drawn.
// A region with no such scan gets the share from def.
func UserRegionShares(scans []models.DexaScan, def RegionShares) RegionShares {
	var a, g []float64
	for i := range scans {
		d := &scans[i]
		if s, ok := regionShare(d.WeightKg, d.AndroidFatPct, d.AndroidFatMassKg); ok {
			a = append(a, s)
		}
		if s, ok := regionShare(d.WeightKg, d.GynoidFatPct, d.GynoidFatMassKg); ok {
			g = append(g, s)
		}
	}
	out := def
	if len(a) > 0 {
		out.Android = median(a)
	}
	if len(g) > 0 {
		out.Gynoid = median(g)
	}
	return out
}

// regionShare is region mass / body weight, where region mass = fat kg / (fat % / 100).
func regionShare(weight, pct, kg *float64) (float64, bool) {
	if weight == nil || pct == nil || kg == nil || *weight <= 0 || *pct <= 0 || *kg <= 0 {
		return 0, false
	}
	s := *kg / (*pct / 100) / *weight
	return s, s > 0 && s <= maxRegionShare
}

func median(v []float64) float64 {
	sort.Float64s(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}

// FillRegionFatMass works out the android and gynoid fat mass of every scan that has the percentage and
// the body weight but not the mass: weight × share × percentage. It marks the value as estimated, so a
// reader can tell it from one that came from the report. A scan that has the mass is left as it is. The
// scans are changed in place, and nothing is stored.
func FillRegionFatMass(scans []models.DexaScan, sh RegionShares) {
	for i := range scans {
		d := &scans[i]
		if v, ok := regionFatMass(d.WeightKg, d.AndroidFatPct, d.AndroidFatMassKg, sh.Android); ok {
			d.AndroidFatMassKg, d.AndroidFatMassEstimated = &v, true
		}
		if v, ok := regionFatMass(d.WeightKg, d.GynoidFatPct, d.GynoidFatMassKg, sh.Gynoid); ok {
			d.GynoidFatMassKg, d.GynoidFatMassEstimated = &v, true
		}
	}
}

func regionFatMass(weight, pct, kg *float64, share float64) (float64, bool) {
	if kg != nil || weight == nil || pct == nil || *weight <= 0 || share <= 0 {
		return 0, false
	}
	return math.Round(*weight*share**pct) / 100, true
}
