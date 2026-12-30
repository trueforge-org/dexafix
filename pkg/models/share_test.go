package models_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
)

// A value added to the estimates can be shared: the list follows estimate.Fields, in its order. The
// pulse wave velocity is shared with its section instead.
func TestEveryEstimatedValueCanBeSharedInTheOrderOfTheEstimates(t *testing.T) {
	var want, got []string
	for _, f := range estimate.Fields {
		if f.Key != "pulse_wave_velocity_m_s" {
			want = append(want, f.Key)
		}
	}
	for _, m := range models.ShareMetrics {
		if m.Estimate {
			got = append(got, m.Key)
			if m.Section || m.Group != models.ShareGroupBody {
				t.Errorf("%s: %+v", m.Key, m)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("estimate metrics\n%v\nwant\n%v", got, want)
	}
}

// Every section of the health pages can be shared, but never impedance or phase.
func TestEverySectionButImpedanceAndPhaseCanBeShared(t *testing.T) {
	want := slices.Sorted(maps.Keys(models.MeasurementSections))
	want = slices.DeleteFunc(want, func(k string) bool { return k == "impedance" || k == "phase" })
	var got []string
	for _, m := range models.ShareMetrics {
		if m.Section {
			got = append(got, m.Key)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("section metrics\n%v\nwant\n%v", got, want)
	}
}

func TestShareMetricsAreCompleteAndUnique(t *testing.T) {
	groups := []string{models.ShareGroupBody, models.ShareGroupHeart, models.ShareGroupSleep, models.ShareGroupWellbeing}
	seen := map[string]bool{}
	var others []string
	for _, m := range models.ShareMetrics {
		if seen[m.Key] || m.Label == "" || !slices.Contains(groups, m.Group) {
			t.Errorf("metric %+v", m)
		}
		seen[m.Key] = true
		if !m.Estimate && !m.Section {
			others = append(others, m.Key)
		}
	}
	if !slices.Equal(others, []string{models.ShareDexa, models.ShareSleepNights}) {
		t.Errorf("metrics that are neither an estimate nor a section: %v", others)
	}
	if !seen[models.ShareECG] || !seen[models.ShareDailyHeart] {
		t.Error("the named metrics are not in the list")
	}
}

func TestNormalizeShareMetrics(t *testing.T) {
	for name, c := range map[string]struct {
		in   []string
		want []string
		ok   bool
	}{
		"in the order of the form, without repeats": {[]string{"ecg", "weight_kg", "ecg", "bmi"}, []string{"weight_kg", "bmi", "ecg"}, true},
		"none":                         {nil, nil, false},
		"an empty key":                 {[]string{""}, nil, false},
		"only an unknown one":          {[]string{"impedance"}, nil, false},
		"one unknown among known ones": {[]string{"weight_kg", "notes"}, []string{"weight_kg"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := models.NormalizeShareMetrics(c.in)
			if ok != c.ok || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("%v %v, want %v %v", got, ok, c.want, c.ok)
			}
		})
	}
}

func TestAShareExpiresOnlyWhilePendingAndEndsAtItsEndDate(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	before, after := now.Add(-time.Second), now.Add(time.Second)
	for _, c := range []struct {
		state   string
		expires time.Time
		want    bool
	}{
		{models.SharePending, before, true}, {models.SharePending, now, true}, {models.SharePending, after, false},
		{models.ShareActive, before, false}, {models.ShareDeclined, before, false},
	} {
		if got := (models.Share{State: c.state, ExpiresAt: c.expires}).Expired(now); got != c.want {
			t.Errorf("%s expiring %v: %v", c.state, c.expires, got)
		}
	}
	if (models.Share{}).Ended(now) || !(models.Share{EndsAt: &before}).Ended(now) || !(models.Share{EndsAt: &now}).Ended(now) || (models.Share{EndsAt: &after}).Ended(now) {
		t.Error("Ended")
	}
	s := models.Share{Metrics: []string{"weight_kg", "ecg"}}
	if !s.Has("ecg") || s.Has("bmi") || (models.Share{}).Has("ecg") {
		t.Error("Has")
	}
}
