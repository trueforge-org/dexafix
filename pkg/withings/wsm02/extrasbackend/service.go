package extrasbackend

import (
	"errors"
	"time"
)

// The defaults of Options.
const (
	// DefaultCommandTTL bounds a queued X-Yow-Cmd. The mat may check in as little as every 30
	// minutes while asleep, so the default leaves room for one check-in and a retry.
	DefaultCommandTTL = time.Hour
	// DefaultOfferTTL bounds a pending Wi-Fi or key change that has received no signed report.
	// After it the change is recorded as unknown and the old network and key stay current.
	DefaultOfferTTL = 2 * time.Hour
)

// Errors of the server-side decisions. Their texts never contain a password, key or frame.
var (
	ErrUnsupportedBuild = errors.New("extrasbackend: the firmware build does not support this extra")
	ErrBadCommand       = errors.New("extrasbackend: unknown check-in command")
	ErrBedNotEmpty      = errors.New("extrasbackend: the bed is not empty")
	ErrCommandWaiting   = errors.New("extrasbackend: a check-in command is waiting")
	ErrPending          = errors.New("extrasbackend: a change of this kind is already pending")
	ErrBadSleepState    = errors.New("extrasbackend: unknown sleep state")
	ErrClipStart        = errors.New("extrasbackend: the clip start time is not plausible")
	ErrExtrasMissing    = errors.New("extrasbackend: no extras repository is configured")
)

// Options configure a Service. Repo is required for every method but clip validation and
// calibration helpers.
type Options struct {
	// Repo holds the server-side state. A backend implementation must run each operation's load
	// and save in one transaction, or serialise calls for one device.
	Repo Repository
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// CommandTTL bounds a newly queued check-in command (DefaultCommandTTL).
	CommandTTL time.Duration
	// OfferTTL bounds a Wi-Fi or key change waiting for its signed report (DefaultOfferTTL).
	OfferTTL time.Duration
}

// Repository is the persistence the extras need. It holds no policy: the rules are in Service.
type Repository interface {
	SleepRepository
	CommandRepository
	WifiRepository
	KeyRepository
	CalibrationRepository
}

// Service applies the extras rules over a Repository and an injected clock. It is stateless and
// safe for concurrent use when the Repository is.
type Service struct {
	o Options
}

// New returns a Service with defaults filled in.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.CommandTTL <= 0 {
		o.CommandTTL = DefaultCommandTTL
	}
	if o.OfferTTL <= 0 {
		o.OfferTTL = DefaultOfferTTL
	}
	return &Service{o: o}
}

func (s *Service) now() time.Time { return s.o.Now().UTC() }

// RejectReason says why a report or offer decision was rejected or ended without confirmation.
type RejectReason string

// The reasons of an unaccepted report or an expired change.
const (
	ReasonNone         RejectReason = ""
	ReasonNotTLS       RejectReason = "not_tls"
	ReasonNoPending    RejectReason = "no_pending"
	ReasonExpired      RejectReason = "expired"
	ReasonBadReport    RejectReason = "bad_report"
	ReasonBadSignature RejectReason = "bad_signature"
	ReasonUnknownStamp RejectReason = "unknown_stamp"
)

// ChangeVerdict is the outcome of a signed Wi-Fi report or the expiry of a pending offer.
type ChangeVerdict string

// The verdicts of a Wi-Fi change decision.
const (
	ChangeNone       ChangeVerdict = ""
	ChangeConfirmed  ChangeVerdict = "confirmed"
	ChangeRolledBack ChangeVerdict = "rolled_back"
	ChangeUnknown    ChangeVerdict = "unknown"
	ChangeRejected   ChangeVerdict = "rejected"
)
