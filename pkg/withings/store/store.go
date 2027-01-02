// Package yowstore holds the tables of the YOW scale and bridge support (yow_scales, yow_slots,
// yow_bridges, yow_bridge_invitations, yow_login_codes, yow_sessions) behind the YOWStore
// interface. The tables are a migration domain of their own (see Migrations and VersionTable), keyed
// by the id of the generic device in our main schema; the link is enforced in code, not by a foreign
// key. Callers pass credentials and tokens as hashes (design section 18); the only hash computed here
// is the check of a firmware image. Sealed columns go through sqlstore.Sealer with a context that
// names the column and the row.
package yowstore

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	bridgerecord "github.com/trueforge-org/dexafix/pkg/yow/bridge/record"
)

//go:embed migrations
var migrationFiles embed.FS

// DomainName is the name of the migration domain.
const DomainName = "yow"

// VersionTable is the goose version table of the YOW migrations.
const VersionTable = "goose_yow_version"

// Limits.
const (
	// MaxSlots is the number of members one scale can hold.
	MaxSlots = 8
	// PoolCap is the number of live one-time codes kept; past it the oldest code of the busiest
	// address is dropped.
	PoolCap = 1024
	// MaxFirmwareBytes bounds one stored firmware image (design 24.7). It must equal
	// bridgeapi.MaxFirmwareBytes. The largest known image is the Aura dock (about 34 MB), and a
	// larger cap would push the base64 job result past the api's 64 MiB body limit.
	MaxFirmwareBytes = 40 << 20
	// MaxBridgeFirmwareBytes bounds an image that a bridge can take. The large dock, camera, mat and
	// thermometer images have no recipe and are store-and-download only, never flashed, so this is
	// unchanged.
	MaxBridgeFirmwareBytes = 2 << 20
	// MaxFirmwareImages and MaxFirmwareTotal bound the whole firmware store. The total is a whole
	// multiple of MaxFirmwareBytes (3 images) so the store can hold the large Aura dock and Home
	// camera images alongside the scales.
	MaxFirmwareImages = 64
	MaxFirmwareTotal  = 120 << 20
)

// The kinds, origins and checks of a firmware image.
const (
	FirmwareStock   = "stock"
	FirmwarePatched = "patched"

	OriginRecipe = "recipe"
	// OriginBridge is an image that a bridge kept itself; nothing writes it any more, but old rows
	// may have it.
	OriginBridge = "bridge"
	OriginLookup = "lookup"
	OriginURL    = "url"
	// OriginCatalogue is an image of the list of known ones.
	OriginCatalogue = "catalogue"
	// OriginPatch is YOW's release built by the server, OriginCustom the image of one of our own
	// recipes, OriginUpload an image an administrator uploaded by hand.
	OriginPatch  = "patch"
	OriginCustom = "custom"
	OriginUpload = "upload"

	VerifiedPinned = "pinned"
	VerifiedSHA1   = "sha1"
	VerifiedNone   = "none"
)

// Errors.
var (
	ErrNotFound       = bridgerecord.ErrNotFound
	ErrBadMAC         = errors.New("yow: the MAC must be 12 upper-case hex digits")
	ErrDeviceMismatch = errors.New("yow: the MAC or the device id belongs to another scale")
	ErrTooManySlots   = errors.New("yow: a scale has at most 8 slots, with distinct ids")
	ErrLeaseHeld      = bridgerecord.ErrLeaseHeld
	ErrTooManyCodes   = errors.New("yow: too many one-time codes for this address")
	ErrDuplicate      = errors.New("yow: the value exists already")
	ErrExpired        = errors.New("yow: already expired")
	ErrLive           = bridgerecord.ErrLive
	ErrBadFirmware    = errors.New("yow: the firmware image or its description is not valid")
	ErrFirmwareFull   = errors.New("yow: the firmware store is full")
	ErrFirmwareHash   = errors.New("yow: the firmware image does not match its hash")
)

// Migrations returns the embedded migrations: one folder per driver ("sqlite", "postgres").
func Migrations() fs.FS { return must.Value(fs.Sub(migrationFiles, "migrations")) }

// DomainTables lists the tables `db copy` transfers, referenced tables first.
func DomainTables() []sqlstore.DomainTable {
	return []sqlstore.DomainTable{
		{Name: "yow_scales", OrderBy: "device_id"},
		{Name: "yow_slots", OrderBy: "device_id, yow_user_id"},
		{Name: "yow_bridges", OrderBy: "helper_id"},
		{Name: "yow_bridge_invitations", OrderBy: "token_hash"},
		{Name: "yow_login_codes", OrderBy: "code"},
		{Name: "yow_sessions", OrderBy: "token_hash"},
		{Name: "yow_firmware", OrderBy: "sha256"},
		{Name: "yow_scale_observations", OrderBy: "id", Serial: "id"},
		{Name: "yow_unsupported_calls", OrderBy: "id", Serial: "id"},
		{Name: "yow_ecg_results", OrderBy: "id", Serial: "id"},
	}
}

func secretContext(deviceID int64) string   { return fmt.Sprintf("yow_scales.secret:%d", deviceID) }
func capturedContext(deviceID int64) string { return fmt.Sprintf("yow_scales.captured:%d", deviceID) }
func referenceContext(deviceID int64, yowUserID int) string {
	return fmt.Sprintf("yow_slots.reference:%d:%d", deviceID, yowUserID)
}

// SealedColumns lists the columns `db rekey` re-encrypts.
func SealedColumns() []sqlstore.SealedColumn {
	dev := []string{"device_id"}
	return []sqlstore.SealedColumn{
		{Table: "yow_scales", Column: "secret", Key: dev, Context: func(k map[string]any) string {
			return fmt.Sprintf("yow_scales.secret:%v", k["device_id"])
		}},
		{Table: "yow_scales", Column: "captured", Key: dev, Context: func(k map[string]any) string {
			return fmt.Sprintf("yow_scales.captured:%v", k["device_id"])
		}},
		{Table: "yow_slots", Column: "reference", Key: []string{"device_id", "yow_user_id"}, Context: func(k map[string]any) string {
			return fmt.Sprintf("yow_slots.reference:%v:%v", k["device_id"], k["yow_user_id"])
		}},
		{Table: "yow_ecg_results", Column: "values_json", Key: ecgResultKey, Context: func(k map[string]any) string {
			return fmt.Sprintf("yow_ecg_results.values:%v:%v:%v", k["device_id"], k["claimed_user_id"], k["meas_time"])
		}},
		{Table: "yow_ecg_results", Column: "raw_json", Key: ecgResultKey, Context: func(k map[string]any) string {
			return fmt.Sprintf("yow_ecg_results.raw:%v:%v:%v", k["device_id"], k["claimed_user_id"], k["meas_time"])
		}},
	}
}

// ecgResultKey is the natural key yow_ecg_results is sealed by (its autoincrement id is only known
// after the insert, so it cannot name the context).
var ecgResultKey = []string{"device_id", "claimed_user_id", "meas_time"}

// Options returns the sqlstore options that register the whole domain, so a mount is one line:
// sqlstore.Open(ctx, driver, dsn, yowstore.Options()...).
func Options() []sqlstore.Option {
	return []sqlstore.Option{
		sqlstore.WithMigrationDomain(DomainName, Migrations(), VersionTable),
		sqlstore.WithDomainTables(DomainName, DomainTables()...),
		sqlstore.WithSealedColumns(DomainName, SealedColumns()...),
	}
}

// ValidMAC reports whether mac is normalised: 12 hex digits, upper case.
func ValidMAC(mac string) bool {
	if len(mac) != 12 {
		return false
	}
	for _, c := range mac {
		if (c < '0' || c > '9') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// Scale is a YOW scale, keyed by the id of its generic device.
type Scale struct {
	DeviceID                                            int64
	MAC, Model                                          string
	Secret                                              string // sealed in the database
	HardwareVersion, BootloaderVersion, FirmwareVersion int
	OwnerHost, OwnerTransport                           string
	Captured                                            string // sealed JSON; empty from ListScales
	SetupSettings                                       string // JSON override; empty keeps capture/default behavior
	CapturedAt                                          time.Time
	CaptureState, CaptureError                          string
}

// Slot is a member's place on a scale. YOWUserID is the number the scale echoes back.
type Slot struct {
	DeviceID           int64
	YOWUserID          int
	UserID             int64
	ShortName, Screens string
	// BodyType is the person's body type on the scale ("standard", "athlete"), or empty.
	BodyType  string
	Pacemaker bool
	Reference string // sealed JSON in the database
	// FMSent is the history of the "fm" numbers the scale was sent for the person (JSON, oldest
	// first). Only UpdateFMSent changes it: writing the slots keeps it for a person who stays in
	// their slot.
	FMSent string
}

// Bridge is a registered bridge helper.
type Bridge = bridgerecord.Bridge

// Invitation lets a bridge pair for a user and a household.
type Invitation = bridgerecord.Invitation

// Firmware is a stored firmware image.
type Firmware struct {
	SHA256, Model          string
	Version                int
	Kind, Origin, Verified string
	Size                   int64
	SourceURL              string
	StoredAt               time.Time
	StoredBy               int64  // users.id; 0 for the server
	Data                   []byte // empty from ListFirmware
}

// ECGResult is a /measure action=store accept the gateway froze (design 6.4 and 22): the
// attribution (ResolvedUserID, or Reason and Candidates for one that stays with the device) is
// decided once, at the first accept of this (DeviceID, ClaimedUserID, MeasTime) tuple, and never
// recomputed from a roster that changed since. Its id is the "grpid" the scale is given.
type ECGResult struct {
	ID                                int64
	DeviceID, ClaimedUserID, MeasTime int64
	// ResolvedUserID is 0 for a group that stays with the device, not yet a person's.
	ResolvedUserID int64
	UntrustedTime  bool
	// Reason and Candidates are set only when ResolvedUserID is 0 (ReasonUnsure, ReasonUntrusted of
	// the scalebackend package).
	Reason     string
	Candidates []int64
	// Values and Raw are the classification measurement as it was first accepted, replayed at
	// /v2/signal time for a group that stays with the device (whose whole document is replaced on
	// every write, so the classification must travel with the signal again).
	Values map[string]float64
	Raw    json.RawMessage

	CreatedAt time.Time
	// SignalReceivedAt is set once /v2/signal flushed the raw recording; zero before that.
	SignalReceivedAt time.Time
}

// Code is a live one-time login code and the address key it was issued to.
type Code struct {
	AddrKey, Code string
	IssuedAt      time.Time
}

// Session is a scale session; only the hash of its token is kept.
type Session struct {
	TokenHash string
	DeviceID  int64
	AddrKey   string
	ExpiresAt time.Time
}

// Registry is what only the SQL database holds: scales, their slots and the bridges.
type Registry interface {
	// UpsertScale inserts or updates a scale by MAC, leaving the captured settings alone. The MAC
	// or the device id of another scale gives ErrDeviceMismatch.
	UpsertScale(ctx context.Context, s Scale) error
	ScaleByMAC(ctx context.Context, mac string) (Scale, error)
	ScaleByDevice(ctx context.Context, deviceID int64) (Scale, error)
	// ListScales returns every scale without its secret and captured settings.
	ListScales(ctx context.Context) ([]Scale, error)
	// DeleteScale removes the scale with its slots and sessions.
	DeleteScale(ctx context.Context, deviceID int64) error
	// SetCaptured stores the captured settings and marks the capture done.
	SetCaptured(ctx context.Context, deviceID int64, captured string, at time.Time) error
	SetSetupSettings(ctx context.Context, deviceID int64, settings string) error
	SetCaptureState(ctx context.Context, deviceID int64, state, errText string) error

	// ReplaceSlots replaces the whole set of a scale (at most MaxSlots).
	ReplaceSlots(ctx context.Context, deviceID int64, slots []Slot) error
	// UpdateSlots gives change the slots of a scale and stores what it returns, in one transaction
	// that holds the scale, so that two changes cannot lose each other's. An error of change stores
	// nothing. change must not use a store (the transaction holds a connection).
	UpdateSlots(ctx context.Context, deviceID int64, change func([]Slot) ([]Slot, error)) error
	ListSlots(ctx context.Context, deviceID int64) ([]Slot, error)
	SlotsOfUser(ctx context.Context, userID int64) ([]Slot, error)
	UpdateReference(ctx context.Context, deviceID int64, yowUserID int, reference string) error
	UpdateFMSent(ctx context.Context, deviceID int64, yowUserID int, history string) error

	// CreateInvitation adds an invitation and ends the earlier ones of the same user.
	CreateInvitation(ctx context.Context, inv Invitation) error
	// ConsumeInvitation uses an invitation once: ErrNotFound when unknown, used or expired.
	ConsumeInvitation(ctx context.Context, tokenHash string, now time.Time) (Invitation, error)
	PurgeInvitations(ctx context.Context, now time.Time) (int64, error)
	// DeleteUserInvitations removes every invitation of a user.
	DeleteUserInvitations(ctx context.Context, userID int64) error
	// CreateBridge adds a bridge; a user has one that is not revoked for each household.
	CreateBridge(ctx context.Context, b Bridge) error
	// PairBridge revokes the user's earlier pairing for b's household and adds b, in one transaction: ErrLive while
	// the earlier one is connected.
	PairBridge(ctx context.Context, b Bridge, now time.Time) error
	// BridgeOfUser finds the user's pairing for a household (0: none) that is neither revoked nor
	// expired.
	BridgeOfUser(ctx context.Context, userID, householdID int64, now time.Time) (Bridge, error)
	// BridgeByCredential finds a bridge that is neither revoked nor expired.
	BridgeByCredential(ctx context.Context, credentialHash string, now time.Time) (Bridge, error)
	ListBridges(ctx context.Context) ([]Bridge, error)
	AddScaleObservation(ctx context.Context, o ScaleObservation) error
	// ScaleObservations returns the newest page, before an exclusive row id (zero for the first page).
	ScaleObservations(ctx context.Context, before int64) (rows []ScaleObservation, next int64, err error)
	// RecordUnsupportedCalls aggregates and stores bounded diagnostic patterns of unsupported calls.
	RecordUnsupportedCalls(ctx context.Context, calls []UnsupportedCall, now time.Time, maxVerified, maxUnverified int) (int, error)
	// ListUnsupportedCalls returns stored patterns, newest first, at most MaxUnsupportedCalls.
	ListUnsupportedCalls(ctx context.Context) ([]UnsupportedCall, error)
	// ClearUnsupportedCalls removes every stored pattern.
	ClearUnsupportedCalls(ctx context.Context) error
	// PurgeUnsupportedCalls removes patterns last seen before the given time.
	PurgeUnsupportedCalls(ctx context.Context, before time.Time) (int64, error)
	RevokeBridge(ctx context.Context, helperID string) error
	// StageECGResult inserts a frozen accept of /measure action=store, or finds the one already
	// staged for the same tuple. created reports whether this call made the row.
	StageECGResult(ctx context.Context, in ECGResult) (out ECGResult, created bool, err error)
	// ECGResultByGrpID finds a staged result by its id, scoped to the device: ErrNotFound for
	// another device's id or one that does not exist.
	ECGResultByGrpID(ctx context.Context, deviceID, grpid int64) (ECGResult, error)
	// MarkECGSignalReceived records that /v2/signal flushed the raw recording of a staged result.
	MarkECGSignalReceived(ctx context.Context, deviceID, id int64, at time.Time) error
	// DeleteECGResult removes a staged result refused right after it was made (a quota refusal).
	DeleteECGResult(ctx context.Context, deviceID, id int64) error
	// AcquireRun takes or renews the run lease: ErrLeaseHeld (409) while another run holds it.
	AcquireRun(ctx context.Context, helperID, runID string, now, until time.Time) error
	// ReleaseRun gives the lease up if the run still holds it as it was set, until at most until: a
	// later renewal, by another instance for the same run, stays.
	ReleaseRun(ctx context.Context, helperID, runID string, until time.Time) (bool, error)

	// PutFirmware stores an image under the hash of its bytes; storing it again renews its date.
	// ErrBadFirmware, ErrFirmwareHash or ErrFirmwareFull refuse it: nothing is removed to make room.
	PutFirmware(ctx context.Context, f Firmware) error
	// Firmware returns an image with its bytes, checked against the hash (ErrFirmwareHash).
	Firmware(ctx context.Context, sha256 string) (Firmware, error)
	// ListFirmware lists every image without its bytes, by model and version.
	ListFirmware(ctx context.Context) ([]Firmware, error)
	DeleteFirmware(ctx context.Context, sha256 string) error
	// PurgeFirmware removes the images stored before the given time.
	PurgeFirmware(ctx context.Context, before time.Time) (int64, error)
}

// State is the short-lived part, kept in the SQL database or, with Valkey, there: one-time login
// codes and scale sessions. Every method fails closed: an error means refuse.
type State interface {
	// IssueCode records a code, live for ttl. perAddr limits the live codes of one address
	// (ErrTooManyCodes); when PoolCap codes are live the oldest of the busiest address is dropped.
	IssueCode(ctx context.Context, addrKey, code string, now time.Time, ttl time.Duration, perAddr int) error
	// LiveCodes lists the live codes, newest first, at most PoolCap.
	LiveCodes(ctx context.Context, now time.Time, ttl time.Duration) ([]Code, error)
	// ConsumeCode uses a code once: ErrNotFound when unknown, used or expired.
	ConsumeCode(ctx context.Context, code string, now time.Time, ttl time.Duration) error
	CreateSession(ctx context.Context, s Session, now time.Time) error
	Session(ctx context.Context, tokenHash string, now time.Time) (Session, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteDeviceSessions(ctx context.Context, deviceID int64) error
	// PurgeExpired deletes expired codes and sessions (a no-op where keys expire by themselves).
	PurgeExpired(ctx context.Context, now time.Time, codeTTL time.Duration) (int64, error)
}

// YOWStore is the whole interface.
type YOWStore interface {
	Registry
	State
}
