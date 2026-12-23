package scaleproto

// The body types a person can have on a model that computes body fat by them (Model.BodyTypes).
// The empty type leaves the "fm" of the entry as it would be without a choice.
const (
	BodyStandard = "standard"
	BodyAthlete  = "athlete"
)

// bodyMethods is the calculation of each body type, the low seven bits of "fm"
// (models.FatMethodOf).
var bodyMethods = map[string]int{BodyStandard: 3, BodyAthlete: 4}

// ValidBodyType reports whether t is a body type.
func ValidBodyType(t string) bool { return bodyMethods[t] != 0 }

// bodyTypeMask is the roster "fm" for a body type: the calculation sits in the low seven bits, and
// the rest of the value stays as the scale got it before. An unknown or empty type changes nothing.
//
// yow:mirror server/ts/body_type.ts#bodyTypeMask
func bodyTypeMask(fm int, t string) int {
	if !ValidBodyType(t) {
		return fm
	}
	return fm&^0x7f | bodyMethods[t]
}
