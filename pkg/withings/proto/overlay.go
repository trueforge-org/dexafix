package scaleproto

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// ErrBaseline is returned for a captured roster that cannot be read.
var ErrBaseline = errors.New("invalid roster baseline")

// member is one field of a JSON object, in the order it was sent.
type member struct {
	key   string
	value json.RawMessage
}

// object reads a JSON object and keeps the order of its fields.
func object(raw []byte) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, ErrBaseline
	}
	var out []member
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, ErrBaseline
		}
		m := member{key: t.(string)} // inside an object a token before a value is a key
		if err := dec.Decode(&m.value); err != nil {
			return nil, ErrBaseline
		}
		out = append(out, m)
	}
	return out, nil
}

// set replaces a field, or appends it.
func set(obj []member, key string, value any) []member {
	v := json.RawMessage(asciiJSON(value))
	if i := slices.IndexFunc(obj, func(m member) bool { return m.key == key }); i >= 0 {
		obj[i].value = v
		return obj
	}
	return append(obj, member{key, v})
}

func render(obj []member) json.RawMessage {
	b := []byte{'{'}
	for i, m := range obj {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(append(append(b, asciiJSON(m.key)...), ':'), m.value...)
	}
	return append(b, '}')
}

// screensFor is a person's screen list on top of base, by their choice on a model that offers one.
func screensFor(m devicemodel.Model, base, chosen string) string {
	if chosen == "" || len(m.Screens) == 0 {
		return base
	}
	return ShownScreens(base, &chosen, m.Screens)
}

// entryFor is NewRosterEntry, with the age as unknown when the birth date does not parse.
func entryFor(m devicemodel.Model, u RosterUser, now time.Time) RosterEntry {
	e, err := NewRosterEntry(m, u, now)
	if err != nil {
		u.Birth = ""
		e, _ = NewRosterEntry(m, u, now)
	}
	return e
}

// OverlayRoster lays our people over the roster captured from Withings, for the models that keep
// one (WBS04, WBS06, WS-30, WS-50). A captured person whose id is the number of one of users gets
// that person's fields; one whose id is in left (no longer on the scale) is left out; every other
// one is sent as captured. The WBS04 and WBS06 also receive the users that are not captured and
// whose profile is complete (RosterUser.Missing), up to eight people in all. CS of a user is their
// screen choice.
//
// yow:mirror server/ts/scale_api.ts#rosterEntries
func OverlayRoster(m devicemodel.Model, baseline []byte, users []RosterUser, left []int64, now time.Time) ([]RosterEntry, error) {
	var list []json.RawMessage
	if err := json.Unmarshal(baseline, &list); err != nil || len(list) > MaxRosterUsers {
		return nil, ErrBaseline
	}
	byID := make(map[int64]RosterUser, len(users))
	for _, u := range users {
		byID[u.ID] = u
	}
	listed := map[int64]bool{}
	first := "2"
	out := make([]RosterEntry, 0, MaxRosterUsers)
	for i, raw := range list {
		var seed struct {
			ID int64           `json:"id"`
			CS *string         `json:"cs"`
			FM json.RawMessage `json:"fm"`
		}
		fields, err := object(raw)
		if err != nil || json.Unmarshal(raw, &seed) != nil || listed[seed.ID] {
			return nil, ErrBaseline
		}
		listed[seed.ID] = true
		var cs string
		if seed.CS != nil {
			cs = *seed.CS
			if i == 0 {
				first = cs
			}
		}
		u, ours := byID[seed.ID]
		if !ours {
			if !slices.Contains(left, seed.ID) {
				out = append(out, RosterEntry{ID: seed.ID, CS: cs, Raw: raw})
			}
			continue
		}
		e := entryFor(m, u, now)
		fields = set(set(set(fields, "id", e.ID), "sn", e.SN), "fn", e.FN)
		if u.HeightCM > 0 {
			fields = set(fields, "ht", e.HT)
		}
		if e.AGT > 0 {
			fields = set(fields, "agt", e.AGT)
		}
		if !u.NoSex {
			fields = set(fields, "sx", e.SX)
		}
		if u.ReferenceKg > 0 {
			fields = set(fields, "wt", e.WT)
		}
		if u.ReferenceAt > 0 {
			fields = set(fields, "cr", e.CR)
		}
		if e.BD != nil {
			fields = set(fields, "bd", *e.BD)
		}
		if m.BodyTypes && ValidBodyType(u.BodyType) {
			fm, _ := strconv.Atoi(string(seed.FM)) // none or not a number: 0
			fields = set(fields, "fm", bodyTypeMask(fm, u.BodyType))
		}
		if shown := screensFor(m, cs, u.CS); shown != cs {
			cs = shown
			fields = set(fields, "cs", cs)
		}
		out = append(out, RosterEntry{ID: e.ID, CS: cs, Raw: render(fields)})
	}
	if !m.AppendsLocalUsers {
		return out, nil
	}
	for _, u := range users {
		if listed[u.ID] || len(out) >= MaxRosterUsers || u.Missing(now) != "" {
			continue
		}
		u.CS = screensFor(m, first, u.CS)
		out = append(out, entryFor(m, u, now))
	}
	return out, nil
}
