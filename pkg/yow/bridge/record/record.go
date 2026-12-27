// Package bridgerecord holds the records of a registered bridge and of an invitation, and the store
// errors the bridge tells apart, so that the bridge does not import the store that keeps them.
package bridgerecord

import (
	"errors"
	"time"
)

// Errors.
var (
	ErrNotFound  = errors.New("yow: not found")
	ErrLeaseHeld = errors.New("yow: the bridge is already running elsewhere")
	ErrLive      = errors.New("yow: the user has a bridge for the household that is connected")
)

// The kinds of a bridge: whose program it is. It decides the door a credential works on and who makes
// the firmware image.
const (
	KindYOW     = "yow"     // YOW's Python bridge, on the gateway
	KindDexaFix = "dexafix" // our own program, on the main server
)

// Bridge is a registered bridge helper. Only the hash of its credential is kept. It belongs to the
// user who paired it, for one household (0: none); a user has one for each.
type Bridge struct {
	HelperID, CredentialHash string
	UserID, HouseholdID      int64
	// Kind is KindYOW or KindDexaFix; empty is KindYOW.
	Kind string
	// SessionHash is the hash of the session that made the invitation the bridge was paired with.
	SessionHash          string
	CreatedAt, ExpiresAt time.Time
	Revoked              bool
	RunID                string
	RunLeaseUntil        time.Time
}

// Connected reports whether the bridge has a run lease that is still live.
func (b Bridge) Connected(now time.Time) bool {
	return !b.Revoked && b.ExpiresAt.After(now) && b.RunID != "" && b.RunLeaseUntil.After(now)
}

// Invitation lets a bridge pair for a user and a household. Only the hash of its token is kept.
type Invitation struct {
	TokenHash           string
	UserID, HouseholdID int64
	// Kind is the bridge it is for: KindYOW or KindDexaFix; empty is KindYOW.
	Kind string
	// SessionHash is the hash of the session that asked for it.
	SessionHash string
	// Challenge, when not empty, is what the verifier of an exchange must answer (bridgeapi.Challenge).
	Challenge string
	ExpiresAt time.Time
}
