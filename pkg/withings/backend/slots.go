package scalebackend

import (
	"errors"
	"regexp"
	"strings"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// SlotInput is one slot an administrator asks for. YOWUserID 0 takes the lowest free number.
type SlotInput struct {
	YOWUserID int
	UserID    int64
	ShortName string
	Screens   string
	// BodyType is scaleproto.BodyStandard, BodyAthlete or empty.
	BodyType  string
	Pacemaker bool
	// ReferenceKg is the weight to recognise the person by until a reading of theirs replaces it;
	// 0 leaves it to their latest weight.
	ReferenceKg float64
}

var shortNameRE = regexp.MustCompile(`^[A-Za-z0-9]{1,3}$`)

// MaxYOWUserID is the biggest id a scale takes for a person (a 31-bit integer).
const MaxYOWUserID = 2147483647

// CheckSlots validates the slots of one scale and returns them as stored: at most
// yowstore.MaxSlots, distinct scale ids, one slot per person, short names of up to three letters
// or digits that are unique on the scale, and screens that the
// model offers. A slot without a number gets the lowest one that is free and not in reserved (the
// numbers of captured people). The user of each slot is checked by the caller (an active member).
func CheckSlots(m devicemodel.Model, deviceID int64, in []SlotInput, reserved ...int) ([]yowstore.Slot, error) {
	return CheckSlotsWithCapture(m, deviceID, in, "", reserved...)
}

// CheckSlotsWithCapture validates choices against the person’s captured base when one is used.
func CheckSlotsWithCapture(m devicemodel.Model, deviceID int64, in []SlotInput, capture string, reserved ...int) ([]yowstore.Slot, error) {
	bases := capturedScreenBases(m, parseCaptured(capture))
	if len(in) > yowstore.MaxSlots {
		return nil, errors.New("A scale has room for at most 8 people.")
	}
	usedID, usedUser, usedShort := map[int]bool{}, map[int64]bool{}, map[string]bool{}
	for _, id := range reserved {
		usedID[id] = true
	}
	for _, s := range in {
		if s.YOWUserID < 0 || s.YOWUserID > MaxYOWUserID {
			return nil, errors.New("A slot number must be between 1 and 2147483647.")
		}
		usedID[s.YOWUserID] = true
	}
	out := make([]yowstore.Slot, 0, len(in))
	next := 1
	seen := map[int]bool{}
	for _, s := range in {
		id := s.YOWUserID
		if id == 0 {
			for usedID[next] {
				next++
			}
			id = next
			usedID[id] = true
		}
		if seen[id] {
			return nil, errors.New("Two people have the same slot number.")
		}
		seen[id] = true
		if usedUser[s.UserID] {
			return nil, errors.New("A person can have only one slot on a scale.")
		}
		usedUser[s.UserID] = true
		short := strings.ToUpper(strings.TrimSpace(s.ShortName))
		if !shortNameRE.MatchString(short) {
			return nil, errors.New("A short name is one to three letters or digits.")
		}
		if usedShort[short] {
			return nil, errors.New("The short name " + short + " is already used by another person on this scale.")
		}
		usedShort[short] = true
		screens, err := checkScreens(m, bases.forSlot(int64(id)), s.Screens)
		if err != nil {
			return nil, err
		}
		if s.BodyType != "" {
			if !m.BodyTypes {
				return nil, errors.New(m.Label + " has no choice of body type.")
			}
			if !scaleproto.ValidBodyType(s.BodyType) {
				return nil, errors.New("The body type is standard or athlete.")
			}
		}
		if s.Pacemaker && !m.Features {
			return nil, errors.New(m.Label + " has no pacemaker feature.")
		}
		slot := yowstore.Slot{DeviceID: deviceID, YOWUserID: id, UserID: s.UserID, ShortName: short, Screens: screens, BodyType: s.BodyType, Pacemaker: s.Pacemaker}
		if s.ReferenceKg != 0 {
			if !(s.ReferenceKg >= 2 && s.ReferenceKg <= 500) {
				return nil, errors.New("A reference weight is between 2 and 500 kg.")
			}
			slot.Reference = Reference(s.ReferenceKg, 0)
		}
		out = append(out, slot)
	}
	return out, nil
}

// checkScreens normalises a screen choice with the rules the scale applies (scaleproto.ScreenChoice):
// the weight screen is first and always there, the others must be ones the model offers. Empty is
// "the model's default". A model with nothing to choose takes no list. ID 2 can also be the
// fixed-weight marker stored by older slot editors, even when a capture uses a different first screen.
func checkScreens(m devicemodel.Model, base, chosen string) (string, error) {
	chosen = strings.ReplaceAll(strings.TrimSpace(chosen), " ", "")
	if chosen == "" {
		return "", nil
	}
	if _, ok := scaleproto.ScreenIDs(chosen); !ok {
		return "", errors.New("The screens are a list of numbers like 2,1,3.")
	}
	if len(m.Screens) == 0 {
		return "", errors.New(m.Label + " has no choice of screens.")
	}
	c, ok := scaleproto.ScreenChoice(base, &chosen, m.Screens)
	if !ok {
		return "", errors.New(m.Label + " has no choice of screens.")
	}
	got, _ := scaleproto.ScreenIDs(chosen)
	for _, id := range got {
		if id != c.Fixed && id != 2 && !contains(c.Shown, id) {
			return "", errors.New("This scale does not offer every screen in the list.")
		}
	}
	return scaleproto.ShownScreens(base, &chosen, m.Screens), nil
}

func contains(ids []int, id int) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}
