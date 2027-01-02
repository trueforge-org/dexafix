package scalebackend

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// reference is the sealed yow_slots.reference: the recognition weight and when it was measured.
type reference struct {
	KG float64 `json:"kg"`
	At int64   `json:"at"`
}

// activeSlot is a slot of a member who is active now.
type activeSlot struct {
	slot   yowstore.Slot
	member Member
}

// activeSlots lists the slots of the device whose person is an active member (design 6.3: a slot
// exists only for an active member; a stale one is ignored here, not trusted).
func (s *Service) activeSlots(ctx context.Context, deviceID int64) ([]activeSlot, error) {
	slots, err := s.c.Store.ListSlots(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	members, err := s.c.Members.Active(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	byUser := make(map[int64]Member, len(members))
	for _, m := range members {
		byUser[m.UserID] = m
	}
	var out []activeSlot
	for _, sl := range slots {
		if m, ok := byUser[sl.UserID]; ok {
			out = append(out, activeSlot{sl, m})
		}
	}
	return out, nil
}

// rosterUsers returns the people of a device and the numbers of all its slots, from the cache for
// RosterCacheTTL.
func (s *Service) rosterUsers(ctx context.Context, dev Device, now time.Time) (rosterEntry, error) {
	s.mu.Lock()
	e, ok := s.roster[dev.ID]
	s.mu.Unlock()
	if ok && now.Sub(e.at) < RosterCacheTTL && !now.Before(e.at) {
		return e, nil
	}
	active, err := s.activeSlots(ctx, dev.ID)
	if err != nil {
		return rosterEntry{}, err
	}
	users := make([]scaleproto.RosterUser, 0, len(active))
	for _, a := range active {
		if a.slot.Reference == "" { // a slot that was saved before the person had a weight
			a.slot.Reference = s.learnReference(ctx, dev.ID, a.slot.YOWUserID, a.member.UserID)
		}
		users = append(users, rosterUser(a, dev.CreatedAt.Unix()))
	}
	e = rosterEntry{at: now, users: users}
	s.mu.Lock()
	s.roster[dev.ID] = e
	s.mu.Unlock()
	return e, nil
}

// rosterUser is the person of a slot; createdAt stands in for a weight without a time.
func rosterUser(a activeSlot, createdAt int64) scaleproto.RosterUser {
	u := scaleproto.RosterUser{
		ID: int64(a.slot.YOWUserID), ShortName: a.slot.ShortName, Name: a.member.Name, HeightCM: a.member.HeightCM,
		Sex: a.member.Sex, NoSex: a.member.NoSex, Birth: a.member.Birth, CS: a.slot.Screens, BodyType: a.slot.BodyType, Pacemaker: a.slot.Pacemaker,
	}
	var ref reference
	if a.slot.Reference != "" && json.Unmarshal([]byte(a.slot.Reference), &ref) == nil && ref.KG > 0 {
		u.ReferenceKg, u.ReferenceAt, u.CreatedAt = ref.KG, ref.At, createdAt // no time: the device is the best guess
	}
	return u
}

// LeftOut lists the people with a slot on the scale who are not sent to it because their profile is
// incomplete, by user, with what is missing. A person captured from Withings is always sent, with the
// captured values where ours are missing. It stores nothing, and a weight that cannot be read now is
// not reported as missing.
func (s *Service) LeftOut(ctx context.Context, deviceID int64) (map[int64]string, error) {
	sc, err := s.c.Store.ScaleByDevice(ctx, deviceID)
	if errors.Is(err, yowstore.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	model, _ := devicemodel.Lookup(sc.Model) // enrolment only stores a known model
	captured := map[int]bool{}
	if !model.LocalRoster {
		for _, p := range CapturedPeople(sc.Captured) {
			captured[int(p.ID)] = true
		}
	}
	active, err := s.activeSlots(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	out, now := map[int64]string{}, s.c.Clock()
	for _, a := range active {
		if captured[a.slot.YOWUserID] {
			continue
		}
		unknown := false
		if a.slot.Reference == "" {
			kg, at, ok, err := s.c.Readings.LatestWeight(ctx, a.member.UserID)
			unknown = err != nil
			if ok && err == nil {
				a.slot.Reference = Reference(kg, at.Unix())
			}
		}
		u := rosterUser(a, 0)
		if unknown {
			u.ReferenceKg = 1
		}
		if missing := u.Missing(now); missing != "" {
			out[a.member.UserID] = missing
		}
	}
	return out, nil
}

// rosterEntries is the "sp.users" list of a scale for its model: our people, laid over the roster
// captured from Withings where the model has one. Somebody with an incomplete profile is left out
// (scaleproto.RosterUser.Missing).
func (s *Service) rosterEntries(ctx context.Context, sc *sessionCtx, now time.Time) ([]scaleproto.RosterEntry, error) {
	r, err := s.rosterUsers(ctx, sc.dev, now)
	if err != nil {
		return nil, err
	}
	return entriesFor(sc.model, sc.captured, r.users, now)
}

func entriesFor(m devicemodel.Model, capt captured, users []scaleproto.RosterUser, now time.Time) ([]scaleproto.RosterEntry, error) {
	if !m.LocalRoster && len(capt.Roster) > 0 {
		return scaleproto.OverlayRoster(m, capt.Roster, users, capt.Left, now)
	}
	out := make([]scaleproto.RosterEntry, 0, len(users))
	for _, u := range users {
		if u.Missing(now) != "" {
			continue
		}
		e, _ := scaleproto.NewRosterEntry(m, u, now) // its only error is a birth date that does not parse, which is a gap
		out = append(out, e)
	}
	return out, nil
}

// Reference is the value of yow_slots.reference for a weight and when it was measured (0: typed in,
// so that any reading replaces it).
func Reference(kg float64, at int64) string {
	b, _ := json.Marshal(reference{KG: kg, At: at}) // two numbers always marshal
	return string(b)
}

// RefreshReference recomputes the recognition weight of a member from the body service's latest
// trusted weight, after readings were added, claimed or moved (design 6.5). Failures are only
// logged: the login keeps working with the old value.
func (s *Service) RefreshReference(ctx context.Context, deviceID int64, yowUserID int, userID int64) {
	if s.learnReference(ctx, deviceID, yowUserID, userID) != "" {
		s.InvalidateRoster(deviceID)
	}
}

// learnReference stores the member's latest weight in their slot and returns it, or "" when there is
// none or it could not be read or stored.
func (s *Service) learnReference(ctx context.Context, deviceID int64, yowUserID int, userID int64) string {
	kg, at, ok, err := s.c.Readings.LatestWeight(ctx, userID)
	if err != nil || !ok {
		return ""
	}
	v := Reference(kg, at.Unix())
	if err := s.c.Store.UpdateReference(ctx, deviceID, yowUserID, v); err != nil {
		return ""
	}
	return v
}
