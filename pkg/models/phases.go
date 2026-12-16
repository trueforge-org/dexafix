package models

// Phases a person can be in when a scan or a weigh-in is taken. They change what a scale and a scan
// read (water, glycogen, lean mass), so a reading or a scan can be marked with one. They are only
// recorded; nothing in the estimates uses them yet. The empty phase is the usual one.
const (
	PhaseFasting     = "fasting"      // an extended fast
	PhasePSMF        = "psmf"         // a protein-sparing modified fast
	PhaseSteroidBulk = "steroid_bulk" // a bulk on anabolic steroids
)

// Phase is a phase with the name shown in forms.
type Phase struct{ Key, Label string }

// Phases lists the phases in display order.
var Phases = []Phase{
	{PhaseFasting, "Fasting"},
	{PhasePSMF, "PSMF (protein-sparing modified fast)"},
	{PhaseSteroidBulk, "Steroid bulk"},
}

// ValidPhase reports whether key is empty (the usual phase) or one of Phases.
func ValidPhase(key string) bool {
	if key == "" {
		return true
	}
	for _, p := range Phases {
		if p.Key == key {
			return true
		}
	}
	return false
}

// PhaseLabel is the name of a phase for display; empty for no phase or an unknown one.
func PhaseLabel(key string) string {
	for _, p := range Phases {
		if p.Key == key {
			return p.Label
		}
	}
	return ""
}
