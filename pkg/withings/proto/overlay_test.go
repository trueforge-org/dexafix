package scaleproto

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

func overlayModel(t *testing.T, name string) devicemodel.Model {
	t.Helper()
	m, ok := devicemodel.Lookup(name)
	if !ok {
		t.Fatal(name)
	}
	return m
}

func overlaid(t *testing.T, model, baseline string, users []RosterUser, left ...int64) string {
	t.Helper()
	got, err := OverlayRoster(overlayModel(t, model), []byte(baseline), users, left, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return string(asciiJSON(got))
}

func TestOurFieldsAreLaidOverACapturedPerson(t *testing.T) {
	seed := `[{"id":5,"sn":"OLD","fn":"Old","ht":1.5,"agt":20,"sx":1,"wt":50,"cr":10,"fm":131,"att":1,"cs":"2","extra":{"a":1}}]`
	got := overlaid(t, "WBS04", seed, []RosterUser{{ID: 5, ShortName: "ANN", Name: "Änn", HeightCM: 180, Birth: "1990-01-01", ReferenceKg: 70, ReferenceAt: 99, CS: "2,3"}})
	want := `[{"id":5,"sn":"ANN","fn":"\u00c4nn","ht":1.8,"agt":36,"sx":0,"wt":70,"cr":99,"fm":131,"att":1,"cs":"2,3","extra":{"a":1},"bd":631152000}]`
	if got != want {
		t.Fatalf("%s\nwant %s", got, want)
	}
}

func TestWhatWeDoNotKnowStaysAsCaptured(t *testing.T) {
	seed := `[{"id":5,"ht":1.5,"agt":20,"wt":50,"cr":10}]`
	got := overlaid(t, "WBS06", seed, []RosterUser{{ID: 5, ShortName: "A", Name: "A", Birth: "bad", CreatedAt: 1}})
	if got != `[{"id":5,"ht":1.5,"agt":20,"wt":50,"cr":10,"sn":"A","fn":"A","sx":0}]` {
		t.Fatal(got)
	}
}

func TestCapturedPeopleAreKeptOrLeftOutAndOursAppendedUpToEight(t *testing.T) {
	seed := `[{"id":1,"cs":"2,1"},{"id":2,"fn":"é"},{"id":3}]`
	users := []RosterUser{
		{ID: 50, ShortName: "N", Name: "New", HeightCM: 170, Birth: "1990-01-01", ReferenceKg: 70},
		{ID: 51, ShortName: "GAP", Name: "Gap", HeightCM: 170}, // an incomplete profile is not appended
	}
	got := overlaid(t, "WBS06", seed, users, 3)
	if !strings.HasPrefix(got, `[{"id":1,"cs":"2,1"},{"id":2,"fn":"\u00e9"},{"id":50,`) || !strings.Contains(got, `"ft":[],"cs":"2,1"`) || strings.Contains(got, `"id":3`) || strings.Contains(got, `"id":51`) {
		t.Fatal(got)
	}
	// The WS-50 has no people of its own beside the captured ones.
	if got := overlaid(t, "WS50", seed, users); strings.Contains(got, `"id":50`) {
		t.Fatal(got)
	}
	var many []RosterUser
	for id := range 9 {
		many = append(many, RosterUser{ID: int64(100 + id), ShortName: "M", HeightCM: 170, AgeYears: 30, ReferenceKg: 70})
	}
	var list []any
	if err := json.Unmarshal([]byte(overlaid(t, "WBS06", seed, many)), &list); err != nil || len(list) != MaxRosterUsers {
		t.Fatal(len(list), err)
	}
}

func TestAnUnreadableCapturedRosterIsRefused(t *testing.T) {
	for _, seed := range []string{`{`, `{}`, `[1]`, `[{"id":"x"}]`, `[{"id":1},{"id":1}]`, `[{},{},{},{},{},{},{},{},{}]`} {
		if _, err := OverlayRoster(overlayModel(t, "WBS06"), []byte(seed), nil, nil, time.Now()); !errors.Is(err, ErrBaseline) {
			t.Errorf("%s: %v", seed, err)
		}
	}
	for _, raw := range []string{``, `[`, `{`, `{"a"`, `{"a":`} {
		if _, err := object([]byte(raw)); !errors.Is(err, ErrBaseline) {
			t.Errorf("object %q: %v", raw, err)
		}
	}
}

func TestMissingNamesWhatAProfileLacks(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		u    RosterUser
		want string
	}{
		{RosterUser{}, "height, birth date and weight"},
		{RosterUser{HeightCM: 180, Birth: "1990-01-01", NoSex: true, ReferenceKg: 70}, "sex"},
		{RosterUser{NoSex: true}, "height, birth date, sex and weight"},
		{RosterUser{HeightCM: 180, Birth: "1990-01-01", ReferenceKg: 70}, ""},
		{RosterUser{HeightCM: 180, AgeYears: 30, ReferenceKg: 70}, ""},
		{RosterUser{HeightCM: 180, Birth: "bad", AgeYears: 30, ReferenceKg: 70}, "birth date"},
		{RosterUser{HeightCM: 180, Birth: "2026-01-01", ReferenceKg: 70}, "birth date"},
		{RosterUser{Birth: "1990-01-01", ReferenceKg: 70}, "height"},
		{RosterUser{HeightCM: 180, Birth: "1990-01-01"}, "weight"},
		{RosterUser{Birth: "1990-01-01"}, "height and weight"},
	} {
		if got := c.u.Missing(now); got != c.want {
			t.Errorf("%+v: %q, want %q", c.u, got, c.want)
		}
	}
}
