package scaleproto

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// MaxRosterUsers is the most people a scale holds.
const MaxRosterUsers = 8

// ErrBirthDate is returned for a birth date that is not YYYY-MM-DD.
var ErrBirthDate = errors.New("invalid birth date")

// BirthTime is a birth date ("YYYY-MM-DD") as Unix seconds at 00:00 UTC.
func BirthTime(date string) (int64, error) {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 0, ErrBirthDate
	}
	return t.Unix(), nil
}

// AgeFromBirthDate is the age in years, to one decimal, on the UTC day of now: the days since the
// birth divided by 365.2425, rounded half up.
//
// yow:mirror server/ts/scale_api.ts#ageFromDOB
func AgeFromBirthDate(born int64, now time.Time) float64 {
	y, mo, d := now.UTC().Date()
	midnight := time.Date(y, mo, d, 0, 0, 0, 0, time.UTC).Unix()
	return math.Floor(float64(midnight-born)/86400/365.2425*10+0.5) / 10
}

// RosterUser is a person on a scale, as the backend knows them.
type RosterUser struct {
	// ID is the number of the slot, stable for the person on this scale.
	ID        int64
	ShortName string
	Name      string
	HeightCM  float64
	Sex       int
	// NoSex marks a profile without a sex; Sex then says nothing.
	NoSex bool
	// Birth is "YYYY-MM-DD", or empty to use AgeYears.
	Birth    string
	AgeYears float64
	// ReferenceKg and ReferenceAt (Unix seconds; 0 for none) are the weight the scale recognises the
	// person by, and when it was measured. CreatedAt is used when there is no reference time.
	ReferenceKg float64
	ReferenceAt int64
	CreatedAt   int64
	// CS is the screen list for models without a local roster (the captured base, or "2").
	CS string
	// BodyType is BodyStandard, BodyAthlete or empty (no choice); only a model with BodyTypes uses it.
	BodyType string
	// Pacemaker is the person's pacemaker feature setting.
	Pacemaker bool
}

// Missing names what the profile lacks for a scale to be told about the person ("height, birth date
// and weight"), or "" when it is complete. A scale takes a zero as a real height, age or weight, so
// somebody with a gap is not sent. YOW has no such case: its profile form requires all of them.
func (u RosterUser) Missing(now time.Time) string {
	var gaps []string
	if u.HeightCM <= 0 {
		gaps = append(gaps, "height")
	}
	age := u.AgeYears
	if u.Birth != "" {
		age = 0
		if born, err := BirthTime(u.Birth); err == nil {
			age = AgeFromBirthDate(born, now)
		}
	}
	if age <= 0 {
		gaps = append(gaps, "birth date")
	}
	if u.NoSex {
		gaps = append(gaps, "sex")
	}
	if u.ReferenceKg <= 0 {
		gaps = append(gaps, "weight")
	}
	if n := len(gaps); n > 1 {
		return strings.Join(gaps[:n-1], ", ") + " and " + gaps[n-1]
	}
	return strings.Join(gaps, "")
}

// RosterEntry is one person of "sp.users". It marshals in the order of the design: id, sn, fn, ht,
// agt, sx, wt, cr, fm, att, ft, cs, bd.
type RosterEntry struct {
	ID  int64
	SN  string
	FN  string
	HT  float64 // metres
	AGT float64
	SX  int
	WT  float64
	CR  int64
	FM  int
	ATT int
	// FT sends "ft":[] (models that lay local people over a captured list).
	FT bool
	CS string
	// BD is the birth date in Unix seconds (WBS04); nil leaves it out.
	BD *int64
	// Raw is the whole entry as a JSON object, for a person of a captured roster; it replaces the
	// fields above, of which only ID and CS are then set.
	Raw json.RawMessage
}

func num(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "0"
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// MarshalJSON writes the compact ASCII form of the entry.
func (e RosterEntry) MarshalJSON() ([]byte, error) {
	if e.Raw != nil {
		return e.Raw, nil
	}
	var b strings.Builder
	b.WriteString(`{"id":` + strconv.FormatInt(e.ID, 10))
	b.WriteString(`,"sn":` + jsonString(e.SN))
	b.WriteString(`,"fn":` + jsonString(e.FN))
	b.WriteString(`,"ht":` + num(e.HT))
	b.WriteString(`,"agt":` + num(e.AGT))
	b.WriteString(`,"sx":` + strconv.Itoa(e.SX))
	b.WriteString(`,"wt":` + num(e.WT))
	b.WriteString(`,"cr":` + strconv.FormatInt(e.CR, 10))
	b.WriteString(`,"fm":` + strconv.Itoa(e.FM))
	b.WriteString(`,"att":` + strconv.Itoa(e.ATT))
	if e.FT {
		b.WriteString(`,"ft":[]`)
	}
	b.WriteString(`,"cs":` + jsonString(e.CS))
	if e.BD != nil {
		b.WriteString(`,"bd":` + strconv.FormatInt(*e.BD, 10))
	}
	b.WriteString("}")
	return []byte(b.String()), nil
}

// foldName keeps what NFKD decomposition leaves of the name as printable ASCII, at most 16 bytes,
// and falls back to the short name when nothing is left.
func foldName(name, short string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 0x20 && r <= 0x7e:
			b.WriteRune(r)
		case r >= 0x80:
			b.WriteString(foldTable[r])
		}
	}
	out := b.String()
	if len(out) > 16 {
		out = out[:16]
	}
	if out == "" {
		return short
	}
	return out
}

// NewRosterEntry builds the roster entry of one person for a model, from what the backend holds.
// For a local roster (WBS13, WBS05, WBS05S) the short name is upper case, the name is folded to
// ASCII (16 bytes at most) and the screens are "2", or "2,1" (Body+) or "2,1,3" when the person's
// age, height and reference weight allow body composition. For the other models the name and the
// screens (u.CS, default "2") are kept as given. fm is 3 (131 on the WBS04), att 0, ft [] where the
// model appends local people and bd the birth date on the WBS04.
//
// yow:mirror server/ts/scale_api.ts#rosterEntries
func NewRosterEntry(m devicemodel.Model, u RosterUser, now time.Time) (RosterEntry, error) {
	age := u.AgeYears
	var born int64
	hasBirth := u.Birth != ""
	if hasBirth {
		var err error
		if born, err = BirthTime(u.Birth); err != nil {
			return RosterEntry{}, err
		}
		age = AgeFromBirthDate(born, now)
	}
	cr := u.ReferenceAt
	if cr == 0 {
		cr = u.CreatedAt
	}
	e := RosterEntry{
		ID: u.ID, SN: u.ShortName, FN: u.Name, HT: u.HeightCM / 100, AGT: age, SX: u.Sex, WT: u.ReferenceKg,
		CR: cr, FM: m.RosterFeatureMask, FT: m.AppendsLocalUsers, CS: u.CS,
	}
	if m.LocalRoster {
		e.SN = strings.ToUpper(u.ShortName)
		e.FN = foldName(u.Name, u.ShortName)
		composition := compositionEligible(age, u)
		switch {
		case !composition:
			e.CS = "2"
		case devicemodel.IsBodyPlus(m.Name):
			e.CS = "2,1"
		default:
			e.CS = "2,1,3"
		}
		if len(m.Screens) != 0 && u.CS != "" && (composition || !m.CompositionNeedsScreen) {
			e.CS = ShownScreens(e.CS, &u.CS, m.Screens)
		}
	} else if e.CS == "" {
		e.CS = "2"
	}
	if m.BodyTypes {
		e.FM = bodyTypeMask(e.FM, u.BodyType)
	}
	if m.SendsBirthDate && hasBirth {
		e.BD = &born
	}
	return e, nil
}

// CompositionEligible reports whether the local roster allows composition for the person.
func CompositionEligible(u RosterUser, now time.Time) bool {
	age := u.AgeYears
	if u.Birth != "" {
		born, err := BirthTime(u.Birth)
		if err != nil {
			return false
		}
		age = AgeFromBirthDate(born, now)
	}
	return compositionEligible(age, u)
}

func compositionEligible(age float64, u RosterUser) bool {
	return age >= 18 && age <= 99 && u.HeightCM >= 90 && u.HeightCM <= 249 && u.ReferenceKg >= 29 && u.ReferenceKg <= 270
}
