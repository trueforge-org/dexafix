package mainbackend

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

const dateLayout = "2006-01-02"

// calendarDate is the date t falls on in loc, as a UTC midnight (how scans are stored).
func calendarDate(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// checkScanTime makes the time a scan was taken agree with its date: the date taken_at has in the
// user's time zone must be the scan's date.
func checkScanTime(s *models.DexaScan, loc *time.Location) error {
	if s.TakenAt != nil && !calendarDate(*s.TakenAt, loc).Equal(s.MeasuredAt) {
		return errors.New("taken_at must fall on the day of measured_at in your time zone")
	}
	return nil
}

// valueRange is one allowed range for a numeric API field.
type valueRange struct {
	name   string
	v      *float64
	lo, hi float64
}

// rangeError is a value outside its range. The limits go along, for the pages to say them in the
// person's units.
type rangeError struct {
	name   string
	lo, hi float64
}

func (e *rangeError) Error() string {
	return fmt.Sprintf("%s must be between %g and %g", e.name, e.lo, e.hi)
}

// checkRanges rejects values outside what a body measurement can be. Absent (nil) values pass.
func checkRanges(notes string, rs ...valueRange) error {
	for _, r := range rs {
		if r.v == nil {
			continue
		}
		if math.IsNaN(*r.v) || math.IsInf(*r.v, 0) || *r.v < r.lo || *r.v > r.hi {
			return &rangeError{r.name, r.lo, r.hi}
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

// plausibleMeasurementTime reports whether t is from 1900 until a day from now.
func plausibleMeasurementTime(t, now time.Time) bool {
	return !t.Before(earliestMeasurement) && !t.After(now.Add(measurementAhead))
}

// sourceName is what the public API accepts as the source of a reading.
var sourceName = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// maxExternalIDLen is the longest external_id of a reading.
const maxExternalIDLen = 128

// validReadingOrigin checks the fields of a reading that only the public API lets a caller choose:
// when it was taken and where it came from.
func validReadingOrigin(r *models.ScaleReading) error {
	if r.MeasuredAt.IsZero() {
		return errors.New("measured_at is required")
	}
	if r.Source != "" {
		if !sourceName.MatchString(r.Source) {
			return errors.New("source must be 1 to 32 characters: a-z, 0-9, _ and -")
		}
	}
	if r.ExternalID != nil && len(*r.ExternalID) > maxExternalIDLen {
		return fmt.Errorf("external_id is limited to %d characters", maxExternalIDLen)
	}
	return nil
}

// checkMeasuredAt refuses a time that cannot be real: before 1900 or after tomorrow.
func checkMeasuredAt(t time.Time) error {
	if !plausibleMeasurementTime(t, time.Now()) {
		return fmt.Errorf("measured_at must be between %s and tomorrow", earliestMeasurement.Format(dateLayout))
	}
	return nil
}

func validScaleReading(r *models.ScaleReading) error {
	if err := checkMeasuredAt(r.MeasuredAt); err != nil {
		return err
	}
	if !models.ValidPhase(r.Phase) {
		return errors.New("phase must be empty, fasting, psmf or steroid_bulk")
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

// maxScanLabel is the longest facility or scanner name of a scan.
const maxScanLabel = 100

func validDexaScan(s *models.DexaScan) error {
	if err := checkMeasuredAt(s.MeasuredAt); err != nil {
		return err
	}
	if s.TakenAt != nil {
		if err := checkMeasuredAt(*s.TakenAt); err != nil {
			return errors.New("taken_at must be between 1900-01-01 and tomorrow")
		}
	}
	if !models.ValidPhase(s.Phase) {
		return errors.New("phase must be empty, fasting, psmf or steroid_bulk")
	}
	if len(s.Facility) > maxScanLabel || len(s.Scanner) > maxScanLabel {
		return fmt.Errorf("facility and scanner are limited to %d characters", maxScanLabel)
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
		valueRange{"android_fat_mass_kg", s.AndroidFatMassKg, 0, 50},
		valueRange{"gynoid_fat_mass_kg", s.GynoidFatMassKg, 0, 50},
	)
}
