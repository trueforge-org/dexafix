package models

import "time"

// The states of a Share.
const (
	SharePending  = "pending"
	ShareActive   = "active"
	ShareDeclined = "declined"
)

// Share is health metrics that OwnerID lets one other person read, named by their e-mail address.
type Share struct {
	ID      int64
	OwnerID int64
	// RecipientID is the account that accepted it, 0 before that.
	RecipientID int64
	Email       string
	State       string
	Metrics     []string   // keys of ShareMetrics
	Since       *time.Time // the first day that is shared (a date, midnight UTC); nil is everything
	EndsAt      *time.Time // when an accepted share stops; nil is when it is revoked
	CreatedAt   time.Time
	ExpiresAt   time.Time // when a pending one lapses
	AnsweredAt  *time.Time
	ViewedAt    *time.Time // when the recipient last looked
	SignedUpAt  *time.Time // when the link was used to make an account
}

// Expired says whether nobody answered in time.
func (s Share) Expired(now time.Time) bool { return s.State == SharePending && !s.ExpiresAt.After(now) }

// Ended says whether the end date has passed.
func (s Share) Ended(now time.Time) bool { return s.EndsAt != nil && !s.EndsAt.After(now) }

// Has says whether the metric is shared.
func (s Share) Has(key string) bool {
	for _, k := range s.Metrics {
		if k == key {
			return true
		}
	}
	return false
}
