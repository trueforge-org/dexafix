package estimate

import (
	"reflect"
	"strings"
	"testing"
)

func intp(v int) *int { return &v }

// stamp gives every point of the months that match the scale and the algorithm version of that month.
func stamp(pts []WithingsPoint, of func(month int) (device, algo string)) []WithingsPoint {
	first := pts[0].At
	for i := range pts {
		m := (pts[i].At.Year()-first.Year())*12 + int(pts[i].At.Month()-first.Month())
		pts[i].Device, pts[i].Algo = of(m)
	}
	return pts
}

func TestVariantsAreCountedByScaleAndAlgorithmAndTheFlagByValue(t *testing.T) {
	for _, tc := range []struct {
		name string
		pts  []WithingsPoint
		want []WithingsVariant
		fm   map[string]int
	}{
		{"no points", nil, nil, nil},
		{"readings from before the import kept it have neither and are left out", []WithingsPoint{{}, {}}, nil, nil},
		{"the same variant is counted once with its readings", []WithingsPoint{{Device: "Body+", Algo: "1.0.0.0"}, {Device: "Body+", Algo: "1.0.0.0"}},
			[]WithingsVariant{{Device: "Body+", Algo: "1.0.0.0", N: 2}}, nil},
		{"the most frequent comes first and a tie is ordered by text", []WithingsPoint{
			{Device: "B", Algo: "2"}, {Device: "A", Algo: "9"}, {Device: "A", Algo: "1"}, {Device: "C", Algo: "3"}, {Device: "C", Algo: "3"}},
			[]WithingsVariant{{Device: "C", Algo: "3", N: 2}, {Device: "A", Algo: "1", N: 1}, {Device: "A", Algo: "9", N: 1}, {Device: "B", Algo: "2", N: 1}}, nil},
		{"the flag is counted by value even without a scale", []WithingsPoint{{FM: intp(3)}, {FM: intp(3)}, {FM: intp(131), Device: "Body+"}},
			[]WithingsVariant{{Device: "Body+", N: 1}}, map[string]int{"3": 2, "131": 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, fm := variantsOf(tc.pts)
			if !reflect.DeepEqual(got, tc.want) || !reflect.DeepEqual(fm, tc.fm) {
				t.Fatalf("got %+v %v, want %+v %v", got, fm, tc.want, tc.fm)
			}
		})
	}
}

func TestKnownCutsAreTheMonthsAScaleOrAnAlgorithmVersionTookOver(t *testing.T) {
	a := []WithingsVariant{{Device: "Body+", Algo: "1.0.0.0", N: 5}}
	for _, tc := range []struct {
		name   string
		months [][]WithingsVariant
		want   []knownCut
	}{
		{"no months", nil, nil},
		{"one variant all along is no change", [][]WithingsVariant{a, a, a}, nil},
		{"months without variants never start a cut", [][]WithingsVariant{nil, a, nil, a}, nil},
		{"a new scale is named", [][]WithingsVariant{a, {{Device: "Body Scan", Algo: "1.0.0.0", N: 3}}},
			[]knownCut{{at: 1, evidence: []string{"scale Body+ → Body Scan"}}}},
		{"a new algorithm version is named", [][]WithingsVariant{a, {{Device: "Body+", Algo: "2.0.0.0", N: 3}}},
			[]knownCut{{at: 1, evidence: []string{"algorithm 1.0.0.0 → 2.0.0.0"}}}},
		{"both changing give both words", [][]WithingsVariant{a, {{Device: "Body Scan", Algo: "2.0.0.0", N: 3}}},
			[]knownCut{{at: 1, evidence: []string{"scale Body+ → Body Scan", "algorithm 1.0.0.0 → 2.0.0.0"}}}},
		{"a gap does not hide a change and an unknown side says so", [][]WithingsVariant{{{Device: "Body+", N: 2}}, nil, {{Device: "Body+", Algo: "3.0.0.0", N: 2}}},
			[]knownCut{{at: 2, evidence: []string{"algorithm unknown → 3.0.0.0"}}}},
		{"only the variant with most readings counts", [][]WithingsVariant{a, {{Device: "Body+", Algo: "1.0.0.0", N: 9}, {Device: "Body Scan", Algo: "1.0.0.0", N: 1}}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := knownCuts(tc.months); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestUnknownIsWhatAnEmptyVersionOrScaleIsCalled(t *testing.T) {
	for in, want := range map[string]string{"": "unknown", "Body+": "Body+"} {
		if got := orUnknown(in); got != want {
			t.Fatalf("orUnknown(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAScaleSwitchIsOneKnownFormulaBoundaryAndEachScaleGetsItsOwnFormulas(t *testing.T) {
	a := withingsFormula{c0: 3, tbw: 1.0, weight: 0.1, bone: 0.050}
	b := withingsFormula{c0: 1, tbw: 1.05, weight: 0.08, bone: 0.053}
	pts := stamp(synth(10, func(m int) withingsFormula {
		if m < 5 {
			return a
		}
		return b
	}, steadyBody), func(m int) (string, string) {
		if m < 5 {
			return "Body+", "1.0.0.0"
		}
		return "Body Scan", "1.0.0.0"
	})
	pts[0].FM = intp(3)
	got := FitWithingsModel(pts)
	if len(got.Boundaries) != 1 || got.Boundaries[0].Kind != "formula" || got.Boundaries[0].Month != "2025-06" {
		t.Fatalf("boundaries: %+v", got.Boundaries)
	}
	if ev := got.Boundaries[0].Evidence; len(ev) == 0 || ev[0] != "scale Body+ → Body Scan" {
		t.Fatalf("the known cause must come first: %v", ev)
	}
	if len(got.Combinations) != 2 || got.Combinations[0].Device != "Body+" || got.Combinations[1].Device != "Body Scan" {
		t.Fatalf("every scale has its own formulas: %+v", got.Combinations)
	}
	if len(got.Eras) != 2 || got.Eras[1].Start != "2025-06" {
		t.Fatalf("eras: %+v", got.Eras)
	}
	if got.Months[0].FM["3"] != 1 || got.Months[0].Variants[0].Device != "Body+" {
		t.Fatalf("the first month shows its variants: %+v", got.Months[0])
	}
}

func TestAnAlgorithmChangeWithSteadyNumbersStandsAloneAndMakesAShortEra(t *testing.T) {
	f := withingsFormula{c0: 3, tbw: 1.0, weight: 0.1, bone: 0.05}
	// The numbers never move, yet the version changes two months before the end: the cause is known,
	// so an era of two months is kept although the numbers alone would not cut it.
	got := FitWithingsModel(stamp(synth(10, func(int) withingsFormula { return f }, steadyBody), func(m int) (string, string) {
		if m < 8 {
			return "Body+", "1.0.0.0"
		}
		return "Body+", "2.0.0.0"
	}))
	if len(got.Boundaries) != 1 || got.Boundaries[0].Kind != "formula" || got.Boundaries[0].Month != "2025-09" ||
		len(got.Boundaries[0].Evidence) != 1 || got.Boundaries[0].Evidence[0] != "algorithm 1.0.0.0 → 2.0.0.0" {
		t.Fatalf("boundaries: %+v", got.Boundaries)
	}
	if len(got.Eras) != 2 || got.Eras[1].Start != "2025-09" || got.Eras[1].End != "2025-10" {
		t.Fatalf("eras: %+v", got.Eras)
	}
}

func TestAFormulaChangeNextToAVersionChangeIsOneBoundaryWithBothCauses(t *testing.T) {
	a := withingsFormula{c0: 3, tbw: 1.0, weight: 0.1, bone: 0.050}
	b := withingsFormula{c0: 1, tbw: 1.05, weight: 0.08, bone: 0.053}
	// One scale and version all along, with its formula changing in month 6; in month 5 the readings
	// are of another version, so the version seems to change and change back.
	got := FitWithingsModel(stamp(synth(12, func(m int) withingsFormula {
		if m < 6 {
			return a
		}
		return b
	}, steadyBody), func(m int) (string, string) {
		if m == 5 {
			return "Body Scan", "2.0.0.0"
		}
		return "Body Scan", "1.0.0.0"
	}))
	// The numbers may find one more step later: one line is fitted over both formulas.
	if len(got.Boundaries) == 0 || got.Boundaries[0].Month != "2025-06" || got.Boundaries[0].Kind != "formula" {
		t.Fatalf("boundaries: %+v", got.Boundaries)
	}
	joined := strings.Join(got.Boundaries[0].Evidence, "; ")
	if !strings.Contains(joined, "algorithm 1.0.0.0 → 2.0.0.0") || !strings.Contains(joined, "algorithm 2.0.0.0 → 1.0.0.0") || !strings.Contains(joined, "bone line") {
		t.Fatalf("the causes known and found: %q", joined)
	}
}
