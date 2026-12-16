package models

import "strings"

// The families of measurements a source's import can hold. The family is the part of an external id
// before the colon; an id without one (a Withings getmeas group) is of the family FamilyMeas. An
// import reports which families it fetched in full, and a day import removes a stored measurement
// the source no longer returns only when its family was among them.
const (
	FamilyMeas     = "meas"
	FamilyECG      = "ecg"
	FamilyActivity = "activity"
	FamilySleep    = "sleep"
)

// MeasurementFamily is the family of an external id.
func MeasurementFamily(externalID string) string {
	if family, _, ok := strings.Cut(externalID, ":"); ok {
		return family
	}
	return FamilyMeas
}

// ValidFamily reports whether family is one of the families above.
func ValidFamily(family string) bool {
	switch family {
	case FamilyMeas, FamilyECG, FamilyActivity, FamilySleep:
		return true
	}
	return false
}
