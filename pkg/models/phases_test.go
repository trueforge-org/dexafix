package models

import "testing"

func TestPhasesAreValidatedAndNamed(t *testing.T) {
	for key, want := range map[string]string{
		PhaseFasting: "Fasting", PhasePSMF: "PSMF (protein-sparing modified fast)", PhaseSteroidBulk: "Steroid bulk",
	} {
		if !ValidPhase(key) || PhaseLabel(key) != want {
			t.Errorf("%q: valid %v, label %q, want %q", key, ValidPhase(key), PhaseLabel(key), want)
		}
	}
	if !ValidPhase("") || PhaseLabel("") != "" {
		t.Error("the empty phase is the usual one: valid, and without a name")
	}
	if ValidPhase("keto") || PhaseLabel("keto") != "" {
		t.Error("an unknown phase is valid or has a name")
	}
}
