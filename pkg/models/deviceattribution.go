package models

import "time"

// DeviceReading is a scale reading taken on a shared device, as an owner of its household sees it.
// MovedFrom is the user the reading was moved away from (0: it was never moved), so that it can be
// moved back.
type DeviceReading struct {
	ScaleReading
	MovedFrom int64 `json:"moved_from,omitempty"`
}

// UnattributedGroup is one weigh-in group of a shared device that no user owns yet: the reading (when
// the group has a weight), the other measurements of the group, and why it is not anybody's.
type UnattributedGroup struct {
	Reading      *ScaleReading `json:"reading,omitempty"`
	Measurements []Measurement `json:"measurements,omitempty"`
	// Series are the signals recorded with the measurements (the channels of an ECG).
	Series []Series `json:"series,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

// UnattributedReading is a stored UnattributedGroup. ScaleRef is the device reference, never a
// person. UntrustedTime marks a group whose time the device could not vouch for.
type UnattributedReading struct {
	ID            int64             `json:"id"`
	ScaleRef      string            `json:"scale_ref"`
	MeasuredAt    time.Time         `json:"measured_at"`
	UntrustedTime bool              `json:"untrusted_time,omitempty"`
	CreatedAt     time.Time         `json:"created_at"`
	Group         UnattributedGroup `json:"group"`
}
