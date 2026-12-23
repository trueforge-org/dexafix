package frontend

import (
	"testing"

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
