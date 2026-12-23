package frontend

import (
	"testing"

	"github.com/trueforge-org/dexafix/pkg/estimate"
)

func TestTheVariantTextNamesTheScalesTheAlgorithmVersionsAndTheFlagValuesOfAMonth(t *testing.T) {
	for _, tc := range []struct {
		name string
		vs   []estimate.WithingsVariant
		fm   map[string]int
		want string
	}{
		{"nothing", nil, nil, ""},
		{"a scale and its version", []estimate.WithingsVariant{{Device: "Body Scan", Algo: "13.3.1.0", N: 12}}, nil, "Body Scan 13.3.1.0 (12)"},
		{"a scale without a version", []estimate.WithingsVariant{{Device: "Body+", N: 2}}, nil, "Body+ (2)"},
		{"a version without a scale", []estimate.WithingsVariant{{Algo: "7.1.0.0", N: 1}}, nil, "7.1.0.0 (1)"},
		{"a reading with neither", []estimate.WithingsVariant{{N: 4}}, nil, "unknown (4)"},
		{"two scales", []estimate.WithingsVariant{{Device: "Body Scan", Algo: "13.3.1.0", N: 12}, {Device: "Body Scan", Algo: "13.3.0.0", N: 3}}, nil, "Body Scan 13.3.1.0 (12), Body Scan 13.3.0.0 (3)"},
		{"flags only", nil, map[string]int{"131": 14}, "fm 131 standard (14)"},
		{"flags after the scales, most readings first and equal counts by name", []estimate.WithingsVariant{{Device: "Body Scan", Algo: "13.3.1.0", N: 12}}, map[string]int{"3": 1, "131": 14, "0": 1}, "Body Scan 13.3.1.0 (12); fm 131 standard (14), 0 none (1), 3 standard (1)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := wmVariantText(tc.vs, tc.fm); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTheChainTablesWriteEachRuleWithTheDigitsOfItsRoundingStep(t *testing.T) {
	held, cv := 0.0123456, 0.02
	c := wmComboText(estimate.WithingsCombination{
		Device: "Body Scan", Algo: "13.3.1.0", Readings: 211, First: "2026-01-25", Last: "2026-12-14",
		Rules: []estimate.WithingsRule{
			{Output: "fat mass (kg)", Formula: "W − FFM", Step: 0.01, N: 211, Mean: -0.0002, SD: 0.0042, P95: 0.008, Max: 0.009, WithinStep: 1, Grade: estimate.GradeNearCertain},
			{Output: "bone (kg)", Formula: "0.046·FFM + 0.26", Fitted: true, Step: 0.01, N: 211, SD: 0.003, WithinStep: 0.987, HeldOut: &held, CV: &cv, Grade: estimate.GradeNearCertain},
			{Output: "visceral fat index", Fitted: true, Step: 0.1, Mean: 0.01},
			{Output: "BMR (kcal)", Fitted: true, Step: 1, Mean: 1.5},
		},
	})
	if c.Title != "Body Scan 13.3.1.0 · 211 readings · 2026-01-25 to 2026-12-14" || len(c.Rules) != 4 {
		t.Fatalf("combination: %+v", c)
	}
	exact, fitted := c.Rules[0], c.Rules[1]
	if exact.Kind != "exact rule" || exact.Mean != "-0.0002" || exact.Max != "0.0090" || exact.Within != "100.0 %" || exact.HeldOut != "–" || exact.CV != "–" || exact.Grade != "Near certain" {
		t.Fatalf("exact rule: %+v", exact)
	}
	if fitted.Kind != "fitted line" || fitted.HeldOut != "0.0123" || fitted.CV != "0.0200" || fitted.Within != "98.7 %" || fitted.Formula != "0.046·FFM + 0.26" {
		t.Fatalf("fitted rule: %+v", fitted)
	}
	if c.Rules[2].Mean != "0.010" || c.Rules[3].Mean != "1.50" {
		t.Fatalf("digits: %+v %+v", c.Rules[2], c.Rules[3])
	}
	if got := wmComboText(estimate.WithingsCombination{Readings: 3, First: "a", Last: "b"}); got.Title != "Scale and version unknown · 3 readings · a to b" || got.Rules != nil {
		t.Fatalf("unknown scale: %+v", got)
	}
}

func TestAMonthRowShowsTheChecksTheResidualsAndTheMovedCells(t *testing.T) {
	st := func(mean float64) estimate.Stat { return estimate.Stat{N: 14, Mean: mean, SD: 0.5} }
	row := wmMonthRow(estimate.WithingsMonth{
		Month: "2026-03", Readings: 14,
		Ratios:    estimate.WithingsRatios{ECWTBW: st(0.4), WaterBalance: st(0.001)},
		Residuals: estimate.WithingsResiduals{Bone: st(0.002), BMR: st(1.5)},
		Steps:     []string{"bone line (kg)", "coefficient ecw"},
	})
	if len(row.Cells) != len(wmRatioColumns)+len(wmResidualColumns)+1+len(wmCoefTerms) {
		t.Fatalf("%d cells for %d columns", len(row.Cells), len(wmColumns()))
	}
	if row.Cells[0].Text != "0.4000 ± 0.5000" || row.Cells[4].Text != "0.001 ± 0.500" || row.Cells[1].Text != "–" {
		t.Fatalf("checks: %+v", row.Cells[:5])
	}
	ffm, bone, bmr := row.Cells[5], row.Cells[6], row.Cells[7]
	if ffm.Text != "–" || bone.Text != "0.002 ± 0.500" || !bone.Step || bmr.Text != "1.50 ± 0.50" || bmr.Step {
		t.Fatalf("residuals: %+v %+v %+v", ffm, bone, bmr)
	}
	era := wmEraRow(estimate.WithingsEra{Start: "2026-01", End: "2026-03", Readings: 40})
	if len(era.Cells) != len(wmColumns()) || era.Cells[5].Text != "–" {
		t.Fatalf("era: %+v", era)
	}
}
