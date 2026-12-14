package models

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// The kinds of a Measurement. The body service sets the kind from the values, never the source.
const (
	KindScale         = "scale"
	KindBloodPressure = "blood_pressure"
	KindTemperature   = "temperature"
	KindOther         = "other"
)

// MethodDevice is the method of a measurement that a device (not a person) made and that is not a
// scale reading: a blood pressure monitor, a thermometer.
const MethodDevice = "device"

// MaxMeasurementRaw is the largest raw document a measurement may keep, in bytes.
const MaxMeasurementRaw = 16 << 10

// Measurement is one measure group from a source such as Withings: every value of one moment, in
// real units under stable keys (Values), plus the group as the source sent it (Raw). Scale readings
// are derived from the same groups; a measurement keeps everything else (pulse wave velocity, blood
// pressure, temperature, ECG intervals, ...). Source and ExternalID make imports idempotent.
type Measurement struct {
	ID         int64              `json:"id"`
	UserID     int64              `json:"user_id"`
	MeasuredAt time.Time          `json:"measured_at"`
	Source     string             `json:"source"`
	Method     string             `json:"method"`
	Kind       string             `json:"kind"`
	ExternalID string             `json:"external_id"`
	Values     map[string]float64 `json:"values"`
	Raw        json.RawMessage    `json:"raw,omitempty"`
	CreatedAt  time.Time          `json:"created_at"`
}

// MeasureType is one Withings getmeas type with a name: its code, the key its values are kept under,
// the unit and the range a plausible value lies in. Segmental types (173-175) get the position of the
// body segment appended to the key. Every type Withings returns is kept; one without a name here is
// kept under UnknownTypeKey.
type MeasureType struct {
	Code      int
	Key       string
	Unit      string
	Min, Max  float64
	Segmental bool
}

// measureTypes lists the types with a name: every code the Withings API reference documents for
// getmeas. All of them are single values; waveforms such as ECG recordings come from other calls,
// which are not made.
var measureTypes = []MeasureType{
	{1, "weight_kg", "kg", 0.1, 1000, false},
	{4, "height_m", "m", 0, 3, false},
	{5, "fat_free_mass_kg", "kg", 0, 1000, false},
	{6, "fat_ratio_pct", "%", 0, 100, false},
	{8, "fat_mass_kg", "kg", 0, 1000, false},
	{9, "diastolic_bp_mmhg", "mmHg", 0, 400, false},
	{10, "systolic_bp_mmhg", "mmHg", 0, 400, false},
	{11, "heart_pulse_bpm", "bpm", 0, 400, false},
	{12, "temperature_c", "°C", -50, 100, false},
	{54, "spo2_pct", "%", 0, 100, false},
	{71, "body_temperature_c", "°C", -50, 100, false},
	{73, "skin_temperature_c", "°C", -50, 100, false},
	{76, "muscle_mass_kg", "kg", 0, 1000, false},
	{77, "hydration_kg", "kg", 0, 1000, false},
	{88, "bone_mass_kg", "kg", 0, 100, false},
	{91, "pulse_wave_velocity_m_s", "m/s", 0, 100, false},
	{123, "vo2_max_ml_min_kg", "ml/min/kg", 0, 200, false},
	{130, "afib_result", "", -1e9, 1e9, false},
	{135, "qrs_interval", "", -1e9, 1e9, false},
	{136, "pr_interval", "", -1e9, 1e9, false},
	{137, "qt_interval", "", -1e9, 1e9, false},
	{138, "qtc_interval", "", -1e9, 1e9, false},
	{139, "afib_ppg_result", "", -1e9, 1e9, false},
	{147, "urine_ph", "", 0, 14, false},
	{148, "urine_specific_gravity", "", 0, 10, false},
	{151, "urine_nitrites_umol_l", "µmol/L", 0, 1e6, false},
	{155, "vascular_age", "", 0, 200, false},
	{167, "nerve_health_score_feet", "", -1e9, 1e9, false},
	{168, "extracellular_water_kg", "kg", 0, 1000, false},
	{169, "intracellular_water_kg", "kg", 0, 1000, false},
	{170, "visceral_fat_index", "", 0, 1000, false},
	{173, "fat_free_mass_segment", "kg", 0, 1000, true},
	{174, "fat_mass_segment", "kg", 0, 1000, true},
	{175, "muscle_mass_segment", "kg", 0, 1000, true},
	{182, "blood_glucose_mg_dl", "mg/dL", 0, 1e4, false},
	{196, "nerve_response_score", "", -1e9, 1e9, false},
	{204, "urine_ketones_mmol_l", "mmol/L", 0, 1e6, false},
	{205, "urine_vitamin_c_mmol_l", "mmol/L", 0, 1e6, false},
	{226, "basal_metabolic_rate", "", 0, 1e6, false},
	{227, "metabolic_age", "", 0, 200, false},
	{229, "electrochemical_skin_conductance", "", -1e9, 1e9, false},
	{248, "urine_calcium_mmol_l", "mmol/L", 0, 1e6, false},
	{249, "urine_creatinine_mmol_l", "mmol/L", 0, 1e6, false},
	{251, "urine_calcium_creatinine_ratio", "", 0, 1e6, false},
	{302, "spo2_meter_pct", "%", 0, 100, false},
	{303, "heart_pulse_meter_bpm", "bpm", 0, 400, false},
}

// UnknownTypeKey is the key of a type without a name in measureTypes, so that a type Withings adds
// later is kept too: "withings_type_<code>", with "_p<n>" for a value that has a body position.
// Its value is kept as Withings sent it, without a unit or a range check beyond a sane bound.
func UnknownTypeKey(code int, position *int) string {
	key := unknownTypePrefix + strconv.Itoa(code)
	if position != nil {
		key += "_p" + strconv.Itoa(*position)
	}
	return key
}

const (
	unknownTypePrefix = "withings_type_"
	unknownTypeBound  = 1e12
)

var (
	typeByCode = map[int]MeasureType{}
	typeByKey  = map[string]MeasureType{}
)

func init() {
	for _, t := range measureTypes {
		typeByCode[t.Code] = t
		typeByKey[t.Key] = t
	}
}

// MeasureTypeByCode finds a fetched type by its Withings code.
func MeasureTypeByCode(code int) (MeasureType, bool) {
	t, ok := typeByCode[code]
	return t, ok
}

// MeasureKey is the key a value of the type is kept under. position is the body segment of a
// segmental type and ignored for the others. A code without a name gets UnknownTypeKey. A negative
// code is no type and reports false.
func MeasureKey(code int, position *int) (string, bool) {
	t, ok := typeByCode[code]
	switch {
	case code < 0:
		return "", false
	case !ok:
		return UnknownTypeKey(code, position), true
	case t.Segmental && position != nil:
		return t.Key + "_p" + strconv.Itoa(*position), true
	}
	return t.Key, true
}

// MeasureRange is the allowed range of a key, with the segment suffix of a segmental key accepted.
func MeasureRange(key string) (lo, hi float64, ok bool) {
	if t, found := typeByKey[key]; found {
		return t.Min, t.Max, true
	}
	if code, ok := strings.CutPrefix(key, unknownTypePrefix); ok {
		if i := strings.Index(code, "_p"); i > 0 {
			if !digits(code[i+2:]) {
				return 0, 0, false
			}
			code = code[:i]
		}
		if digits(code) {
			return -unknownTypeBound, unknownTypeBound, true
		}
		return 0, 0, false
	}
	if i := strings.LastIndex(key, "_p"); i > 0 {
		pos := key[i+2:]
		if n, err := strconv.Atoi(pos); err == nil && n >= 0 && strconv.Itoa(n) == pos {
			if t, found := typeByKey[key[:i]]; found && t.Segmental {
				return t.Min, t.Max, true
			}
		}
	}
	return 0, 0, false
}

// MeasureUnit is the unit of the values kept under key ("" when it has none or the key is not
// known). The segment suffix of a segmental key is accepted, as in MeasureRange.
func MeasureUnit(key string) string {
	if t, ok := typeByKey[key]; ok {
		return t.Unit
	}
	if i := strings.LastIndex(key, "_p"); i > 0 {
		if _, _, ok := MeasureRange(key); ok {
			return typeByKey[key[:i]].Unit
		}
	}
	return ""
}

// ValidMeasureValue reports whether v is a finite number inside the range of key.
func ValidMeasureValue(key string, v float64) bool {
	lo, hi, ok := MeasureRange(key)
	return ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= lo && v <= hi
}

// scaleKeys are the body composition values that make a measurement a scale one.
var scaleKeys = []string{"weight_kg", "fat_free_mass_kg", "fat_ratio_pct", "fat_mass_kg", "muscle_mass_kg", "hydration_kg", "bone_mass_kg", "visceral_fat_index"}

// MeasurementKind decides the kind of a measurement from its values: blood pressure first, then
// temperature, then a scale (any body composition value), and everything else is "other".
func MeasurementKind(values map[string]float64) string {
	has := func(keys ...string) bool {
		for _, k := range keys {
			if _, ok := values[k]; ok {
				return true
			}
		}
		return false
	}
	switch {
	case has("systolic_bp_mmhg", "diastolic_bp_mmhg"):
		return KindBloodPressure
	case has("temperature_c", "body_temperature_c", "skin_temperature_c"):
		return KindTemperature
	case has(scaleKeys...):
		return KindScale
	}
	return KindOther
}

// digits reports whether s is a number without a sign, leading zeros or anything else.
func digits(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0 && strconv.Itoa(n) == s
}
