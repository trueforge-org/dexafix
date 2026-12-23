package scalebackend

import (
	"testing"
	"time"

	yowbackup "github.com/trueforge-org/dexafix/pkg/yow/backup"
)

func imported(t *testing.T, at int64, measures []yowbackup.Measure, quality string) yowbackup.Reading {
	t.Helper()
	algo := int64(7)
	return yowbackup.Reading{MeasTime: at, TimeQuality: quality, Measures: measures, Algo: &algo, Group: []byte(`{}`)}
}

func TestAGroupOfABackupIsMappedLikeAnUpload(t *testing.T) {
	now := time.Unix(1800000000, 0)
	pos := int64(6)
	weigh := []yowbackup.Measure{{Type: 1, Value: 73250, Unit: -3}, {Type: 189, Value: 500, Position: &pos}}
	scale := &yowbackup.Scale{Model: "WBS13", MAC: "02:00:00:00:00:01"}

	g, ok := ImportGroup(imported(t, 1700000000, weigh, "trusted"), scale, now)
	if !ok || g.Reading == nil {
		t.Fatal("not imported")
	}
	// The identity is pinned: a change would duplicate what people imported before.
	if *g.Reading.ExternalID != "v1:0:1700000000:w" || g.Measurement.ExternalID != *g.Reading.ExternalID {
		t.Error(*g.Reading.ExternalID)
	}
	if g.Reading.Source != "yow" || *g.Reading.WeightKg != 73.25 || g.Measurement.Values["impedance_6k_ohm"] != 500 ||
		g.Reading.Device.ID != "020000000001" || g.Measurement.Device.Model != "WBS13" || *g.Reading.Meta.Algo != 7 {
		t.Errorf("%+v %+v", g.Reading, g.Measurement)
	}

	// Without a scale, or with one whose address cannot be read, there is no device.
	for _, s := range []*yowbackup.Scale{nil, {MAC: "x"}} {
		g, ok := ImportGroup(imported(t, 1700000000, weigh, "trusted"), s, now)
		if !ok || g.Reading.Device != nil || g.Measurement.Device != nil {
			t.Error(ok, g)
		}
	}
	heart, ok := ImportGroup(imported(t, 1700000000, []yowbackup.Measure{{Type: 11, Value: 61}}, "trusted"), nil, now)
	if !ok || heart.Reading != nil || heart.Measurement.ExternalID != "v1:0:1700000000:m11" {
		t.Error(ok, heart)
	}

	for name, r := range map[string]yowbackup.Reading{
		"an untrusted clock": imported(t, 1700000000, weigh, "untrusted"),
		"before 2000":        imported(t, 5, weigh, "trusted"),
		"in the future":      imported(t, now.Unix()+200000, weigh, "trusted"),
		"nothing to store":   imported(t, 1700000000, []yowbackup.Measure{{Type: 1, Value: 0}}, "trusted"),
	} {
		if _, ok := ImportGroup(r, scale, now); ok {
			t.Errorf("%s was imported", name)
		}
	}
	if _, ok := ImportGroup(imported(t, 1700000000, []yowbackup.Measure{{Type: 1, Value: 1, Unit: 99}}, "trusted"), nil, now); ok {
		t.Error("a value out of range was imported")
	}
}
