package reviewdata

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestGenerate(t *testing.T) {
	ams, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	for name, now := range map[string]time.Time{
		"noon":         time.Date(2026, 12, 27, 12, 0, 0, 0, ams),
		"after middle": time.Date(2027, 3, 28, 0, 1, 0, 0, ams), // the day the clocks go forward
	} {
		t.Run(name, func(t *testing.T) {
			d := Generate(now, ams)
			if !reflect.DeepEqual(d, Generate(now, ams)) {
				t.Fatal("not deterministic")
			}
			if len(d.Readings) < 290 || len(d.Readings) >= Days || len(d.Scans) != 4 || len(d.Measurements) < 51 {
				t.Fatalf("%d readings, %d scans, %d measurements", len(d.Readings), len(d.Scans), len(d.Measurements))
			}
			newest := d.Readings[len(d.Readings)-1].MeasuredAt
			if newest.After(now) || now.Sub(newest) > 48*time.Hour {
				t.Fatalf("newest reading %v at %v", newest, now)
			}
			seen := map[string]bool{}
			for _, r := range d.Readings {
				if r.MeasuredAt.After(now) || r.Source != models.SourceReview || seen[*r.ExternalID] {
					t.Fatalf("reading %+v", r)
				}
				seen[*r.ExternalID] = true
				if math.Abs(*r.FatMassKg+*r.FatFreeMassKg-*r.WeightKg) > 0.02 || *r.WeightKg < 75 || *r.WeightKg > 100 || *r.FatRatioPct < 15 || *r.FatRatioPct > 40 {
					t.Fatalf("implausible reading %v %v %v %v", *r.WeightKg, *r.FatRatioPct, *r.FatMassKg, *r.FatFreeMassKg)
				}
			}
			for _, s := range d.Scans {
				if s.MeasuredAt.After(now) || s.Facility != models.ReviewScanFacility || math.Abs(*s.FatMassKg+*s.FatFreeMassKg-*s.WeightKg) > 0.11 {
					t.Fatalf("scan %+v", s)
				}
			}
			for _, m := range d.Measurements {
				if m.MeasuredAt.After(now) || m.Source != models.SourceReview {
					t.Fatalf("measurement %+v", m)
				}
				for k, v := range m.Values {
					if !models.ValidMeasureValue(k, v) {
						t.Fatalf("%s = %v", k, v)
					}
				}
			}
		})
	}
	// A nil zone is UTC, and a later day only moves the dates.
	now := time.Date(2026, 6, 1, 23, 0, 0, 0, time.UTC)
	a, b := Generate(now, nil), Generate(now.AddDate(0, 0, 10), time.UTC)
	if len(a.Readings) != len(b.Readings) || *a.Readings[0].WeightKg != *b.Readings[0].WeightKg ||
		!b.Readings[0].MeasuredAt.Equal(a.Readings[0].MeasuredAt.AddDate(0, 0, 10)) {
		t.Fatal("a refresh changed more than the dates")
	}
	if BirthDate().Year() != 1988 {
		t.Fatal("birth date")
	}
}
