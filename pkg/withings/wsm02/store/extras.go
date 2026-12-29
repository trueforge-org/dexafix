package matstore

import (
	"context"
	"errors"
	"time"

	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// TransitionRetention is how long resolved sleep-state transitions are kept before bounded
// cleanup removes them. The current state stays until the mat is removed.
const TransitionRetention = 180 * 24 * time.Hour

// Extra storage errors.
var (
	// ErrTooManyClips is returned when the mat already holds MaxClipsPerMat clip records.
	ErrTooManyClips = errors.New("wsm02: too many clips for this mat")
	// ErrBadClip is returned for clip metadata with a missing id or impossible times.
	ErrBadClip = errors.New("wsm02: invalid clip metadata")
)

// QueuedCommand is one check-in command waiting for the mat's next TLS reply.
type QueuedCommand struct {
	Kind      matlive.Command
	QueuedAt  time.Time
	ExpiresAt time.Time
}

// Network is a Wi-Fi network. Password is stored sealed.
type Network struct {
	SSID     string
	Password matextras.Password
}

// WifiPending is an offer waiting for the mat's signed YWFS report.
type WifiPending struct {
	Offer     Network
	Stamps    matextras.Stamps
	StartedAt time.Time
	ExpiresAt time.Time
}

// WifiOutcomeKind is the stored result of a Wi-Fi change.
type WifiOutcomeKind string

// The results stored in WifiState.Last.
const (
	WifiOutcomeMoved      WifiOutcomeKind = "moved"
	WifiOutcomeRolledBack WifiOutcomeKind = "rolled_back"
	WifiOutcomeUnknown    WifiOutcomeKind = "unknown"
)

// WifiOutcome is the last result of a Wi-Fi change.
type WifiOutcome struct {
	At       time.Time
	Kind     WifiOutcomeKind
	Status   matextras.WifiStatus
	JoinCode uint8
	DHCPCode uint8
	TS       uint32
}

// WifiState is the network the mat is known to use, a pending change and the last outcome.
type WifiState struct {
	LastStamp uint32
	Current   Network
	Pending   *WifiPending
	Last      *WifiOutcome
}

// KeyPending is a Bluetooth key rotation waiting for the mat's signed YRKS report.
type KeyPending struct {
	NewKey    matextras.BluetoothKey
	Stamps    matextras.Stamps
	StartedAt time.Time
	ExpiresAt time.Time
}

// KeyOutcomeKind is the stored result of a key rotation.
type KeyOutcomeKind string

// The results stored in KeyState.Last.
const (
	KeyOutcomeApplied  KeyOutcomeKind = "applied"
	KeyOutcomeRejected KeyOutcomeKind = "rejected"
	KeyOutcomeUnknown  KeyOutcomeKind = "unknown"
)

// KeyOutcome is the last result of a key rotation.
type KeyOutcome struct {
	At       time.Time
	Kind     KeyOutcomeKind
	Status   matextras.KeyStatus
	TS       uint32
	Terminal bool
}

// KeyState is the Bluetooth key the mat uses, a pending rotation and the last outcome.
type KeyState struct {
	LastStamp uint32
	Current   matextras.BluetoothKey
	Pending   *KeyPending
	Last      *KeyOutcome
}

// SleepState is the last resolved bed state of one mat.
type SleepState struct {
	State         sleepnight.State
	Since         time.Time
	InBedSince    time.Time
	ObservedAt    time.Time
	LastEventAt   time.Time
	LastEventType int64
	LastEventWire int64
}

// SleepTransition is one change of the bed state.
type SleepTransition struct {
	DeviceID int64
	At       time.Time
	From, To sleepnight.State
	Since    time.Time
	Cause    string
}

// Calibration is the calibration switch and limits of a mat. Limits are stored plain: they are
// device settings, not a secret or a person's health value.
type Calibration struct {
	Enabled bool
	Limits  matextras.Limits
}

// Clip is the metadata of one snoring clip. The encrypted audio is kept by the body service under
// the same ID; ClipBody in the backend extras integration references those methods.
type Clip struct {
	ID         string
	DeviceID   int64
	Start      time.Time
	ReceivedAt time.Time
	ExpiresAt  time.Time
	Duration   time.Duration
	SampleRate uint16
	Samples    int
	Shift      uint8
	Aborted    bool
}

// CommandStore stores at most one queued command per kind for a device.
type CommandStore interface {
	Commands(ctx context.Context, deviceID int64) ([]QueuedCommand, error)
	PutCommand(ctx context.Context, deviceID int64, command QueuedCommand) error
	DeleteCommand(ctx context.Context, deviceID int64, kind matlive.Command) error
}

// SleepStore stores the resolved state and appends each transition in one transaction.
type SleepStore interface {
	SleepState(ctx context.Context, deviceID int64) (SleepState, bool, error)
	SaveSleepState(ctx context.Context, deviceID int64, state SleepState, transition *SleepTransition) error
	// SleepTransitions returns the stored transitions of a mat, oldest first. A zero since returns
	// all still retained.
	SleepTransitions(ctx context.Context, deviceID int64, since time.Time) ([]SleepTransition, error)
}

// WifiStore stores the Wi-Fi offer state and its last result.
type WifiStore interface {
	WifiState(ctx context.Context, deviceID int64) (WifiState, bool, error)
	SaveWifiState(ctx context.Context, deviceID int64, state WifiState) error
}

// KeyStore stores the Bluetooth key rotation state.
type KeyStore interface {
	KeyState(ctx context.Context, deviceID int64) (KeyState, bool, error)
	SaveKeyState(ctx context.Context, deviceID int64, state KeyState) error
}

// CalibrationStore stores the calibration switch and limits of a mat.
type CalibrationStore interface {
	Calibration(ctx context.Context, deviceID int64) (Calibration, bool, error)
	SetCalibration(ctx context.Context, deviceID int64, calibration Calibration) error
}

// ClipStore stores snoring clip metadata.
type ClipStore interface {
	// AddClip records a clip after dropping this mat's expired metadata. At most MaxClipsPerMat
	// live records are kept; a duplicate clip id is ErrDuplicate and a full mat ErrTooManyClips.
	AddClip(ctx context.Context, clip Clip) error
	// Clips returns every retained metadata record of a mat, oldest received first.
	Clips(ctx context.Context, deviceID int64) ([]Clip, error)
	Clip(ctx context.Context, clipID string) (Clip, error)
	DeleteClip(ctx context.Context, deviceID int64, clipID string) error
}

// Extras is the persistent state of the WSM02 firmware extras, held in SQL only.
type Extras interface {
	CommandStore
	SleepStore
	WifiStore
	KeyStore
	CalibrationStore
	ClipStore
	// PurgeExtras removes at most batch expired commands, retained sleep transitions and expired
	// clip records, and reports how many rows went.
	PurgeExtras(ctx context.Context, now time.Time, batch int) (int64, error)
}
