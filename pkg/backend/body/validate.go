package bodybackend

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The body service checks every value again: it does not trust the main backend to have done it.
// The messages are the ones the main backend gives for the same mistakes.

// valueRange is one allowed range for a numeric API field.
type valueRange struct {
	name   string
	v      *float64
	lo, hi float64
}

// checkRanges rejects values outside what a body measurement can be. Absent (nil) values pass.
func checkRanges(notes string, rs ...valueRange) error {
	for _, r := range rs {
		if r.v == nil {
			continue
		}
		if math.IsNaN(*r.v) || math.IsInf(*r.v, 0) || *r.v < r.lo || *r.v > r.hi {
			return fmt.Errorf("%s must be between %g and %g", r.name, r.lo, r.hi)
		}
	}
	if len(notes) > 500 {
		return errors.New("notes are limited to 500 characters")
	}
	return nil
}

// earliestMeasurement and measurementAhead bound when a reading or a scan may have been taken: a
// date in year 1 or 9999 makes the estimates allocate a series of every day in between.
var earliestMeasurement = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

const measurementAhead = 24 * time.Hour

// checkMeasuredAt refuses a time that cannot be real: before 1900 or after tomorrow.
func checkMeasuredAt(t time.Time) error {
	if t.Before(earliestMeasurement) || t.After(time.Now().Add(measurementAhead)) {
		return fmt.Errorf("measured_at must be between %s and tomorrow", earliestMeasurement.Format("2006-01-02"))
	}
	return nil
}

func validScaleReading(r *models.ScaleReading) error {
	if err := checkMeasuredAt(r.MeasuredAt); err != nil {
		return err
	}
	return checkRanges(r.Notes,
		valueRange{"weight_kg", r.WeightKg, 0.1, 1000},
		valueRange{"fat_ratio_pct", r.FatRatioPct, 0, 100},
		valueRange{"fat_mass_kg", r.FatMassKg, 0, 1000},
		valueRange{"fat_free_mass_kg", r.FatFreeMassKg, 0, 1000},
		valueRange{"muscle_mass_kg", r.MuscleMassKg, 0, 1000},
		valueRange{"hydration_kg", r.HydrationKg, 0, 1000},
		valueRange{"bone_mass_kg", r.BoneMassKg, 0, 100},
		valueRange{"visceral_fat_index", r.VisceralFatIndex, 0, 1000},
	)
}

func validDexaScan(s *models.DexaScan) error {
	if err := checkMeasuredAt(s.MeasuredAt); err != nil {
		return err
	}
	return checkRanges(s.Notes,
		valueRange{"weight_kg", s.WeightKg, 0.1, 1000},
		valueRange{"fat_ratio_pct", s.FatRatioPct, 0, 100},
		valueRange{"fat_mass_kg", s.FatMassKg, 0, 1000},
		valueRange{"fat_free_mass_kg", s.FatFreeMassKg, 0, 1000},
		valueRange{"lean_mass_kg", s.LeanMassKg, 0, 1000},
		valueRange{"bone_mass_kg", s.BoneMassKg, 0, 100},
		valueRange{"visceral_fat_mass_kg", s.VisceralFatMassKg, 0, 100},
		valueRange{"bmd_g_cm2", s.BMDGCm2, 0, 10},
		valueRange{"t_score", s.TScore, -20, 20},
		valueRange{"z_score", s.ZScore, -20, 20},
		valueRange{"android_fat_pct", s.AndroidFatPct, 0, 100},
		valueRange{"gynoid_fat_pct", s.GynoidFatPct, 0, 100},
	)
}

// maxMeasurementValues is the most values one measurement may hold: the catalogue has fewer types,
// but segmental ones come once per body segment.
const maxMeasurementValues = 100

// validMeasurement checks a measurement a source sent: a known method, keys that are in the
// catalogue, values inside their ranges and a raw document that is JSON and not too large.
func validMeasurement(m *models.Measurement) error {
	if err := checkMeasuredAt(m.MeasuredAt); err != nil {
		return err
	}
	switch m.Method {
	case models.MethodScale, models.MethodManualEntry, models.MethodDevice:
	default:
		return fmt.Errorf("unknown method %q", m.Method)
	}
	if len(m.Values) > maxMeasurementValues {
		return fmt.Errorf("a measurement holds at most %d values", maxMeasurementValues)
	}
	for key, v := range m.Values {
		lo, hi, ok := models.MeasureRange(key)
		if !ok {
			return fmt.Errorf("unknown value %q", key)
		}
		if !models.ValidMeasureValue(key, v) {
			return fmt.Errorf("%s must be between %g and %g", key, lo, hi)
		}
	}
	if len(m.Raw) > models.MaxMeasurementRaw {
		return fmt.Errorf("raw is limited to %d bytes", models.MaxMeasurementRaw)
	}
	if len(m.Raw) > 0 && !json.Valid(m.Raw) {
		return errors.New("raw must be valid JSON")
	}
	return nil
}
