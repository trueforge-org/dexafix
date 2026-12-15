package models

// MeasurementSections are the sections of the Heart and General pages. A section lists every
// measurement that has at least one of its values, whatever the kind of the measurement is: pulse
// wave velocity and the nerve health scores arrive on the same group as a weigh-in, and ECG
// intervals and blood oxygen are kept as "other".
var MeasurementSections = map[string][]string{
	"blood-pressure": {"systolic_bp_mmhg", "diastolic_bp_mmhg"},
	"pulse-wave":     {"pulse_wave_velocity_m_s", "vascular_age"},
	"ecg":            {"afib_result", "afib_ppg_result", "qrs_interval", "pr_interval", "qt_interval", "qtc_interval"},
	"blood-oxygen":   {"spo2_pct", "spo2_meter_pct", "heart_pulse_meter_bpm"},
	"temperature":    {"temperature_c", "body_temperature_c", "skin_temperature_c"},
	"nerve-health": {"nerve_health_score_left_foot", "nerve_health_score_right_foot", "nerve_health_score_feet",
		"nerve_response_score", "electrochemical_skin_conductance"},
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
