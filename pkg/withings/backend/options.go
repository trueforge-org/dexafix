package scalebackend

import (
	"context"
	"encoding/json"
	"math"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// ValidSetup checks the editor's range. Captured values are not overrides and keep their original semantics.
func ValidSetup(v devicemodel.SetupSettings) bool {
	return (v.IMT == 0 || v.IMT == 1) && v.F >= 0 && v.F <= math.MaxInt32 && v.G >= 97600 && v.G <= 98400
}

// EffectiveSetup returns the values and their provenance using the same rules as a session.
func EffectiveSetup(m devicemodel.Model, sc yowstore.Scale) (*devicemodel.SetupSettings, string) {
	return effectiveSetup(m, parseCaptured(sc.Captured), sc.SetupSettings)
}

func effectiveSetup(m devicemodel.Model, capt captured, override string) (*devicemodel.SetupSettings, string) {
	if m.SetupSettings == nil {
		return nil, ""
	}
	var v devicemodel.SetupSettings
	if override != "" && json.Unmarshal([]byte(override), &v) == nil && ValidSetup(v) {
		return &v, "Set here"
	}
	v2 := capt.setup(m)
	if v2 == nil {
		return nil, "Capture incomplete; no setup values are sent"
	}
	if v2 == m.SetupSettings {
		return v2, "Model default"
	}
	return v2, "Captured from Withings"
}

type screenBases struct {
	first string
	byID  map[int64]string
}

func capturedScreenBases(m devicemodel.Model, c captured) screenBases {
	b := screenBases{first: "2", byID: map[int64]string{}}
	if m.LocalRoster || len(m.Screens) == 0 {
		return b
	}
	var people []struct {
		ID int64  `json:"id"`
		CS string `json:"cs"`
	}
	if json.Unmarshal(c.Roster, &people) == nil {
		for i, p := range people {
			if ids, ok := scaleproto.ScreenIDs(p.CS); ok && len(ids) != 0 {
				b.byID[p.ID] = p.CS
				if i == 0 {
					b.first = p.CS
				}
			}
		}
	}
	return b
}

func (b screenBases) forSlot(id int64) string {
	if cs, ok := b.byID[id]; ok {
		return cs
	}
	return b.first
}

// SlotConfiguration includes the proposed editor choice and the screens actually sent in the roster.
type SlotConfiguration struct {
	Choice    *scaleproto.Choice
	Locked    bool
	Stored    string
	Pacemaker bool
	Screens   []int
	BodyType  string
	Features  []int
}

// SlotConfigurations previews the next configuration without learning or writing a reference weight.
func (s *Service) SlotConfigurations(ctx context.Context, sc yowstore.Scale, m devicemodel.Model) (scaleproto.Choice, map[int64]SlotConfiguration, error) {
	capt := parseCaptured(sc.Captured)
	bases := capturedScreenBases(m, capt)
	first := bases.first
	if m.LocalRoster {
		first = "2,1,3"
		if devicemodel.IsBodyPlus(m.Name) {
			first = "2,1"
		}
	}
	newChoice, _ := scaleproto.ScreenChoice(first, nil, m.Screens)
	active, err := s.activeSlots(ctx, sc.DeviceID)
	if err != nil {
		return newChoice, nil, err
	}
	now := s.c.Clock()
	users := make([]scaleproto.RosterUser, 0, len(active))
	for _, a := range active {
		if a.slot.Reference == "" {
			kg, at, ok, err := s.c.Readings.LatestWeight(ctx, a.member.UserID)
			if ok && err == nil {
				a.slot.Reference = Reference(kg, at.Unix())
			}
		}
		users = append(users, rosterUser(a, 0))
	}
	entries, err := entriesFor(m, capt, users, now)
	if err != nil {
		return newChoice, nil, err
	}
	sent := make(map[int64]scaleproto.RosterEntry, len(entries))
	if m.SendsRoster(len(capt.Roster) > 0 && len(entries) > 0) {
		for _, e := range entries {
			sent[e.ID] = e
		}
	}
	out := make(map[int64]SlotConfiguration, len(users))
	for i, u := range users {
		p := SlotConfiguration{Stored: u.CS, Pacemaker: u.Pacemaker}
		if len(m.Screens) > 0 {
			base := bases.forSlot(u.ID)
			p.Locked = m.CompositionNeedsScreen && !scaleproto.CompositionEligible(u, now)
			var chosen *string
			if u.CS != "" && !p.Locked {
				chosen = &u.CS
			}
			if m.LocalRoster {
				base = first
				if !scaleproto.CompositionEligible(u, now) {
					base = "2"
				}
			}
			if c, ok := scaleproto.ScreenChoice(base, chosen, m.Screens); ok {
				p.Choice = &c
			}
		}
		if e, ok := sent[u.ID]; ok {
			p.Screens, _ = scaleproto.ScreenIDs(e.CS)
			if m.BodyTypes {
				fm := e.FM
				if e.Raw != nil {
					var raw struct {
						FM int `json:"fm"`
					}
					_ = json.Unmarshal(e.Raw, &raw)
					fm = raw.FM
				}
				switch fm & 0x7f {
				case 3:
					p.BodyType = scaleproto.BodyStandard
				case 4:
					p.BodyType = scaleproto.BodyAthlete
				}
			}
		}
		if m.Features {
			p.Features = scaleproto.FeatureIDs(u)
		}
		out[active[i].slot.UserID] = p
	}
	return newChoice, out, nil
}
