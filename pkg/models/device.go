package models

import "time"

// Device is a device a source (Withings) says the user has linked. Measurements point to it by
// source and ExternalID (the same id as Measurement.Device.ID). A source reports only the devices
// that are linked now, so a device stays in DexaFix after it is unlinked, with its LastSeen date.
type Device struct {
	ID         int64  `json:"id"`
	UserID     int64  `json:"user_id"`
	Source     string `json:"source"`
	ExternalID string `json:"external_id"`
	// Type is the category the source gives ("Scale", "Activity Tracker", "Blood Pressure Monitor"),
	// Model its name ("Body Scan") and ModelID its number.
	Type    string `json:"type,omitempty"`
	Model   string `json:"model,omitempty"`
	ModelID *int   `json:"model_id,omitempty"`
	// Battery is "high", "medium" or "low". Firmware is only given to some applications.
	Battery  string `json:"battery,omitempty"`
	Firmware string `json:"firmware,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	// FirstSession and LastSession are when the device first and last connected to the source.
	FirstSession *time.Time `json:"first_session,omitempty"`
	LastSession  *time.Time `json:"last_session,omitempty"`
	// LastSeen is the last import that listed the device.
	LastSeen  time.Time `json:"last_seen"`
	CreatedAt time.Time `json:"created_at"`
}
