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
	if !models.ValidPhase(r.Phase) {
		return errors.New("phase must be empty, fasting, psmf or steroid_bulk")
	}
	if err := checkDevice(r.Device); err != nil {
		return err
	}
	if r.Meta != nil {
		if err := checkValueMeta("meta", *r.Meta); err != nil {
			return err
		}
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
	if err := checkMeasurementMeta(m); err != nil {
		return err
	}
	if len(m.Raw) > models.MaxMeasurementRaw {
		return fmt.Errorf("raw is limited to %d bytes", models.MaxMeasurementRaw)
	}
	if len(m.Raw) > 0 && !json.Valid(m.Raw) {
		return errors.New("raw must be valid JSON")
	}
	return nil
}

// Limits of the metadata a source sends with a value: text is short and numbers are of the size the
// source's own fields have. Nothing here is used to decide anything but what is shown.
const (
	maxDeviceText  = 128
	maxTimezone    = 64
	maxMetaNumber  = 1 << 32
	maxAlgoSetting = 256
)

func checkDevice(d *models.DeviceRef) error {
	switch {
	case d == nil:
		return nil
	case len(d.ID) > maxDeviceText || len(d.Model) > maxDeviceText:
		return fmt.Errorf("a device id and model are limited to %d characters", maxDeviceText)
	case d.ModelID != nil && (*d.ModelID < 0 || *d.ModelID > maxMetaNumber):
		return errors.New("model_id is out of range")
	}
	return nil
}

func checkValueMeta(what string, v models.ValueMeta) error {
	for name, n := range map[string]*int{"fm": v.FM, "position": v.Position, "app_platform": v.AppPlatform, "app_version": v.AppVersion} {
		if n != nil && (*n < 0 || *n > maxMetaNumber) {
			return fmt.Errorf("%s %s is out of range", what, name)
		}
	}
	if v.Algo != nil && (*v.Algo < 0 || *v.Algo > maxMetaNumber) {
		return fmt.Errorf("%s algo is out of range", what)
	}
	if len(v.AlgoParams) > maxAlgoSetting || (len(v.AlgoParams) > 0 && !json.Valid(v.AlgoParams)) {
		return fmt.Errorf("%s algo_params must be JSON of at most %d bytes", what, maxAlgoSetting)
	}
	return nil
}

// checkMeasurementMeta checks the metadata of a measurement: it describes values the measurement has.
func checkMeasurementMeta(m *models.Measurement) error {
	if len(m.Timezone) > maxTimezone {
		return fmt.Errorf("timezone is limited to %d characters", maxTimezone)
	}
	if m.Attrib < 0 || m.Attrib > 1000 {
		return errors.New("attrib is out of range")
	}
	if err := checkDevice(m.Device); err != nil {
		return err
	}
	for key, v := range m.Meta {
		if _, ok := m.Values[key]; !ok {
			return fmt.Errorf("meta for %q, which has no value", key)
		}
		if err := checkValueMeta("meta "+key, v); err != nil {
			return err
		}
	}
	return nil
}
