// Package matstore holds the main-store tables of the Withings Sleep mat (WSM02): wsm02_devices,
// wsm02_sleepers, wsm02_once, wsm02_sessions and the persistent state of the firmware extras
// (queued commands, sleep state and transitions, Wi-Fi and Bluetooth key changes, calibration and
// clip metadata), behind the Store interface. The tables are a migration domain of their own
// (see Migrations, DomainName and VersionTable), keyed by the id of
// the generic device in our main schema; the device row and the sleeper mapping link to
// shared_devices with a foreign key. Sealed columns go through sqlstore.Sealer with a context that
// names the column and the row. The one-time codes and sessions are kept in SQL or, with --valkey-url,
// in Valkey behind the State interface; both fail closed.
package matstore

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

//go:embed migrations
var migrationFiles embed.FS

// DomainName is the name of the migration domain.
const DomainName = "wsm02"

// VersionTable is the goose version table of the WSM02 migrations.
const VersionTable = "goose_wsm02_version"

// Life and limits of the short-lived state, and of the sleeper sessions.
const (
	// CodeTTL is how long a one-time login code is live.
	CodeTTL = 120 * time.Second
	// PoolCap is the number of live one-time codes kept; past it the oldest code of the busiest
	// address is dropped.
	PoolCap = 1024
	// MaxCodesPerAddr is the number of live one-time codes one address may hold.
	MaxCodesPerAddr = 32
	// MaxSessionsPerDevice is the number of live sessions one mat may hold; the oldest is dropped.
	MaxSessionsPerDevice = 8
)

// The states of a mat's enrolment.
const (
	StatePending = "pending"
	StateActive  = "active"
)

// Errors.
var (
	ErrNotFound     = errors.New("wsm02: not found")
	ErrBadMAC       = errors.New("wsm02: the MAC must be 12 upper-case hex digits")
	ErrDuplicate    = errors.New("wsm02: the value exists already")
	ErrTooManyCodes = errors.New("wsm02: too many one-time codes for this address")
	ErrExpired      = errors.New("wsm02: already expired")
	ErrBadState     = errors.New("wsm02: the state must be pending or active")
)

// Migrations returns the embedded migrations: one folder per driver ("sqlite", "postgres").
func Migrations() fs.FS { return must.Value(fs.Sub(migrationFiles, "migrations")) }

// DomainTables lists the tables `db copy` transfers, referenced tables first.
func DomainTables() []sqlstore.DomainTable {
	return []sqlstore.DomainTable{
		{Name: "wsm02_devices", OrderBy: "device_id"},
		{Name: "wsm02_sleepers", OrderBy: "device_id, wire_id"},
		{Name: "wsm02_once", OrderBy: "code"},
		{Name: "wsm02_sessions", OrderBy: "token_hash"},
		{Name: "wsm02_commands", OrderBy: "device_id, kind"},
		{Name: "wsm02_sleep_state", OrderBy: "device_id"},
		{Name: "wsm02_sleep_transitions", OrderBy: "transition_id"},
		{Name: "wsm02_wifi_state", OrderBy: "device_id"},
		{Name: "wsm02_key_state", OrderBy: "device_id"},
		{Name: "wsm02_calibration", OrderBy: "device_id"},
		{Name: "wsm02_clips", OrderBy: "clip_id"},
	}
}

func secretContext(deviceID int64) string {
	return fmt.Sprintf("wsm02_devices.secret:%d", deviceID)
}

func accountSecretContext(deviceID int64) string {
	return fmt.Sprintf("wsm02_devices.account_secret:%d", deviceID)
}

// SealedColumns lists the columns `db rekey` re-encrypts.
func SealedColumns() []sqlstore.SealedColumn {
	dev := []string{"device_id"}
	return []sqlstore.SealedColumn{
		{Table: "wsm02_devices", Column: "secret", Key: dev, Context: func(k map[string]any) string {
			return fmt.Sprintf("wsm02_devices.secret:%v", k["device_id"])
		}},
		{Table: "wsm02_devices", Column: "account_secret", Key: dev, Context: func(k map[string]any) string {
			return fmt.Sprintf("wsm02_devices.account_secret:%v", k["device_id"])
		}},
		{Table: "wsm02_sleep_state", Column: "data", Key: dev, Context: func(k map[string]any) string {
			return fmt.Sprintf("wsm02_sleep_state.data:%v", k["device_id"])
		}},
		{Table: "wsm02_sleep_transitions", Column: "data", Key: []string{"transition_id"}, Context: func(k map[string]any) string {
			return fmt.Sprintf("wsm02_sleep_transitions.data:%v", k["transition_id"])
		}},
		{Table: "wsm02_wifi_state", Column: "data", Key: dev, Context: func(k map[string]any) string {
			return fmt.Sprintf("wsm02_wifi_state.data:%v", k["device_id"])
		}},
		{Table: "wsm02_key_state", Column: "data", Key: dev, Context: func(k map[string]any) string {
			return fmt.Sprintf("wsm02_key_state.data:%v", k["device_id"])
		}},
		{Table: "wsm02_clips", Column: "data", Key: []string{"clip_id"}, Context: func(k map[string]any) string {
			return fmt.Sprintf("wsm02_clips.data:%v", k["clip_id"])
		}},
	}
}

// Options returns the sqlstore options that register the whole domain, so a mount is one line:
// sqlstore.Open(ctx, driver, dsn, matstore.Options()...).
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

// Device is a WSM02 mat, keyed by the id of its generic shared device. Label, time zone, enabled
// and last seen stay on shared_devices. Secret and AccountSecret are sealed in the database and
// empty from ListDevices.
type Device struct {
	DeviceID      int64
	MAC           string
	Secret        string // sealed: the identity secret of the mat, used in the HTTP login hash
	AccountSecret string // sealed: the 32-character account secret installed over Bluetooth
	Firmware      int
	Bootloader    int
	GATTLayout    string
	State         string // StatePending or StateActive
	Settings      string // plain JSON: microphone, presence, apnea, high-frequency sync, locale
	LastSecure    bool
	LastUploadAt  time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Sleeper maps a mat's wire sleeper id to a person, over a half-open time range. A zero ValidUntil
// means the mapping is still open.
type Sleeper struct {
	DeviceID   int64
	WireID     int
	UserID     int64
	ValidFrom  time.Time
	ValidUntil time.Time
}

// Code is a live one-time login code and the address key it was issued to.
type Code struct {
	AddrKey, Code string
	IssuedAt      time.Time
}

// Session is a mat session; only the hash of its token is kept. IssuedAt is the time the session
// was created; ExpiresAt is checked on every lookup.
type Session struct {
	TokenHash string
	DeviceID  int64
	AddrKey   string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// State is the short-lived part, kept in the SQL database or, with Valkey, there: one-time login
// codes and mat sessions. Every method fails closed: an error means refuse.
type State interface {
	// IssueCode records a code, live for CodeTTL. One address holds at most MaxCodesPerAddr live
	// codes (ErrTooManyCodes); a duplicate live code is ErrDuplicate; when PoolCap codes are live the
	// oldest of the busiest address is dropped.
	IssueCode(ctx context.Context, addrKey, code string, now time.Time) error
	// LiveCodes lists the live codes, newest first, at most PoolCap.
	LiveCodes(ctx context.Context, now time.Time) ([]Code, error)
	// ConsumeCode uses a code once: ErrNotFound when unknown, used or expired.
	ConsumeCode(ctx context.Context, code string, now time.Time) error
	// CreateSession stores a session and keeps at most MaxSessionsPerDevice live ones per device,
	// dropping the oldest. now is its issue time; an already expired session is ErrExpired.
	CreateSession(ctx context.Context, s Session, now time.Time) error
	Session(ctx context.Context, tokenHash string, now time.Time) (Session, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteDeviceSessions(ctx context.Context, deviceID int64) error
	// Purge deletes expired codes and sessions, at most batch rows of each, and reports how many
	// rows went. Where keys expire by themselves it does nothing.
	Purge(ctx context.Context, now time.Time, batch int) (int64, error)
}

// Registry is what only the SQL database holds: mats, their sealed secrets and their sleepers.
type Registry interface {
	// AddDevice adds a mat for an existing shared device at the given time. The MAC must be
	// normalised (ErrBadMAC), the shared device must exist (ErrNotFound), and the MAC and the
	// device id must be free (ErrDuplicate).
	AddDevice(ctx context.Context, d Device, at time.Time) error
	// DeviceByID and DeviceByMAC return a mat with its sealed columns opened.
	DeviceByID(ctx context.Context, deviceID int64) (Device, error)
	DeviceByMAC(ctx context.Context, mac string) (Device, error)
	// ListDevices returns every mat without its secrets, by device id.
	ListDevices(ctx context.Context) ([]Device, error)
	// UpdateAfterLogin records the firmware and whether the last login was secure, and moves a
	// pending mat to active.
	UpdateAfterLogin(ctx context.Context, deviceID int64, firmware int, lastSecure bool, at time.Time) error
	// MarkUpload records the time of the last upload.
	MarkUpload(ctx context.Context, deviceID int64, at time.Time) error
	// SetSettings stores the plain JSON settings sent in the session reply.
	SetSettings(ctx context.Context, deviceID int64, settings string, at time.Time) error
	// SetAccountSecret stores the sealed 32-character account secret installed on the mat.
	SetAccountSecret(ctx context.Context, deviceID int64, accountSecret string, at time.Time) error
	// SetSleeper sets the person sleeping on the mat at the given time. userID 0 clears the open
	// sleeper. Changing the person closes the open row and starts the next wire id in one
	// transaction; a wire id is never reused.
	SetSleeper(ctx context.Context, deviceID, userID int64, at time.Time) error
	// Sleepers returns the sleeper rows of a mat, open and closed, by wire id.
	Sleepers(ctx context.Context, deviceID int64) ([]Sleeper, error)
	// SleeperAt returns the sleeper row of one wire id, open or closed.
	SleeperAt(ctx context.Context, deviceID int64, wireID int) (Sleeper, error)
	// CloseSleepersOfUser closes the open sleeper rows of a user on the given devices at the given
	// time, as when they leave a household.
	CloseSleepersOfUser(ctx context.Context, userID int64, deviceIDs []int64, at time.Time) error
	// DeleteUser removes every sleeper row of a user, when the user is deleted.
	DeleteUser(ctx context.Context, userID int64) error
}

// Store is the whole interface the SQL implementation satisfies.
type Store interface {
	Registry
	State
	Extras
}
