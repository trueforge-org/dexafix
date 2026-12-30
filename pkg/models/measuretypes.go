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
	// Meta is what the source says about each value (by the same keys as Values), Device the device
	// that measured, Timezone the time zone the source recorded and Attrib its attribution code.
	// They are read from the group the source sent, which Raw keeps as it was.
	Meta      map[string]ValueMeta `json:"meta,omitempty"`
	Device    *DeviceRef           `json:"device,omitempty"`
	Timezone  string               `json:"timezone,omitempty"`
	Attrib    int                  `json:"attrib,omitempty"`
	Raw       json.RawMessage      `json:"raw,omitempty"`
	CreatedAt time.Time            `json:"created_at"`
}

// MeasureType is one Withings getmeas type with a name: its code, the key its values are kept under,
// a label for people, the unit and the range a plausible value lies in. Segmental types (173-175)
// are kept per body segment: under a key that names the segment when Withings' position has a name
// (fat_mass_trunk_kg), else with the position appended to Key (fat_mass_segment_p7). Every type
// Withings returns is kept; one without a name here is kept under UnknownTypeKey.
type MeasureType struct {
	Code      int
	Key       string
	Label     string
	Unit      string
	Min, Max  float64
	Segmental bool
}

// measureTypes lists the types with a name: every code the Withings API reference documents for
// getmeas, the ones a Body Scan sends that it leaves out (158, 159) and the ones a WBS13 on YOW firmware sends
// (the impedances 177, 178 and 189, the phases 201 to 203 and the status 207). All of them are single
// values; waveforms such as ECG recordings come from other calls, which are not made.
var measureTypes = []MeasureType{
	{1, "weight_kg", "Weight", "kg", 0.1, 1000, false},
	{4, "height_m", "Height", "m", 0, 3, false},
	{5, "fat_free_mass_kg", "Fat-free mass", "kg", 0, 1000, false},
	{6, "fat_ratio_pct", "Fat ratio", "%", 0, 100, false},
	{8, "fat_mass_kg", "Fat mass", "kg", 0, 1000, false},
	{9, "diastolic_bp_mmhg", "Diastolic blood pressure", "mmHg", 0, 400, false},
	{10, "systolic_bp_mmhg", "Systolic blood pressure", "mmHg", 0, 400, false},
	{11, "heart_pulse_bpm", "Heart pulse", "bpm", 0, 400, false},
	{12, "temperature_c", "Temperature", "°C", -50, 100, false},
	{54, "spo2_pct", "Blood oxygen (SpO2)", "%", 0, 100, false},
	{71, "body_temperature_c", "Body temperature", "°C", -50, 100, false},
	{73, "skin_temperature_c", "Skin temperature", "°C", -50, 100, false},
	{76, "muscle_mass_kg", "Muscle mass", "kg", 0, 1000, false},
	{77, "hydration_kg", "Total body water (hydration)", "kg", 0, 1000, false},
	{88, "bone_mass_kg", "Bone mass", "kg", 0, 100, false},
	{91, "pulse_wave_velocity_m_s", "Pulse wave velocity", "m/s", 0, 100, false},
	{123, "vo2_max_ml_min_kg", "VO2 max", "ml/min/kg", 0, 200, false},
	{130, "afib_result", "Atrial fibrillation result (a code)", "", -1e9, 1e9, false},
	{135, "qrs_interval", "QRS interval", "", -1e9, 1e9, false},
	{136, "pr_interval", "PR interval", "", -1e9, 1e9, false},
	{137, "qt_interval", "QT interval", "", -1e9, 1e9, false},
	{138, "qtc_interval", "Corrected QT interval", "", -1e9, 1e9, false},
	{139, "afib_ppg_result", "Atrial fibrillation result from PPG (a code)", "", -1e9, 1e9, false},
	{147, "urine_ph", "Urine pH", "", 0, 14, false},
	{148, "urine_specific_gravity", "Urine specific gravity", "", 0, 10, false},
	{151, "urine_nitrites_umol_l", "Urine nitrites", "µmol/L", 0, 1e6, false},
	{155, "vascular_age", "Vascular age", "", 0, 200, false},
	{156, "pulse_wave_velocity_status", "Pulse wave velocity status (a code)", "", -1e9, 1e9, false},
	{157, "vascular_age_status", "Vascular age status (a code)", "", -1e9, 1e9, false},
	{158, "nerve_health_score_left_foot", "Nerve health score, left foot", "", -1e9, 1e9, false},
	{159, "nerve_health_score_right_foot", "Nerve health score, right foot", "", -1e9, 1e9, false},
	{167, "nerve_health_score_feet", "Nerve health score, feet", "", -1e9, 1e9, false},
	{168, "extracellular_water_kg", "Extracellular water", "kg", 0, 1000, false},
	{169, "intracellular_water_kg", "Intracellular water", "kg", 0, 1000, false},
	{170, "visceral_fat_index", "Visceral fat index", "", 0, 1000, false},
	{173, "fat_free_mass_segment", "Fat-free mass", "kg", 0, 1000, true},
	{174, "fat_mass_segment", "Fat mass", "kg", 0, 1000, true},
	{175, "muscle_mass_segment", "Muscle mass", "kg", 0, 1000, true},
	{176, "impedance_type176_ohm", "Impedance (Withings type 176)", "Ω", 0, 1e5, false},
	{177, "impedance_50k_ohm", "Impedance at 50 kHz", "Ω", 0, 1e5, false},
	{178, "impedance_250k_ohm", "Impedance at 250 kHz", "Ω", 0, 1e5, false},
	{182, "blood_glucose_mg_dl", "Blood glucose", "mg/dL", 0, 1e4, false},
	{189, "impedance_6k_ohm", "Impedance at 6.25 kHz", "Ω", 0, 1e5, false},
	{196, "nerve_response_score", "Nerve response score", "", -1e9, 1e9, false},
	{197, "nerve_response_score_left_foot", "Nerve response score, left foot", "", -1e9, 1e9, false},
	{198, "nerve_response_score_right_foot", "Nerve response score, right foot", "", -1e9, 1e9, false},
	{200, "phase_type200_mrad", "Phase (Withings type 200)", "mrad", -1e4, 1e4, false},
	{201, "phase_6k_mrad", "Phase at 6.25 kHz", "mrad", -1e4, 1e4, false},
	{202, "phase_50k_mrad", "Phase at 50 kHz", "mrad", -1e4, 1e4, false},
	{203, "phase_250k_mrad", "Phase at 250 kHz", "mrad", -1e4, 1e4, false},
	{204, "urine_ketones_mmol_l", "Urine ketones", "mmol/L", 0, 1e6, false},
	{205, "urine_vitamin_c_mmol_l", "Urine vitamin C", "mmol/L", 0, 1e6, false},
	{207, "bodycomp_status", "Body composition status flags (a code)", "", 0, 1e9, false},
	{226, "basal_metabolic_rate", "Basal metabolic rate", "", 0, 1e6, false},
	{227, "metabolic_age", "Metabolic age", "", 0, 200, false},
	{229, "electrochemical_skin_conductance", "Electrochemical skin conductance", "", -1e9, 1e9, false},
	{248, "urine_calcium_mmol_l", "Urine calcium", "mmol/L", 0, 1e6, false},
	{249, "urine_creatinine_mmol_l", "Urine creatinine", "mmol/L", 0, 1e6, false},
	{251, "urine_calcium_creatinine_ratio", "Urine calcium to creatinine ratio", "", 0, 1e6, false},
	{302, "spo2_meter_pct", "Blood oxygen (SpO2, pulse oximeter)", "%", 0, 100, false},
	{303, "heart_pulse_meter_bpm", "Heart pulse (pulse oximeter)", "bpm", 0, 400, false},
}

// derivedTypes are the keys of values that do not come from getmeas but from other Withings calls
// (the ECG list, the daily activity summary and the sleep summary), so they have no getmeas code
// (Code is 0, and they are not in typeByCode). They are named and range-checked like the others.
var derivedTypes = []MeasureType{
	{0, "ecg_afib_class", "ECG classification (a code)", "", 0, 10, false},
	{0, "ecg_heart_rate_bpm", "Heart rate during an ECG", "bpm", 0, 400, false},
	{0, "activity_hr_average_bpm", "Heart rate, daily average", "bpm", 0, 400, false},
	{0, "activity_hr_min_bpm", "Heart rate, daily minimum", "bpm", 0, 400, false},
	{0, "activity_hr_max_bpm", "Heart rate, daily maximum", "bpm", 0, 400, false},
	{0, "activity_hr_zone_0_s", "Time in heart rate zone 0 (light)", "s", 0, 86400, false},
	{0, "activity_hr_zone_1_s", "Time in heart rate zone 1 (moderate)", "s", 0, 86400, false},
	{0, "activity_hr_zone_2_s", "Time in heart rate zone 2 (intense)", "s", 0, 86400, false},
	{0, "activity_hr_zone_3_s", "Time in heart rate zone 3 (maximal)", "s", 0, 86400, false},
	{0, "sleep_hr_average_bpm", "Heart rate in sleep, average", "bpm", 0, 400, false},
	{0, "sleep_hr_min_bpm", "Heart rate in sleep, minimum", "bpm", 0, 400, false},
	{0, "sleep_hr_max_bpm", "Heart rate in sleep, maximum", "bpm", 0, 400, false},
	{0, "sleep_rr_average", "Breathing rate in sleep, average", "br/min", 0, 200, false},
	{0, "sleep_rr_min", "Breathing rate in sleep, minimum", "br/min", 0, 200, false},
	{0, "sleep_rr_max", "Breathing rate in sleep, maximum", "br/min", 0, 200, false},
}

// SegmentPosition is a body position of Withings' "position" field, with the name it is kept under.
type SegmentPosition struct {
	Code  int
	Key   string
	Label string
}

// segmentPositions are the positions the Withings API reference names. Position 7 is not among them
// (Withings sends it on whole-body values, not on segments); a position without a name is kept under
// its number.
var segmentPositions = []SegmentPosition{
	{0, "right_wrist", "right wrist"},
	{1, "left_wrist", "left wrist"},
	{2, "right_arm", "right arm"},
	{3, "left_arm", "left arm"},
	{4, "right_foot", "right foot"},
	{5, "left_foot", "left foot"},
	{6, "between_legs", "between the legs"},
	{8, "left_side", "left side"},
	{9, "right_side", "right side"},
	{10, "left_leg", "left leg"},
	{11, "right_leg", "right leg"},
	{12, "trunk", "trunk"},
	{13, "left_hand", "left hand"},
	{14, "right_hand", "right hand"},
}

// PositionLabel is the name of a Withings body position ("left wrist"), or "position <n>" for one
// without a name.
func PositionLabel(code int) string {
	if p, ok := positionByCode[code]; ok {
		return p.Label
	}
	return "position " + strconv.Itoa(code)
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
	// segmentByKey and positionByCode serve the keys that name a body segment (fat_mass_trunk_kg).
	segmentByKey   = map[string]segmentKey{}
	positionByCode = map[int]SegmentPosition{}
)

// segmentKey is the type and the position behind a key that names a body segment.
type segmentKey struct {
	Type     MeasureType
	Position SegmentPosition
}

func init() {
	for _, p := range segmentPositions {
		positionByCode[p.Code] = p
	}
	for _, t := range measureTypes {
		typeByCode[t.Code] = t
		typeByKey[t.Key] = t
		if t.Segmental || impedanceTypes[t.Code] {
			for _, p := range segmentPositions {
				segmentByKey[segmentName(t, p)] = segmentKey{t, p}
			}
		}
	}
	for _, t := range derivedTypes {
		typeByKey[t.Key] = t
	}
}

// Withings' classification of an ECG (the afib field of a Heart v2 list entry, and the values of
// the afib_result and afib_ppg_result types).
var afibLabels = map[float64]string{0: "Negative", 1: "Positive", 2: "Inconclusive"}

// AfibLabel is the text of the value of an atrial fibrillation key (afib_result, afib_ppg_result,
// ecg_afib_class): "Negative", "Positive" or "Inconclusive". The value of any other key, and a code
// Withings has not documented, is returned as a number.
func AfibLabel(key string, v float64) string {
	if key == "afib_result" || key == "afib_ppg_result" || key == "ecg_afib_class" {
		if l, ok := afibLabels[v]; ok {
			return l
		}
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// impedanceTypes are the impedance and phase types. A Body Scan sends each of them once per body
// segment, a Body Smart once for the whole body.
var impedanceTypes = map[int]bool{176: true, 177: true, 178: true, 189: true, 200: true, 201: true, 202: true, 203: true}

// segmentName is the key of a segmental type at a named position: fat_mass_trunk_kg, or
// impedance_50k_left_arm_ohm for an impedance.
func segmentName(t MeasureType, p SegmentPosition) string {
	if impedanceTypes[t.Code] {
		i := strings.LastIndex(t.Key, "_")
		return t.Key[:i] + "_" + p.Key + t.Key[i:]
	}
	return strings.TrimSuffix(t.Key, "_segment") + "_" + p.Key + "_kg"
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
		if p, named := positionByCode[*position]; named {
			return segmentName(t, p), true
		}
		return t.Key + "_p" + strconv.Itoa(*position), true
	}
	return t.Key, true
}

// SegmentMeasureKey is MeasureKey for a device that sends impedance and phase per body segment:
// a named position is kept under its name, and an unnamed position under its number.
func SegmentMeasureKey(code int, position *int) (string, bool) {
	if impedanceTypes[code] && position != nil {
		if p, named := positionByCode[*position]; named {
			return segmentName(typeByCode[code], p), true
		}
		return typeByCode[code].Key + "_p" + strconv.Itoa(*position), true
	}
	return MeasureKey(code, position)
}

// positionSuffix splits "<base>_p<n>" into the base and n; n is a number without a sign or leading
// zeros, and the base is not empty.
func positionSuffix(key string) (base string, n int, ok bool) {
	i := strings.LastIndex(key, "_p")
	if i <= 0 || !digits(key[i+2:]) {
		return "", 0, false
	}
	n, _ = strconv.Atoi(key[i+2:])
	return key[:i], n, true
}

// MeasureRange is the allowed range of a key. A segmental key is accepted with a named position
// (fat_mass_trunk_kg) or, for a position without a name, with the number appended
// (fat_mass_segment_p7 or impedance_50k_ohm_p7).
func MeasureRange(key string) (lo, hi float64, ok bool) {
	if t, found := typeByKey[key]; found {
		return t.Min, t.Max, true
	}
	if s, found := segmentByKey[key]; found {
		return s.Type.Min, s.Type.Max, true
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
	if base, n, found := positionSuffix(key); found {
		if t, known := typeByKey[base]; known && (t.Segmental || impedanceTypes[t.Code]) {
			if _, named := positionByCode[n]; !named {
				return t.Min, t.Max, true
			}
		}
	}
	return 0, 0, false
}

// MeasureUnit is the unit of the values kept under key ("" when it has none or the key is not
// known). Segmental keys are accepted as in MeasureRange.
func MeasureUnit(key string) string {
	if t, ok := typeByKey[key]; ok {
		return t.Unit
	}
	if s, ok := segmentByKey[key]; ok {
		return s.Type.Unit
	}
	if base, _, ok := positionSuffix(key); ok {
		if _, _, valid := MeasureRange(key); valid {
			return typeByKey[base].Unit
		}
	}
	return ""
}

// MeasureLabel is the name of a key for people: "Fat mass · trunk", "Weight". A key without a name
// (a type Withings added later) is described by its code, and any other text is returned as it is.
func MeasureLabel(key string) string {
	if t, ok := typeByKey[key]; ok {
		if t.Segmental {
			return t.Label + " · segment"
		}
		return t.Label
	}
	if s, ok := segmentByKey[key]; ok {
		return s.Type.Label + " · " + s.Position.Label
	}
	if code, ok := strings.CutPrefix(key, unknownTypePrefix); ok {
		if _, _, valid := MeasureRange(key); valid {
			if i := strings.Index(code, "_p"); i > 0 {
				return "Withings type " + code[:i] + " · position " + code[i+2:]
			}
			return "Withings type " + code
		}
		return key
	}
	if base, n, ok := positionSuffix(key); ok {
		if _, _, valid := MeasureRange(key); valid {
			return typeByKey[base].Label + " · position " + strconv.Itoa(n)
		}
	}
	return key
}

// CanonicalMeasureKey is the current key of a value that an earlier version stored under another:
// a type that had no name then (withings_type_158) and a segment kept by its position number
// (fat_mass_segment_p12). It reports false when the key is current or not one of those.
func CanonicalMeasureKey(key string) (string, bool) {
	var code int
	var pos *int
	if rest, ok := strings.CutPrefix(key, unknownTypePrefix); ok {
		if i := strings.Index(rest, "_p"); i > 0 {
			if !digits(rest[i+2:]) {
				return "", false
			}
			n, _ := strconv.Atoi(rest[i+2:])
			pos, rest = &n, rest[:i]
		}
		if !digits(rest) {
			return "", false
		}
		code, _ = strconv.Atoi(rest)
		if _, known := typeByCode[code]; !known {
			return "", false
		}
	} else if base, n, ok := positionSuffix(key); ok {
		t, known := typeByKey[base]
		if !known || !t.Segmental {
			return "", false
		}
		code, pos = t.Code, &n
	} else {
		return "", false
	}
	now, _ := MeasureKey(code, pos)
	if now == key {
		return "", false
	}
	return now, true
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
