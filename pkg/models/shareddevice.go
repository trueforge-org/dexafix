package models

import "time"

// The states of a membership of a shared device.
const (
	DeviceMemberPending  = "pending"  // invited, has not answered
	DeviceMemberActive   = "active"   // accepted (or added by an administrator)
	DeviceMemberDeclined = "declined" // the invitation was refused
)

// SharedDevice is a device used by several people of a household, such as a scale. What is specific
// to one kind of device (its address, its secret, its protocol) is kept by the code of that kind,
// keyed by this id.
type SharedDevice struct {
	ID           int64      `json:"id"`
	Kind         string     `json:"kind"`
	Label        string     `json:"label"`
	TimeZone     string     `json:"time_zone"` // IANA name, or empty
	Enabled      bool       `json:"enabled"`
	BatteryLevel *int       `json:"battery_level,omitempty"` // last reported
	LastSeenAt   *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	HouseholdID  int64      `json:"household_id,omitempty"` // the household it is bound to, 0 for none
}

// DeviceMember is a user's place on a shared device. A device owner can look after the readings
// taken on the device; there is always one while the device has active members.
type DeviceMember struct {
	DeviceID   int64      `json:"device_id"`
	UserID     int64      `json:"user_id"`
	Owner      bool       `json:"owner"`
	State      string     `json:"state"`
	InvitedBy  *int64     `json:"invited_by,omitempty"`
	InvitedAt  time.Time  `json:"invited_at"`
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
}

// UnattributedRef points at a group of readings the body service holds for a device because nobody
// owns them yet. It carries no body data: only the id the body service gave it, the device, the time
// and the users the device named as possible owners.
type UnattributedRef struct {
	ID         int64     `json:"id"`
	DeviceID   int64     `json:"device_id"`
	MeasuredAt time.Time `json:"measured_at"`
	CreatedAt  time.Time `json:"created_at"`
	Candidates []int64   `json:"candidates"`
}

// RelayMessage is one message of a relay between a browser and a helper on another process. Channel
// is an opaque id and Direction says which way it travels; Payload is private to the two ends.
type RelayMessage struct {
	ID        int64     `json:"id"`
	Channel   string    `json:"channel"`
	Direction string    `json:"direction"`
	CreatedAt time.Time `json:"created_at"`
	Payload   string    `json:"payload"`
}

// DeviceNotice is something a user is told about a shared device ("Alex moved a reading to you").
type DeviceNotice struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	DeviceID    int64      `json:"device_id"`              // 0 for a notice about no device
	HouseholdID int64      `json:"household_id,omitempty"` // 0 for a notice about no household
	Kind        string     `json:"kind"`
	Text        string     `json:"text"`
	CreatedAt   time.Time  `json:"created_at"`
	ReadAt      *time.Time `json:"read_at,omitempty"`
}

// DeviceMove records a reading moved from one user to another, so that it can be moved back.
type DeviceMove struct {
	ID        int64      `json:"id"`
	DeviceID  int64      `json:"device_id"`
	ReadingID int64      `json:"reading_id"` // the id in the body service, after the move
	FromUser  int64      `json:"from_user"`
	ToUser    int64      `json:"to_user"`
	ByUser    int64      `json:"by_user"`
	At        time.Time  `json:"at"`
	UndoneAt  *time.Time `json:"undone_at,omitempty"`
}
