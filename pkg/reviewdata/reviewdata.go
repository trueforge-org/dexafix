// Package reviewdata makes up a year of health data for a "review user", the account whose password is
// given to the reviewers of an app store. It is pure: the same time and time zone give the same data,
// and the random numbers have a fixed seed. Nothing in it is a person's.
package reviewdata

import (
	"math"
	"math/rand/v2"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// What the made-up person is, filled in where the account says nothing.
const (
	HeightCm = 178.0
	Sex      = models.SexMale
)

// BirthDate is the made-up birth date (midnight UTC).
func BirthDate() time.Time { return time.Date(1988, time.April, 14, 0, 0, 0, 0, time.UTC) }

const (
	// Days is how many days the data covers, today included.
	Days = 365

	startWeight, endWeight = 93.0, 84.0 // kg, a slow loss
	startFFM, endFFM       = 66.0, 64.8 // kg of fat-free mass, what the scans measure
	scaleBias              = 3.2        // body fat percentage points the scale reads too high
	boneKg                 = 3.2
)

// scanAges are the days before today on which a DEXA scan was made.
var scanAges = []int{345, 240, 130, 18}

// Data is what is written for a review user. The readings and measurements carry the source
// models.SourceReview, the scans the facility models.ReviewScanFacility.
type Data struct {
	Readings     []models.ScaleReading
	Scans        []models.DexaScan
	Measurements []models.Measurement
}

// Generate makes the data up to now, with days as they are in loc (nil: UTC). Nothing lies after now.
func Generate(now time.Time, loc *time.Location) Data {
	if loc == nil {
		loc = time.UTC
	}
	// The same numbers on every call: a refresh only moves them to later dates.
	rng := rand.New(rand.NewPCG(20260101, 7))
	noise := func(sd float64) float64 { return rng.NormFloat64() * sd }
	y, m, d := now.In(loc).Date()
	// at is the time of day on the day age days before today.
	at := func(age, hour, minute int) time.Time { return time.Date(y, m, d-age, hour, minute, 0, 0, loc) }

	var out Data
	for age := Days - 1; age >= 0; age-- {
		// Every number is drawn whether the day is kept or not, so that the others do not move.
		minute, missed := rng.IntN(45), rng.Float64() < 0.12
		weightNoise, fatNoise := noise(0.35), noise(0.6)
		systolic, diastolic, pulse := math.Round(121+noise(4)), math.Round(78+noise(3)), math.Round(61+noise(3))
		when := at(age, 7, minute)
		if when.After(now) {
			continue
		}
		done := float64(Days-1-age) / float64(Days-1)
		// Yesterday is always there, so that the newest estimate is never old.
		if !missed || age <= 1 {
			weight := round(startWeight+(endWeight-startWeight)*done+weightNoise, 2)
			ffm := startFFM + (endFFM-startFFM)*done
			fatPct := round(100*(1-ffm/weight)+scaleBias+fatNoise, 1)
			fat := round(weight*fatPct/100, 2)
			lean := round(weight-fat, 2)
			external := "review-" + when.Format(time.DateOnly)
			out.Readings = append(out.Readings, models.ScaleReading{
				MeasuredAt: when.UTC(), Source: models.SourceReview, Method: models.MethodScale, ExternalID: &external,
				WeightKg: &weight, FatRatioPct: &fatPct, FatMassKg: &fat, FatFreeMassKg: &lean,
				MuscleMassKg: num(lean - boneKg), BoneMassKg: num(boneKg), HydrationKg: num(lean * 0.73),
				VisceralFatIndex: num(9 - 3*done),
			})
		}
		if age%7 == 3 {
			out.Measurements = append(out.Measurements, models.Measurement{
				MeasuredAt: when.UTC(), Source: models.SourceReview, Method: models.MethodDevice,
				ExternalID: "review-bp-" + when.Format(time.DateOnly),
				Values: map[string]float64{
					"systolic_bp_mmhg": systolic, "diastolic_bp_mmhg": diastolic, "heart_pulse_bpm": pulse,
				},
			})
		}
	}
	for _, age := range scanAges {
		done := float64(Days-1-age) / float64(Days-1)
		weight := round(startWeight+(endWeight-startWeight)*done, 1)
		ffm := round(startFFM+(endFFM-startFFM)*done+noise(0.2), 1)
		fat := round(weight-ffm, 1)
		taken := at(age, 9, 0).UTC()
		ly, lm, ld := at(age, 9, 0).Date()
		out.Scans = append(out.Scans, models.DexaScan{
			MeasuredAt: time.Date(ly, lm, ld, 0, 0, 0, 0, time.UTC), TakenAt: &taken, Facility: models.ReviewScanFacility,
			Notes:    "Made-up data for an app review.",
			WeightKg: &weight, FatRatioPct: num(100 * fat / weight), FatMassKg: &fat, FatFreeMassKg: &ffm,
			LeanMassKg: num(ffm - boneKg), BoneMassKg: num(boneKg),
		})
	}
	return out
}

func round(v float64, decimals int) float64 {
	f := math.Pow(10, float64(decimals))
	return math.Round(v*f) / f
}

// num is a pointer to v rounded to a tenth.
func num(v float64) *float64 {
	v = round(v, 1)
	return &v
}
