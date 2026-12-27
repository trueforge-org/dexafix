package frontend

import (
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestTheFatMethodOfAValueAndOfAReadingIsNamed(t *testing.T) {
	for fm, want := range map[int]struct{ value, reading string }{
		0:   {"fm 0 (none fat method)", ""},
		131: {"fm 131 (standard fat method)", ""},
		4:   {"fm 4 (athlete fat method)", "athlete"},
		5:   {"fm 5 (standard +5 fat method)", "standard +5"},
		9:   {"fm 9", ""},
	} {
		m := models.ValueMeta{FM: &fm}
		if got := metaText(m); got != want.value {
			t.Errorf("%d: %q", fm, got)
		}
		if got := readingFatMethod(&m); got != want.reading {
			t.Errorf("%d: %q", fm, got)
		}
	}
	if readingFatMethod(nil) != "" {
		t.Error("no metadata, no method")
	}
}

func TestTheWithingsModelPageNamesTheFatMethodsItKeepsApart(t *testing.T) {
	fit := &estimate.WithingsFit{N: 30, Terms: []string{"const"}, Coef: []float64{1}, ResidualSD: 0.05}
	got := wmOverallText(estimate.WithingsModel{Overall: fit, Modes: []estimate.WithingsModeFit{
		{Mode: "athlete", Readings: 12, Fit: fit}, {Readings: 2}, {Mode: "standard_plus_5", Readings: 3},
	}})
	for _, want := range []string{"12 readings of the athlete fat method are fitted apart (residual SD 0.050 kg)",
		"2 readings of the standard fat method are fitted apart", "3 readings of the standard +5 fat method"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if got := wmVariantText([]estimate.WithingsVariant{{Device: "Body+", Mode: "athlete", N: 4}}, nil); got != "Body+, athlete (4)" {
		t.Error(got)
	}
	if got := wmComboText(estimate.WithingsCombination{Device: "Body+", Mode: "athlete"}).Title; !strings.HasPrefix(got, "Body+, athlete · ") {
		t.Error(got)
	}
}
