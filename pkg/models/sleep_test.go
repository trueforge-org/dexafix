package models

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSleepMinuteKeepsWhatWasSentIncludingZeroAndNegativeValues(t *testing.T) {
	zero, neg := 0, -1
	m := SleepMinute{
		At: 1767225600, Detail: true,
		Stage: &zero, HRTenths: &neg, AHI: &neg, AFib: &neg, HRVQuality: &zero,
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	// short keys for the optional values; unset pointers are absent, set pointers stay even at 0.
	for _, want := range []string{`"st":0`, `"hr":-1`, `"ahi":-1`, `"af":-1`, `"hq":0`} {
		if !contains(string(b), want) {
			t.Errorf("json %s lacks %s", b, want)
		}
	}
	for _, absent := range []string{`"rr"`, `"sn"`, `"gain"`, `"sd"`, `"rm"`} {
		if contains(string(b), absent) {
			t.Errorf("json %s has %s", b, absent)
		}
	}
	var back SleepMinute
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.At != m.At || !back.Detail || back.Stage == nil || *back.Stage != 0 || back.HRTenths == nil || *back.HRTenths != -1 || back.RRTenths != nil {
		t.Fatalf("round trip: %+v", back)
	}
}

func TestSleepRecordKindsAndValuesRoundTrip(t *testing.T) {
	for kind, ok := range map[string]bool{SleepRecordSummary: true, SleepRecordActivity: true, "": false, "sleep": false, "Summary": false} {
		if got := ValidSleepRecordKind(kind); got != ok {
			t.Errorf("ValidSleepRecordKind(%q) = %v, want %v", kind, got, ok)
		}
	}
	start := time.Date(2026, 1, 2, 23, 0, 0, 0, time.UTC)
	r := SleepRecord{Kind: SleepRecordSummary, ExternalID: "s1", Start: start, End: start.Add(8 * time.Hour), Raw: json.RawMessage(`{"awake":1}`)}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var back SleepRecord
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Kind != r.Kind || back.ExternalID != r.ExternalID || !back.Start.Equal(r.Start) || !back.End.Equal(r.End) || string(back.Raw) != string(r.Raw) {
		t.Fatalf("round trip: %+v", back)
	}
	span := SleepSpan{HourStart: start, Count: 3, First: start.Add(time.Minute), Last: start.Add(3 * time.Minute)}
	if b, err := json.Marshal(span); err != nil || !contains(string(b), `"count":3`) || !contains(string(b), `"hour_start"`) {
		t.Fatalf("span json %s, %v", b, err)
	}
}

func TestWSM02IsNotInTheWithingsScaleFamily(t *testing.T) {
	if WithingsFamily(SourceWSM02) {
		t.Error("the sleep mat must stay out of the Withings scale family")
	}
	if SourceWSM02 != "wsm02" {
		t.Errorf("source = %q", SourceWSM02)
	}
	if MaxSleepMinutes != 10000 || MaxSleepRecords != 200 || MaxSleepRecordRaw != 64<<10 || MaxSleepWindowDays != 31 {
		t.Error("limits changed")
	}
}

func TestSleepClipMetadataRoundTripsWithoutTheUserID(t *testing.T) {
	start := time.Date(2026, 1, 2, 23, 0, 0, 0, time.UTC)
	c := SleepClip{ID: 7, UserID: 42, ClipID: "c1", Start: start, DurationMs: 4123, SampleRate: 4076,
		Shift: 2, Aborted: true, Size: 1234, CreatedAt: start.Add(time.Second)}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if contains(string(b), `"user_id"`) || !contains(string(b), `"clip_id":"c1"`) ||
		!contains(string(b), `"duration_ms":4123`) {
		t.Fatalf("json %s", b)
	}
	var back SleepClip
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	back.UserID = c.UserID
	if back != c {
		t.Fatalf("round trip: %+v", back)
	}
	if MaxSleepClipID != 64 || MaxSleepClipDurationMs != 300_000 || MaxSleepClipAudio != 4<<20+64<<10 ||
		MaxSleepClipsPerDevice != 60 || MinSleepClipRate != 1000 || MaxSleepClipRate != 16000 ||
		MaxSleepClipShift != 24 || DefaultSleepClipRetentionDays != 7 {
		t.Error("clip limits changed")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
