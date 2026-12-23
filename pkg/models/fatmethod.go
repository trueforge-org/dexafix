package models

import "encoding/json"

// FatMethod names the body-fat calculation that an "fm" number stands for, as Withings sends it with
// each value and as a scale takes it for each person in its roster. The low seven bits choose the
// calculation; the top bit changes nothing (131 is 3). The names come from reading the WS-50 stock
// firmware (YOW pull request 70); YourOwnWeigh uses 3 and 4 as the standard and athlete body type.
// On a scale only 3 is confirmed on hardware; that the cloud API's "fm" is this same code was
// confirmed by the user of DexaFix (see docs/developer/09-withings-api-notes.md).
type FatMethod string

const (
	// FatMethodNone: no body fat is calculated (0, 1, 2, 6).
	FatMethodNone FatMethod = "none"
	// FatMethodStandard: the standard calculation (3, and 7, 8 and 127, which the firmware treats alike).
	FatMethodStandard FatMethod = "standard"
	// FatMethodAthlete: the athlete calculation (4).
	FatMethodAthlete FatMethod = "athlete"
	// FatMethodStandardPlus5: the standard calculation plus 5 percentage points (5).
	FatMethodStandardPlus5 FatMethod = "standard_plus_5"
)

// FatMethodOf is the calculation of an fm number; "" for a number that nothing is known about.
func FatMethodOf(fm int) FatMethod {
	if fm < 0 {
		return ""
	}
	switch fm & 0x7f {
	case 0, 1, 2, 6:
		return FatMethodNone
	case 3, 7, 8, 127:
		return FatMethodStandard
	case 4:
		return FatMethodAthlete
	case 5:
		return FatMethodStandardPlus5
	}
	return ""
}

// FatMethod is the calculation of the value's FM, "" when there is none or it is not known.
func (m ValueMeta) FatMethod() FatMethod {
	if m.FM == nil {
		return ""
	}
	return FatMethodOf(*m.FM)
}

// ApplyFatMethod sets the athlete mode of an imported reading from its fat method: athlete is
// athlete mode, the standard methods (also with 5 points added) are not. A reading a person gave an
// athlete mode (AthleteSet), one they typed in or posted under another source, and one without a
// known method keep what they have.
func (r *ScaleReading) ApplyFatMethod() {
	if r.AthleteSet || !WithingsFamily(r.Source) || r.Meta == nil {
		return
	}
	switch r.Meta.FatMethod() {
	case FatMethodAthlete:
		r.AthleteMode = true
	case FatMethodStandard, FatMethodStandardPlus5:
		r.AthleteMode = false
	}
}

// StandardPlus5 says that the scale added 5 points to the body fat of an imported reading, which the
// estimates keep apart from the standard method.
func (r ScaleReading) StandardPlus5() bool {
	return WithingsFamily(r.Source) && r.Meta != nil && r.Meta.FatMethod() == FatMethodStandardPlus5
}

// derivedField takes a member that MarshalJSON writes from another one: it is read and dropped, so
// that it can never disagree with its source, and so that strict decoders accept what was written.
type derivedField struct{}

func (*derivedField) UnmarshalJSON([]byte) error { return nil }

// MarshalJSON adds "fat_method", the name of FM, wherever a value's metadata is written: the API,
// the export and the stored documents. Metadata stored before this carries it from the next read on,
// because it is worked out from "fm".
func (m ValueMeta) MarshalJSON() ([]byte, error) {
	type plain ValueMeta
	return json.Marshal(struct {
		plain
		FatMethod FatMethod `json:"fat_method,omitempty"`
	}{plain(m), m.FatMethod()}) // the outer "fat_method" hides plain's
}
