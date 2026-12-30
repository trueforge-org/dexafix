// Package scalebackend is the scale protocol's side of the api process: the login, the sessions, the
// roster a scale is given and the mapping of an upload onto the body service (design sections 6.1 to
// 6.4 and 19). It is a module with ports: everything it needs from the rest of the backend (the
// device members, the readings, the audit log, the failure counters) is an interface here that the
// mount file pkg/backend/main/yow_mount.go implements, so it imports no part of pkg/backend/main.
// It never logs a form, a body, a secret or a hash.
package scalebackend

import (
	"context"
	"errors"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// Store is what the service uses of the YOW tables (yowstore.YOWStore satisfies it).
type Store interface {
	ScaleByMAC(ctx context.Context, mac string) (yowstore.Scale, error)
	ScaleByDevice(ctx context.Context, deviceID int64) (yowstore.Scale, error)
	ListSlots(ctx context.Context, deviceID int64) ([]yowstore.Slot, error)
	UpdateReference(ctx context.Context, deviceID int64, yowUserID int, reference string) error
	UpdateFMSent(ctx context.Context, deviceID int64, yowUserID int, history string) error
	IssueCode(ctx context.Context, addrKey, code string, now time.Time, ttl time.Duration, perAddr int) error
	LiveCodes(ctx context.Context, now time.Time, ttl time.Duration) ([]yowstore.Code, error)
	ConsumeCode(ctx context.Context, code string, now time.Time, ttl time.Duration) error
	CreateSession(ctx context.Context, s yowstore.Session, now time.Time) error
	Session(ctx context.Context, tokenHash string, now time.Time) (yowstore.Session, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	// StageECGResult inserts a frozen accept of /measure action=store, or finds the one already
	// staged for the same (device, claimed user, measurement time): the attribution is decided once
	// and never recomputed from a roster that changed since. created reports whether this call made
	// the row.
	StageECGResult(ctx context.Context, in yowstore.ECGResult) (out yowstore.ECGResult, created bool, err error)
	// ECGResultByGrpID finds a staged result by its id (the scale's grpid), scoped to the device:
	// yowstore.ErrNotFound for another device's id or one that does not exist.
	ECGResultByGrpID(ctx context.Context, deviceID, grpid int64) (yowstore.ECGResult, error)
	// MarkECGSignalReceived records that /v2/signal flushed the raw recording of a staged result.
	MarkECGSignalReceived(ctx context.Context, deviceID, id int64, at time.Time) error
	// DeleteECGResult removes a staged result refused right after it was made (a quota refusal): the
	// next /measure of the same tuple then starts over, including the quota.
	DeleteECGResult(ctx context.Context, deviceID, id int64) error
}

// Device is the generic shared device a scale is.
type Device struct {
	ID        int64
	Label     string
	TimeZone  string // IANA name, or empty
	Enabled   bool
	CreatedAt time.Time
}

// Member is an active member of a device, with what the scale is told about them.
type Member struct {
	UserID   int64
	Name     string
	HeightCM float64
	Sex      int    // 0 male, 1 female (what the scale takes)
	NoSex    bool   // the profile has no sex
	Birth    string // YYYY-MM-DD, or empty
	Timezone string // the user's IANA time zone, or empty (UTC)
}

// Members is the generic device feature of the backend.
type Members interface {
	// Device returns the shared device, or an error that wraps yowstore.ErrNotFound.
	Device(ctx context.Context, id int64) (Device, error)
	// Active lists the active members of the device (not the pending or declined ones).
	Active(ctx context.Context, deviceID int64) ([]Member, error)
	// Touch records that the device was heard from, and its battery level when it gave one.
	Touch(ctx context.Context, deviceID int64, battery *int, at time.Time) error
}

// ErrRejected is returned (wrapped) by Readings when the body service refuses the content itself:
// sending it again cannot help.
var ErrRejected = errors.New("the readings were refused")

// Readings is a thin wrapper over the body service.
type Readings interface {
	// Healthy returns an error when the body service cannot take readings now.
	Healthy(ctx context.Context) error
	// Reconcile stores the readings of one user as an import of the source.
	Reconcile(ctx context.Context, userID int64, req bodyapi.ReconcileRequest) (bodyapi.ImportResult, error)
	// Unattributed stores a group nobody owns yet, for the device, and a pointer to it that names
	// the users the scale thought it might be.
	Unattributed(ctx context.Context, deviceID int64, in bodyapi.UnattributedInput, candidates []int64) error
	// LatestWeight is the user's latest weight with a trusted time, from any source.
	LatestWeight(ctx context.Context, userID int64) (kg float64, at time.Time, ok bool, err error)
}

// Failures counts failed logins over FailureWindow. An error from its state store must count as blocked (fail closed).
type Failures interface {
	Blocked(ctx context.Context, key string, max int) bool
	// Attempt counts an attempt and reports whether it is within max, in one step.
	Attempt(ctx context.Context, key string, max int) bool
	Fail(ctx context.Context, key string)
	Reset(ctx context.Context, key string)
}

// Limits is a counter for quotas: Allow adds n to the counter of key and reports whether it stays
// within max for the window per. A negative n gives back what was not used.
type Limits interface {
	Allow(ctx context.Context, key string, n, max int, per time.Duration) bool
}

// Event is an entry of the audit log.
type Event struct {
	Action   string
	DeviceID int64
	Addr     string
	Detail   string
}

// Audit writes the audit log.
type Audit interface {
	Record(ctx context.Context, e Event)
}

// Settings are the admin settings the service acts on.
type Settings struct {
	Enabled     bool
	BindAddress bool
}
