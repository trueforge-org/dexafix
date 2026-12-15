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
		{"flags only", nil, map[string]int{"131": 14}, "fm 131 (14)"},
		{"flags after the scales, most readings first and equal counts by name", []estimate.WithingsVariant{{Device: "Body Scan", Algo: "13.3.1.0", N: 12}}, map[string]int{"3": 1, "131": 14, "0": 1}, "Body Scan 13.3.1.0 (12); fm 131 (14), 0 (1), 3 (1)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := wmVariantText(tc.vs, tc.fm); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
