// Package bridgerecord holds the record of a registered bridge and the store errors the bridge tells
// apart, so that the bridge does not import the store that keeps them.
package bridgerecord

import (
	"errors"
	"time"
)

// Errors.
var (
	ErrNotFound  = errors.New("yow: not found")
	ErrLeaseHeld = errors.New("yow: the bridge is already running elsewhere")
)

// Bridge is a registered bridge helper. Only the hash of its credential is kept.
type Bridge struct {
	HelperID, CredentialHash string
	ExpiresAt                time.Time
	Revoked                  bool
	RunID                    string
	RunLeaseUntil            time.Time
}
