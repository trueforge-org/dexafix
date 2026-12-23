package scaleproto

import (
	"strings"
	"testing"
	"time"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

func TestABodyTypeSetsTheFatMethodAndKeepsTheTopBit(t *testing.T) {
	for _, c := range []struct {
		fm   int
		body string
		want int
	}{{3, BodyAthlete, 4}, {131, BodyAthlete, 132}, {132, BodyStandard, 131}, {5, BodyStandard, 3}, {131, "", 131}, {131, "other", 131}} {
		if got := bodyTypeMask(c.fm, c.body); got != c.want {
			t.Errorf("fm %d, %q: %d, want %d", c.fm, c.body, got, c.want)
		}
	}
	if ValidBodyType("") || !ValidBodyType(BodyStandard) {
		t.Error("only the named body types are valid")
	}
}

func TestTheRosterCarriesTheBodyTypeOnModelsThatUseIt(t *testing.T) {
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	model := func(name string) devicemodel.Model {
		m, ok := devicemodel.Lookup(name)
		if !ok {
			t.Fatal(name)
		}
		return m
	}
	user := RosterUser{ID: 7, ShortName: "ANN", HeightCM: 170, AgeYears: 30, ReferenceKg: 70, BodyType: BodyAthlete}
	for name, want := range map[string]int{"WBS05": 4, "WBS05S": 4, "WBS04": 132, "WBS13": 3, "WBS06": 3} {
		e, err := NewRosterEntry(model(name), user, now)
		if err != nil || e.FM != want {
			t.Errorf("%s: fm %d %v, want %d", name, e.FM, err, want)
		}
	}
	// Over a copied roster: the choice wins, without one the copied value stays.
	base := []byte(`[{"id":7,"sn":"ANN","fm":131,"cs":"2"},{"id":8,"sn":"BOB","cs":"2"}]`)
	for body, want := range map[string][]string{
		"":           {`"fm":131`, ""},
		BodyStandard: {`"fm":131`, `"fm":3`},
		BodyAthlete:  {`"fm":132`, `"fm":4`},
	} {
		a, b := user, user
		a.BodyType, b.BodyType, b.ID = body, body, 8
		out, err := OverlayRoster(model("WBS04"), base, []RosterUser{a, b}, nil, now)
		if err != nil || len(out) != 2 {
			t.Fatal(out, err)
		}
		for i, w := range want {
			if raw := string(out[i].Raw); w == "" && strings.Contains(raw, `"fm"`) || !strings.Contains(raw, w) {
				t.Errorf("%q entry %d: %s, want %s", body, i, raw, w)
			}
		}
	}
}
