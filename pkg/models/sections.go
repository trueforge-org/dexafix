package models

import (
	"slices"
	"sort"
)

// MeasurementSections are the sections of the Heart, Sleep and Wellbeing pages. A section lists every
// measurement that has at least one of its values, whatever the kind of the measurement is: pulse
// wave velocity and the nerve health scores arrive on the same group as a weigh-in, and ECG
// intervals and blood oxygen are kept as "other". The page of "other" measurements leaves out
// those whose values are all in a section (see SectionKeys and OnlyKeys).
var MeasurementSections = map[string][]string{
	"blood-pressure": {"systolic_bp_mmhg", "diastolic_bp_mmhg"},
	"heart-rate":     {"heart_pulse_bpm"},
	"daily-heart-rate": {"activity_hr_average_bpm", "activity_hr_min_bpm", "activity_hr_max_bpm",
		"activity_hr_zone_0_s", "activity_hr_zone_1_s", "activity_hr_zone_2_s", "activity_hr_zone_3_s"},
	"sleep-heart-rate": {"sleep_hr_average_bpm", "sleep_hr_min_bpm", "sleep_hr_max_bpm"},
	"pulse-wave":       {"pulse_wave_velocity_m_s", "vascular_age"},
	"ecg":              {"afib_result", "afib_ppg_result", "ecg_afib_class", "ecg_heart_rate_bpm", "qrs_interval", "pr_interval", "qt_interval", "qtc_interval"},
	"blood-oxygen":     {"spo2_pct", "spo2_meter_pct", "heart_pulse_meter_bpm"},
	"fitness":          {"vo2_max_ml_min_kg"},
	"temperature":      {"temperature_c", "body_temperature_c", "skin_temperature_c"},
	"nerve-health": {"nerve_health_score_left_foot", "nerve_health_score_right_foot", "nerve_health_score_feet",
		"nerve_response_score", "nerve_response_score_left_foot", "nerve_response_score_right_foot", "electrochemical_skin_conductance"},
	"breathing": {"sleep_rr_average", "sleep_rr_min", "sleep_rr_max"},
	"impedance": impedanceSectionKeys([]int{176, 177, 178, 189}),
	"phase":     impedanceSectionKeys([]int{200, 201, 202, 203}),
}

// impedanceSectionKeys includes whole-body values and all named positions. Unknown positions on
// existing whole-body keys remain visible through their value metadata.
func impedanceSectionKeys(codes []int) []string {
	var keys []string
	for _, t := range measureTypes {
		if slices.Contains(codes, t.Code) {
			keys = append(keys, t.Key)
			for _, p := range segmentPositions {
				keys = append(keys, segmentName(t, p))
			}
		}
	}
	return keys
}

// SectionWithoutKinds are the kinds of measurement a section leaves out although they have one of its
// values, because another section shows them already: the pulse of a blood pressure reading is a
// column of the blood pressure table, so the heart rate section lists the pulse of the other kinds
// (a weigh-in, a watch) only.
var SectionWithoutKinds = map[string][]string{
	"heart-rate": {KindBloodPressure},
}

// HasAnyKey reports whether values holds at least one of keys.
func HasAnyKey(values map[string]float64, keys []string) bool {
	for _, k := range keys {
		if _, ok := values[k]; ok {
			return true
		}
	}
	return false
}

// SectionKeys returns the keys of every section, sorted: the values that the Heart, Sleep and
// Wellbeing pages show.
func SectionKeys() []string {
	var keys []string
	for name, ks := range MeasurementSections {
		// These values were already accessible on Other measurements; keep that access.
		if name == "impedance" || name == "phase" {
			continue
		}
		for _, key := range ks {
			if key != "nerve_response_score_left_foot" && key != "nerve_response_score_right_foot" {
				keys = append(keys, key)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// OnlyKeys reports whether values is not empty and every one of its keys is in keys.
func OnlyKeys(values map[string]float64, keys []string) bool {
	if len(values) == 0 {
		return false
	}
	for k := range values {
		found := false
		for _, want := range keys {
			if k == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
