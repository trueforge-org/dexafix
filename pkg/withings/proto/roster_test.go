package scaleproto

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

var now2026 = time.Date(2026, 12, 16, 15, 4, 5, 0, time.UTC)

func entryJSON(t *testing.T, name string, u RosterUser) string {
	t.Helper()
	e, err := NewRosterEntry(model(t, name), u, now2026)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRosterEntryOfALocalRoster(t *testing.T) {
	u := RosterUser{ID: 17, ShortName: "Alx", Name: "Alex Müller-Ünal Longname", HeightCM: 180, Sex: 0, AgeYears: 40.2, ReferenceKg: 73, ReferenceAt: 1765000000, CreatedAt: 1700000000}
	want := `{"id":17,"sn":"ALX","fn":"Alex Muller-Unal","ht":1.8,"agt":40.2,"sx":0,"wt":73,"cr":1765000000,"fm":3,"att":0,"cs":"2,1,3"}`
	if got := entryJSON(t, "WBS13", u); got != want {
		t.Errorf("WBS13: %s", got)
	}
	// Body+ has no heart-rate sensor
	if got := entryJSON(t, "WBS05", u); got != `{"id":17,"sn":"ALX","fn":"Alex Muller-Unal","ht":1.8,"agt":40.2,"sx":0,"wt":73,"cr":1765000000,"fm":3,"att":0,"cs":"2,1"}` {
		t.Errorf("WBS05: %s", got)
	}
	// no reference time: the creation time
	u.ReferenceAt = 0
	if got := entryJSON(t, "WBS05S", u); got != `{"id":17,"sn":"ALX","fn":"Alex Muller-Unal","ht":1.8,"agt":40.2,"sx":0,"wt":73,"cr":1700000000,"fm":3,"att":0,"cs":"2,1"}` {
		t.Errorf("WBS05S: %s", got)
	}
}

func TestRosterEntryWithoutBodyCompositionOnlyShowsTheWeight(t *testing.T) {
	base := RosterUser{ID: 1, ShortName: "Kid", Name: "Kid", HeightCM: 150, AgeYears: 30, ReferenceKg: 50, CreatedAt: 5}
	for name, mod := range map[string]func(*RosterUser){
		"too young": func(u *RosterUser) { u.AgeYears = 17.9 },
		"too old":   func(u *RosterUser) { u.AgeYears = 99.1 },
		"too short": func(u *RosterUser) { u.HeightCM = 89 },
		"too tall":  func(u *RosterUser) { u.HeightCM = 250 },
		"too light": func(u *RosterUser) { u.ReferenceKg = 28.9 },
		"too heavy": func(u *RosterUser) { u.ReferenceKg = 270.1 },
	} {
		u := base
		mod(&u)
		e, err := NewRosterEntry(model(t, "WBS13"), u, now2026)
		if err != nil || e.CS != "2" {
			t.Errorf("%s: %q %v", name, e.CS, err)
		}
	}
	for name, mod := range map[string]func(*RosterUser){
		"edge 18":  func(u *RosterUser) { u.AgeYears = 18 },
		"edge 99":  func(u *RosterUser) { u.AgeYears = 99 },
		"edge 90":  func(u *RosterUser) { u.HeightCM = 90 },
		"edge 249": func(u *RosterUser) { u.HeightCM = 249 },
		"edge 29":  func(u *RosterUser) { u.ReferenceKg = 29 },
		"edge 270": func(u *RosterUser) { u.ReferenceKg = 270 },
	} {
		u := base
		mod(&u)
		if e, _ := NewRosterEntry(model(t, "WBS13"), u, now2026); e.CS != "2,1,3" {
			t.Errorf("%s: %q", name, e.CS)
		}
	}
}

func TestRosterChoicesApplyAndRespectTheCompositionLock(t *testing.T) {
	u := RosterUser{ID: 7, ShortName: "ANN", Name: "Ann", HeightCM: 170, AgeYears: 30, ReferenceKg: 70, CS: "6,1"}
	for _, name := range []string{"WBS13", "WBS05", "WBS05S"} {
		e, err := NewRosterEntry(model(t, name), u, now2026)
		if err != nil || e.CS != "2,6,1" {
			t.Errorf("%s: cs %q, %v, want %q", name, e.CS, err, "2,6,1")
		}
	}
	// A malformed stored choice keeps the base list; no stored choice does too.
	for _, cs := range []string{"garbage", ""} {
		uu := u
		uu.CS = cs
		if e, _ := NewRosterEntry(model(t, "WBS13"), uu, now2026); e.CS != "2,1,3" {
			t.Errorf("choice %q: %q, want %q", cs, e.CS, "2,1,3")
		}
	}
	// Not eligible for composition: the base is "2" and the stored choice is ignored.
	ineligible := u
	ineligible.AgeYears = 17
	if CompositionEligible(ineligible, now2026) {
		t.Error("an ineligible person is reported eligible")
	}
	for _, name := range []string{"WBS13", "WBS05", "WBS05S"} {
		e, _ := NewRosterEntry(model(t, name), ineligible, now2026)
		if e.CS != "2" {
			t.Errorf("%s ineligible: cs %q, want %q", name, e.CS, "2")
		}
		// When they qualify, the same stored choice applies again.
		e, _ = NewRosterEntry(model(t, name), u, now2026)
		if e.CS != "2,6,1" || !CompositionEligible(u, now2026) {
			t.Errorf("%s eligible: cs %q, want %q", name, e.CS, "2,6,1")
		}
	}
	// A birth date takes precedence over AgeYears, and an unreadable one is not eligible.
	born := u
	born.AgeYears, born.Birth = 30, "2010-01-01"
	if CompositionEligible(born, now2026) {
		t.Error("a 17-year-old birth date is reported eligible")
	}
	if e, _ := NewRosterEntry(model(t, "WBS13"), born, now2026); e.CS != "2" {
		t.Errorf("birth date: cs %q, want %q", e.CS, "2")
	}
	bad := u
	bad.Birth = "not a date"
	if CompositionEligible(bad, now2026) {
		t.Error("an unreadable birth date is reported eligible")
	}
	// The WBS08 has no composition lock: an ineligible person keeps their chosen screens.
	scan := RosterUser{ID: 7, ShortName: "ANN", Name: "Ann", HeightCM: 170, AgeYears: 17, ReferenceKg: 70, CS: "2,1,20"}
	if e, _ := NewRosterEntry(model(t, "WBS08"), scan, now2026); e.CS != "2,1,20" {
		t.Errorf("WBS08 ineligible: cs %q, want %q", e.CS, "2,1,20")
	}
}

func TestRosterEntryOfAnOverlayModel(t *testing.T) {
	u := RosterUser{ID: 4, ShortName: "bob", Name: "Bob Ünder", HeightCM: 175.5, Sex: 1, Birth: "2000-01-01", ReferenceKg: 80.5, ReferenceAt: 1765000000, CS: "11,6,1"}
	// 2000-01-01 to 2026-12-16 is 9846 days, 26.96 years
	e, err := NewRosterEntry(model(t, "WBS06"), u, now2026)
	if err != nil || e.AGT != 27 || e.BD != nil {
		t.Fatalf("%+v %v", e, err)
	}
	b, _ := json.Marshal(e)
	if string(b) != `{"id":4,"sn":"bob","fn":"Bob \u00dcnder","ht":1.755,"agt":27,"sx":1,"wt":80.5,"cr":1765000000,"fm":3,"att":0,"ft":[],"cs":"11,6,1"}` {
		t.Errorf("WBS06: %s", b)
	}
	// the WBS04 also gets fm 131 and the birth date; no CS means "2"
	u.CS = ""
	e, _ = NewRosterEntry(model(t, "WBS04"), u, now2026)
	b, _ = json.Marshal(e)
	if string(b) != `{"id":4,"sn":"bob","fn":"Bob \u00dcnder","ht":1.755,"agt":27,"sx":1,"wt":80.5,"cr":1765000000,"fm":131,"att":0,"ft":[],"cs":"2","bd":946684800}` {
		t.Errorf("WBS04: %s", b)
	}
	// no birth date: no bd, and the age as given; WS-50 has no ft
	u.Birth, u.AgeYears = "", 33.3
	e, _ = NewRosterEntry(model(t, "WBS04"), u, now2026)
	if e.BD != nil || e.AGT != 33.3 {
		t.Errorf("%+v", e)
	}
	e, _ = NewRosterEntry(model(t, "WS50"), u, now2026)
	b, _ = json.Marshal(e)
	if string(b) != `{"id":4,"sn":"bob","fn":"Bob \u00dcnder","ht":1.755,"agt":33.3,"sx":1,"wt":80.5,"cr":1765000000,"fm":3,"att":0,"cs":"2"}` {
		t.Errorf("WS50: %s", b)
	}
}

func TestRosterEntryRefusesABadBirthDate(t *testing.T) {
	for _, d := range []string{"yesterday", "2000-13-01", "2000-1-1", "01/01/2000"} {
		if _, err := NewRosterEntry(model(t, "WBS13"), RosterUser{Birth: d}, now2026); err != ErrBirthDate {
			t.Errorf("%q: %v", d, err)
		}
	}
}

func TestBirthTimeAndAge(t *testing.T) {
	if got, err := BirthTime("2000-01-01"); err != nil || got != 946684800 {
		t.Errorf("%d %v", got, err)
	}
	if _, err := BirthTime(""); err != ErrBirthDate {
		t.Error("an empty date")
	}
	for _, c := range []struct {
		born int64
		now  time.Time
		want float64
	}{
		{946684800, time.Date(2020, 1, 1, 23, 59, 59, 0, time.UTC), 20},
		{946684800, time.Date(2020, 7, 1, 0, 0, 0, 0, time.UTC), 20.5},
		{946684800, time.Date(2000, 1, 1, 12, 0, 0, 0, time.UTC), 0},
		{946684800, time.Date(2026, 12, 16, 15, 4, 5, 0, time.UTC), 27},
	} {
		if got := AgeFromBirthDate(c.born, c.now); got != c.want {
			t.Errorf("%v: %v, want %v", c.now, got, c.want)
		}
	}
	// the day is the UTC day, whatever zone the clock is in
	zone := time.FixedZone("far", 14*3600)
	at := time.Date(2020, 3, 16, 3, 0, 0, 0, zone)
	if got := AgeFromBirthDate(946684800, at); got != AgeFromBirthDate(946684800, at.UTC()) || got != 20.2 {
		t.Errorf("%v", got)
	}
}

func TestANonFiniteNumberIsWrittenAsZero(t *testing.T) {
	b, _ := json.Marshal(RosterEntry{HT: math.NaN(), AGT: math.Inf(1), WT: math.Inf(-1), CS: "2"})
	if string(b) != `{"id":0,"sn":"","fn":"","ht":0,"agt":0,"sx":0,"wt":0,"cr":0,"fm":0,"att":0,"cs":"2"}` {
		t.Errorf("%s", b)
	}
}

func TestFoldNameKeepsPrintableASCII(t *testing.T) {
	for in, want := range map[string]string{
		"Zoë Åström":               "Zoe Astrom",
		"ﬁne":                      "ﬁne"[:0] + "ne", // U+FB01 is outside the table: dropped
		"Tab\there\x7f":            "Tabhere",
		"日本語":                      "S",
		"½ kg":                     "1 2 kg"[:0] + "12 kg",
		"AAAAAAAAAAAAAAAAAAAAAAAA": "AAAAAAAAAAAAAAAA",
		"naïve café":               "naive cafe",
		"\u00a0x":                  " x",
	} {
		if got := foldName(in, "S"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestScreenIDs(t *testing.T) {
	for in, want := range map[string][]int{"": {}, "2": {2}, "2,1,3": {2, 1, 3}, "00012,99999": {12, 99999}} {
		if got, ok := ScreenIDs(in); !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v %v", in, got, ok)
		}
	}
	long := "1"
	for i := 0; i < 31; i++ {
		long += ",1"
	}
	if got, ok := ScreenIDs(long); !ok || len(got) != 32 {
		t.Errorf("32 ids: %d %v", len(got), ok)
	}
	for _, in := range []string{long + ",1", "1,", ",1", "1,,2", "a", "123456", "1 2", "-1", "1.5", " 1"} {
		if _, ok := ScreenIDs(in); ok {
			t.Errorf("%q accepted", in)
		}
	}
}

func ptr(s string) *string { return &s }

func TestScreenChoiceAndShownScreens(t *testing.T) {
	offer := []int{6, 1, 10, 3, 4, 5, 8} // the WS-50 offer
	c, ok := ScreenChoice("11,1,6", nil, offer)
	if !ok || c.Fixed != 11 || !reflect.DeepEqual(c.Shown, []int{1, 6}) || !reflect.DeepEqual(c.Hidden, []int{10, 3, 4, 5, 8}) {
		t.Fatalf("%+v %v", c, ok)
	}
	// a choice reorders, hides and adds; unknown screens and the fixed one are dropped, duplicates collapse
	c, _ = ScreenChoice("11,1,6", ptr("6,11,1,6,99,3"), offer)
	if !reflect.DeepEqual(c.Shown, []int{6, 1, 3}) || !reflect.DeepEqual(c.Hidden, []int{10, 4, 5, 8}) {
		t.Errorf("%+v", c)
	}
	// every screen off
	c, _ = ScreenChoice("11,1,6", ptr(""), nil)
	if len(c.Shown) != 0 || !reflect.DeepEqual(c.Hidden, []int{1, 6}) {
		t.Errorf("%+v", c)
	}
	// a malformed choice is ignored
	c, _ = ScreenChoice("11,1,6", ptr("x"), nil)
	if !reflect.DeepEqual(c.Shown, []int{1, 6}) {
		t.Errorf("%+v", c)
	}
	for _, base := range []string{"", "x", "2"} {
		if _, ok := ScreenChoice(base, nil, nil); ok {
			t.Errorf("a base of %q has nothing to choose", base)
		}
	}
	if _, ok := ScreenChoice("2", nil, []int{2}); ok {
		t.Error("an offer of the fixed screen alone is no choice")
	}

	for _, c := range []struct {
		base   string
		chosen *string
		offer  []int
		want   string
	}{
		{"11,1,6", nil, offer, "11,1,6"},
		{"11,1,6", ptr("6,1,3,4,10"), offer, "11,6,1,3,4,10"},
		{"11,1,6", ptr("garbage"), offer, "11,1,6"},
		{"11,1,6", ptr(""), offer, "11"},
		{"2", ptr("1"), nil, "2"},
		{"x", ptr("1"), nil, "x"},
	} {
		if got := ShownScreens(c.base, c.chosen, c.offer); got != c.want {
			t.Errorf("%q %v: %q, want %q", c.base, c.chosen, got, c.want)
		}
	}
}
