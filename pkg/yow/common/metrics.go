package yowcommon

import (
	"fmt"
	"strconv"
)

// MeasureType is one Withings measure type as a YOW scale sends it. Key is the key our body service
// keeps its values under (pkg/models); YOWKey is the key of YOW's own METRICS table, empty for a
// type YOW does not name.
type MeasureType struct {
	Code   int
	Key    string
	YOWKey string
	// ZeroMeansNone: a value of 0 means "no value" (the WBS04 sends vascular age 0 without a birth date).
	ZeroMeansNone bool
}

var measureTypes = []MeasureType{
	{1, "weight_kg", "weight_kg", false},
	{5, "fat_free_mass_kg", "fat_free_mass_kg", false},
	{6, "fat_ratio_pct", "fat_ratio_pct", false},
	{8, "fat_mass_kg", "fat_mass_kg", false},
	{11, "heart_pulse_bpm", "heart_rate_bpm", false},
	{76, "muscle_mass_kg", "muscle_mass_kg", false},
	{77, "hydration_kg", "water_mass_kg", false},
	{88, "bone_mass_kg", "bone_mass_kg", false},
	{91, "pulse_wave_velocity_m_s", "pulse_wave_velocity_mps", false},
	{155, "vascular_age", "vascular_age_years", true},
	{170, "visceral_fat_index", "visceral_fat_index", false},
	{226, "basal_metabolic_rate", "basal_metabolic_rate_kcal", false},
	{227, "metabolic_age", "metabolic_age_years", false},
	// A WBS13 on YOW firmware also sends the impedance (types 177, 178, 189), the phase
	// (201 to 203) and a status word (207). YOW does not name them.
	{177, "impedance_50k_ohm", "", false},
	{178, "impedance_250k_ohm", "", false},
	{189, "impedance_6k_ohm", "", false},
	{201, "phase_6k_mrad", "", false},
	{202, "phase_50k_mrad", "", false},
	{203, "phase_250k_mrad", "", false},
	{207, "bodycomp_status", "", false},
}

// MeasureTypes returns the table of the types a YOW scale is known to send, in code order of
// YOW's METRICS first and the impedance types after them.
//
// yow:mirror server/ts/metrics.ts#METRICS
func MeasureTypes() []MeasureType { return append([]MeasureType(nil), measureTypes...) }

// MeasureTypeByCode finds a type by its code.
func MeasureTypeByCode(code int) (MeasureType, bool) {
	for _, t := range measureTypes {
		if t.Code == code {
			return t, true
		}
	}
	return MeasureType{}, false
}

// maxSafe is the largest integer a JavaScript number holds exactly.
const maxSafe = 1<<53 - 1

// MetricValue is value x 10^unit as a decimal: the number is parsed from the text "<value>e<unit>",
// so no binary rounding creeps in. It fails for a value beyond 2^53 or a unit beyond +-12.
//
// yow:mirror server/ts/metrics.ts#metricValue
func MetricValue(value int64, unit int) (float64, error) {
	if value > maxSafe || value < -maxSafe || unit < -12 || unit > 12 {
		return 0, fmt.Errorf("invalid stored measurement")
	}
	f, _ := strconv.ParseFloat(strconv.FormatInt(value, 10)+"e"+strconv.Itoa(unit), 64) // cannot fail for a checked range
	return f, nil
}

// HasValue reports whether a measure carries a value: type 155 with value 0 means none.
//
// yow:mirror server/ts/metrics.ts#hasValue
func HasValue(code int, value int64) bool {
	t, ok := MeasureTypeByCode(code)
	return !(ok && t.ZeroMeansNone && value == 0)
}
