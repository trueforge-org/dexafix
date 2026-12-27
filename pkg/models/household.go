package models

import "time"

// The states of a membership of a household.
const (
	HouseholdMemberPending  = "pending"  // invited, has not answered
	HouseholdMemberActive   = "active"   // accepted (or added by an administrator)
	HouseholdMemberDeclined = "declined" // the invitation was refused
)

// Household is a group of users who share devices. A device belongs to at most one.
type Household struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	CreatedBy int64     `json:"created_by"` // the user who made it, who may be gone
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// HouseholdMember is a user's place in a household. An owner looks after the household, its devices
// and the readings taken on them. A household loses its last owner only when that account is deleted.
type HouseholdMember struct {
	HouseholdID int64      `json:"household_id"`
	UserID      int64      `json:"user_id"`
	Owner       bool       `json:"owner"`
	State       string     `json:"state"`
	InvitedBy   *int64     `json:"invited_by,omitempty"`
	InvitedAt   time.Time  `json:"invited_at"`
	AcceptedAt  *time.Time `json:"accepted_at,omitempty"`
}
