// Package store defines the persistence interface used by the application.
package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
)

var (
	// ErrNotFound is returned when a record does not exist (or belongs to another user).
	ErrNotFound = errors.New("not found")
	// ErrExists is returned when a unique constraint is violated (e.g. duplicate e-mail address).
	ErrExists = errors.New("already exists")
	// ErrUsernameTaken is returned when a username is already used by another account, whatever the
	// case. It wraps ErrExists.
	ErrUsernameTaken = fmt.Errorf("username %w", ErrExists)
	// ErrInvalid is returned for input that fails validation.
	ErrInvalid = errors.New("invalid input")
	// ErrLastAdmin is returned when a change would leave no administrator.
	ErrLastAdmin = errors.New("cannot remove the last administrator")
	// ErrLastOwner is returned when a change would leave a household with members and no owner.
	ErrLastOwner = errors.New("cannot remove the last owner of the household")
	// ErrNotOwner refuses a change of a household's members by someone who, at the time of the write,
	// is not an active owner of it (an administrator always may).
	ErrNotOwner = errors.New("only an owner of this household can do that")
	// ErrHouseholdFull refuses a member when the household has MaxHouseholdMembers already.
	ErrHouseholdFull = errors.New("the household has no room for another member")
	// ErrHouseholdDevicesFull refuses a device when the household has MaxHouseholdDevices already.
	ErrHouseholdDevicesFull = errors.New("the household has no room for another device")
	// ErrTooManyInvites refuses an invitation when the household has MaxPendingHouseholdInvites
	// unanswered ones.
	ErrTooManyInvites = errors.New("the household has too many unanswered invitations")
	// ErrLeaseLost: the worker no longer holds the job (the lease ran out and the job was handed
	// on, canceled or finished). It must stop working on it.
	ErrLeaseLost = errors.New("lease lost")
	// ErrOverlayContentUsed refuses deleting overlay content while an overlay still binds it.
	ErrOverlayContentUsed = errors.New("overlay content is in use")
	// ErrOverlayContentFromInit refuses deleting overlay content that secrets init still supplies.
	ErrOverlayContentFromInit = errors.New("overlay content is supplied by secrets init")
)

// Stats summarises the contents of the database.
type Stats struct {
	Driver         string
	Encrypted      bool // sensitive columns are encrypted
	SchemaVersion  int64
	Users          int
	Admins         int
	Sessions       int
	AccessTokens   int
	TwoFactorUsers int

	KeyID       string    // id of the configured encryption key (empty when encryption is off)
	KeySince    time.Time // when this key was introduced, at least (zero when unknown)
	KeyPrevious bool      // the database still belongs to a previous key: `db rekey` is due
}

// BodyStats counts the body data: what the body domain (scans and readings) holds.
type BodyStats struct {
	DexaScans     int
	ScaleReadings int
}

// SleepCounts is how many sleep minutes and records a write, claim or delete touched.
type SleepCounts struct {
	Minutes int
	Records int
}

// Cursor marks a position in a listing that is sorted newest first, by measurement time and id.
// A page is continued with the cursor the previous page returned, which stays correct when
// readings are added or deleted in between (unlike an offset).
type Cursor struct {
	MeasuredAt time.Time
	ID         int64
}

// String is the form used in URLs and API responses.
func (c Cursor) String() string {
	return strconv.FormatInt(c.MeasuredAt.UnixNano(), 10) + "." + strconv.FormatInt(c.ID, 10)
}

// ParseCursor reverses Cursor.String.
func ParseCursor(s string) (Cursor, error) {
	ts, id, ok := strings.Cut(s, ".")
	if !ok {
		return Cursor{}, ErrInvalid
	}
	n, err1 := strconv.ParseInt(ts, 10, 64)
	i, err2 := strconv.ParseInt(id, 10, 64)
	if err1 != nil || err2 != nil || i < 0 {
		return Cursor{}, ErrInvalid
	}
	return Cursor{MeasuredAt: time.Unix(0, n).UTC(), ID: i}, nil
}

// ListFilter selects a window of scans or readings, newest first.
type ListFilter struct {
	Since, Until time.Time // inclusive bounds on the measurement time; the zero time means no bound
	After        *Cursor   // continue after this position
	Limit        int       // at most this many; 0 means all of them
}

// AuditFilter selects audit events. The zero value lists the latest ones.
// AuditCap limits how often an actor's action is recorded. SameTarget and SameDetail count only the
// events that have the same target or detail too, DetailPrefix only those whose detail starts with
// it, and AnyActor counts what every actor did. Also are further limits the event must stay under.
type AuditCap struct {
	Since                  time.Time
	Max                    int
	SameTarget, SameDetail bool
	DetailPrefix           string
	AnyActor               bool
	Also                   []AuditCap
}

type AuditFilter struct {
	UserID   int64 // only events this user did or that concern them; 0 for all
	BeforeID int64 // only events older than this id, for paging; 0 for the newest
	Limit    int   // at most this many; 0 means 100
}

// MaxUnattributedPerScale is how many unattributed groups the store keeps for one device; storing one
// more drops the oldest.
const MaxUnattributedPerScale = 500

// MaxPendingShares is how many unanswered shares one owner can have.
const MaxPendingShares = 20

// Profile is what an owner enters about a guest or child of a household.
type Profile struct {
	HouseholdID int64
	Name        string
	HeightCm    *float64
	BirthDate   *time.Time
	Sex         string
	// Timezone decides which day a reading belongs to; it is the owner's when the profile is made.
	Timezone string
}

// The limits of a household: active members, devices and unanswered invitations.
const (
	MaxHouseholdMembers        = 8
	MaxHouseholdDevices        = 8
	MaxPendingHouseholdInvites = 20
)

// DeclinedInviteCooldown is how long after declining an invitation a user cannot be invited to the
// same device again.
const DeclinedInviteCooldown = 30 * 24 * time.Hour

// BodyStore is the body domain: DEXA scans and scale readings, and the per-user counter of their
// changes. It is its own interface so that the domain can later move to a service of its own; for
// now Store embeds it and one sqlstore.Store implements both.
//
// A user id is an opaque reference here. Nothing in this interface reads the users table.
type BodyStore interface {
	CreateDexaScan(ctx context.Context, s *models.DexaScan) error
	ListDexaScans(ctx context.Context, userID int64) ([]models.DexaScan, error)
	// ListDexaScansPage lists one page. The cursor is non-nil when there are older scans.
	ListDexaScansPage(ctx context.Context, userID int64, f ListFilter) ([]models.DexaScan, *Cursor, error)
	DeleteDexaScan(ctx context.Context, userID, id int64) error

	// UpsertScaleReadings inserts readings; readings with a non-nil ExternalID are
	// updated in place when (user, source, external_id) already exists. An update changes the
	// measured values and notes only, so a reading keeps its method and athlete mode.
	UpsertScaleReadings(ctx context.Context, userID int64, rs []models.ScaleReading) (int, error)
	// UpsertScaleReadingsOnDevice is UpsertScaleReadings for readings taken on a shared device: the
	// rows carry deviceRef (an opaque reference such as "device:7") so that the readings of the device
	// can be listed and moved. An empty deviceRef is UpsertScaleReadings. A reading that is updated
	// keeps the reference it has when deviceRef is empty.
	UpsertScaleReadingsOnDevice(ctx context.Context, userID int64, deviceRef string, rs []models.ScaleReading) (int, error)
	ListScaleReadings(ctx context.Context, userID int64) ([]models.ScaleReading, error)
	// ScaleReadingsForReconcile returns what an import needs to know about a user's readings: those
	// inside the window of f (only Since and Until count; with neither, none), and those of source
	// with one of the external ids, wherever they lie. A reading that is both comes once.
	ScaleReadingsForReconcile(ctx context.Context, userID int64, f ListFilter, source string, externalIDs []string) ([]models.ScaleReading, error)
	// ListScaleReadingsPage lists one page. The cursor is non-nil when there are older readings.
	ListScaleReadingsPage(ctx context.Context, userID int64, f ListFilter) ([]models.ScaleReading, *Cursor, error)
	DeleteScaleReading(ctx context.Context, userID, id int64) error
	// DeleteScaleReadings deletes the user's readings with these ids in one transaction and returns
	// how many there were; ids that do not exist, or belong to somebody else, are not an error. The
	// body version grows once, and only when something was deleted.
	DeleteScaleReadings(ctx context.Context, userID int64, ids []int64) (int, error)

	// UpsertMeasurements inserts measurements (every measure group of a source); one whose
	// (user, source, external_id) exists is replaced. Source, external id, kind and method are required.
	UpsertMeasurements(ctx context.Context, userID int64, ms []models.Measurement) (int, error)
	// UpsertMeasurementsOnDevice is UpsertMeasurements with a device reference, as for readings.
	UpsertMeasurementsOnDevice(ctx context.Context, userID int64, deviceRef string, ms []models.Measurement) (int, error)
	ListMeasurements(ctx context.Context, userID int64) ([]models.Measurement, error)
	// ListMeasurementsPage lists one page of a kind ("" for all kinds), newest first. The cursor is
	// non-nil when there are older ones.
	ListMeasurementsPage(ctx context.Context, userID int64, kind string, f ListFilter) ([]models.Measurement, *Cursor, error)
	// MeasurementsForReconcile is ScaleReadingsForReconcile for measurements of one source.
	MeasurementsForReconcile(ctx context.Context, userID int64, f ListFilter, source string, externalIDs []string) ([]models.Measurement, error)
	DeleteMeasurement(ctx context.Context, userID, id int64) error
	// DeleteMeasurements deletes the user's measurements with these ids in one transaction and
	// returns how many there were.
	DeleteMeasurements(ctx context.Context, userID int64, ids []int64) (int, error)

	// UpsertDevices inserts the devices a source lists for the user and updates the ones it already
	// has (by source and external id). A device is never deleted by an import, and the change counter
	// does not move: no estimate uses a device.
	UpsertDevices(ctx context.Context, userID int64, ds []models.Device) (int, error)
	// ListDevices returns the user's devices, the ones seen most recently first.
	ListDevices(ctx context.Context, userID int64) ([]models.Device, error)

	// UpsertSeries inserts runs of samples (an ECG signal, the heart rate of a day) and replaces the
	// ones whose (user, source, kind, external_id) exists. The change counter does not move: no
	// estimate uses a series.
	UpsertSeries(ctx context.Context, userID int64, ss []models.Series) (int, error)
	// SeriesExternalIDs lists the external ids of the user's series of a source and kind.
	SeriesExternalIDs(ctx context.Context, userID int64, source, kind string) ([]string, error)
	// ListSeriesPage lists one page of a kind, newest first, without the samples (N says how many
	// there are). The cursor is non-nil when there are older ones.
	ListSeriesPage(ctx context.Context, userID int64, kind string, f ListFilter) ([]models.Series, *Cursor, error)
	// GetSeries returns one of the user's series with its samples, or ErrNotFound.
	GetSeries(ctx context.Context, userID, id int64) (models.Series, error)
	// DeleteSeries deletes one of the user's series, or returns ErrNotFound.
	DeleteSeries(ctx context.Context, userID, id int64) error

	// ListDeviceReadings lists the readings taken on a device (those stored with deviceRef), of every
	// user, newest first, one page (f.Limit, f.After, f.Since and f.Until count). The cursor is non-nil
	// when there are older ones. Only the scale readings are opened; nothing else is decrypted.
	ListDeviceReadings(ctx context.Context, deviceRef string, f ListFilter) ([]models.DeviceReading, *Cursor, error)
	// MoveScaleReading moves one reading, and the measurement group stored with it, from one user to
	// another in one transaction. The reading must carry deviceRef in SQL and name deviceID as its
	// device in its opened data, or it is ErrNotFound. The target keeps the same external id: when it
	// already has one the move is refused with ErrExists and nothing changes. The moved rows record
	// the user they came from (DeviceReading.MovedFrom). Both users' body versions grow. It returns the
	// id of the reading in its new place.
	MoveScaleReading(ctx context.Context, deviceRef, deviceID string, fromUserID, toUserID, readingID int64) (int64, error)

	// InsertUnattributed stores a group of a device that nobody owns yet, and drops the oldest ones of
	// that device beyond MaxUnattributedPerScale. It returns the new id.
	InsertUnattributed(ctx context.Context, scaleRef string, g models.UnattributedGroup, measuredAt time.Time, untrusted bool) (int64, error)
	// ListUnattributed lists the groups of one device, newest first (f.Limit, f.After, f.Since, f.Until
	// count; f.Limit 0 means all).
	ListUnattributed(ctx context.Context, scaleRef string, f ListFilter) ([]models.UnattributedReading, *Cursor, error)
	// GetUnattributed returns one group of the device, or ErrNotFound.
	GetUnattributed(ctx context.Context, scaleRef string, id int64) (models.UnattributedReading, error)
	// DeleteUnattributed removes one group of the device, or returns ErrNotFound.
	DeleteUnattributed(ctx context.Context, scaleRef string, id int64) error
	// ClaimUnattributed moves a group into a user's data in one transaction and deletes the group.
	// Every reading, measurement and series must name deviceID, or it is ErrNotFound; a reading the
	// user already has under the same external id is ErrExists and nothing changes. It returns the
	// reading id, or zero when there is no reading. athleteMode is the stored reading's athlete mode.
	// The user's body version grows.
	ClaimUnattributed(ctx context.Context, scaleRef string, id int64, deviceID string, toUserID int64, athleteMode bool) (int64, error)
	// UnassignScaleReading is the reverse: one reading of a user taken on the device, with its
	// measurement group, becomes a group of the device that nobody owns, in one transaction. It returns
	// the new id of the group and when it was measured. A reading of another user or device is
	// ErrNotFound.
	UnassignScaleReading(ctx context.Context, deviceRef, deviceID string, userID, readingID int64) (int64, time.Time, error)
	// PurgeUnattributed deletes the groups stored before cutoff, of every device, and returns how many.
	PurgeUnattributed(ctx context.Context, cutoff time.Time) (int, error)

	// PutSleep stores an upload of a sleep device (userID 0: nobody owns it yet). Minutes are kept
	// in hour chunks; a detail minute replaces a live one, a live minute never replaces a detail
	// one, and within the same class the newer upload wins. A minute that already belongs to a user
	// stays theirs (a resend for 0 does not make an unassigned copy); one that was unassigned moves
	// to userID when it is set. A record with the same (device, kind, external id) is updated when
	// it differs and keeps its owner (an unassigned one moves to userID when it is set). An upload
	// that changes nothing writes nothing and bumps no body version. The body version of every user
	// whose data changed grows once.
	PutSleep(ctx context.Context, deviceRef string, userID int64, minutes []models.SleepMinute, records []models.SleepRecord) (SleepCounts, error)
	// ListSleepMinutes returns the user's minutes in [from, to), oldest first. A zero bound is open
	// (the export reads all of them).
	ListSleepMinutes(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepMinute, error)
	// ListSleepRecords returns the user's records that start in [from, to), oldest first. A zero bound
	// is open.
	ListSleepRecords(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepRecord, error)
	// LastSleep returns the user's newest sleep minute, or ErrNotFound.
	LastSleep(ctx context.Context, userID int64) (models.SleepMinute, error)
	// ListUnassignedSleepSpans lists the hour chunks of one device that hold unassigned minutes in
	// [from, to), with their count and first and last minute, without the values.
	ListUnassignedSleepSpans(ctx context.Context, deviceRef string, from, to time.Time) ([]models.SleepSpan, error)
	// ClaimSleep moves the unassigned minutes in [from, to) and the unassigned records that start in
	// it to a user in one transaction, resealing them, splitting a partly claimed hour. ErrNotFound
	// means nothing was unassigned in the range. The user's body version grows.
	ClaimSleep(ctx context.Context, deviceRef string, from, to time.Time, toUserID int64) (SleepCounts, error)
	// DeleteUnassignedSleep deletes the unassigned minutes in [from, to) and the unassigned records
	// that start in it, splitting a partly deleted hour.
	DeleteUnassignedSleep(ctx context.Context, deviceRef string, from, to time.Time) (SleepCounts, error)
	// PurgeUnassignedSleep deletes unassigned minutes whose minute is before cutoff and unassigned
	// records that start before cutoff, in batches, and returns how many minutes and records there
	// were.
	PurgeUnassignedSleep(ctx context.Context, cutoff time.Time) (int, error)

	// PutSleepClip stores a parsed snoring clip of a sleep device (userID 0: nobody owns it yet). A
	// clip with the same device and clip id, or the same device and start time, is updated in place
	// (an idempotent resend) and keeps its owner; an unassigned one moves to userID when it is set.
	// Clips beyond MaxSleepClipsPerDevice for the device drop the oldest received. It returns the
	// stored clip. The body version of every user whose clips changed grows once.
	PutSleepClip(ctx context.Context, deviceRef string, userID int64, clip models.SleepClip, audio []byte) (models.SleepClip, error)
	// ListSleepClips returns the user's clips that start in [from, to), oldest first. A zero bound is
	// open (the export reads all of them). The audio is not opened.
	ListSleepClips(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepClip, error)
	// SleepClipAudio returns the playback WAV of one of the user's clips, or ErrNotFound.
	SleepClipAudio(ctx context.Context, userID, id int64) ([]byte, error)
	// ListUnassignedSleepClips lists the unassigned clips of one device that start in [from, to),
	// oldest first, without their audio.
	ListUnassignedSleepClips(ctx context.Context, deviceRef string, from, to time.Time) ([]models.SleepClip, error)
	// ClaimSleepClips moves the unassigned clips of a device that start in [from, to) to a user in one
	// transaction, resealing them. ErrNotFound means nothing was unassigned in the range. The user's
	// body version grows.
	ClaimSleepClips(ctx context.Context, deviceRef string, from, to time.Time, toUserID int64) (int, error)
	// DeleteUnassignedSleepClips deletes the unassigned clips of a device that start in [from, to).
	DeleteUnassignedSleepClips(ctx context.Context, deviceRef string, from, to time.Time) (int, error)
	// DeleteSleepClip deletes one of the user's clips, or returns ErrNotFound. The user's body version
	// grows.
	DeleteSleepClip(ctx context.Context, userID, id int64) error
	// DeleteSleepClipRef deletes the clip of a device by its clip id, whoever owns it, or returns
	// ErrNotFound. The owner's body version grows when there is one.
	DeleteSleepClipRef(ctx context.Context, deviceRef, clipID string) error
	// PurgeSleepClips deletes clips received before cutoff, of every owner and device, in batches,
	// and returns how many there were. Every affected user's body version grows.
	PurgeSleepClips(ctx context.Context, cutoff time.Time) (int, error)

	// BodyVersion counts the changes to a user's scans and readings (0 when there are none). It
	// grows in the same transaction as each change, so a reader never sees new data under an old
	// version, whichever process made the change.
	BodyVersion(ctx context.Context, userID int64) (int64, error)
	// DeleteUserBodyData removes all of a user's scans and readings.
	DeleteUserBodyData(ctx context.Context, userID int64) error
	// BodyUserIDs lists the users that have body data, in id order.
	BodyUserIDs(ctx context.Context) ([]int64, error)
	BodyStats(ctx context.Context) (BodyStats, error)
}

// UserSettings are the estimation settings of a user: the athlete-mode default, the method accuracy
// ranking and the switches that turn parts of the estimates off (the zero value leaves them on).
type UserSettings struct {
	AthleteDefault     bool
	MethodRanking      []string
	WeightSmoothingOff bool
	DexaCalibrationOff bool
}

// Store persists users, per-user integration data and everything else the main backend holds,
// and, through BodyStore, DEXA scans and scale readings.
//
// It does not have the scans and readings: they belong to the body domain (BodyStore), which can be
// served from another process, so the main backend reaches them only through the body service.
type Store interface {
	// CreateUser creates a user without a way to sign in. The first user becomes an administrator.
	CreateUser(ctx context.Context, username string) (models.User, error)
	// CreateUserWithIdentity creates a user and its identity atomically. An empty Subject means
	// the new user's id, and an e-mail address already in use returns ErrExists.
	CreateUserWithIdentity(ctx context.Context, username, email string, id models.Identity) (models.User, error)
	ListUsers(ctx context.Context) ([]models.User, error)
	// HasUsers reports whether any user exists, without loading or decrypting them.
	HasUsers(ctx context.Context) (bool, error)
	GetUser(ctx context.Context, id int64) (models.User, error)
	GetUserByEmail(ctx context.Context, email string) (models.User, error)
	// UpdateUserProfile stores the username, first and last name, e-mail address and height (nil
	// clears it). A username is checked only when it changes; one used by another account returns
	// ErrUsernameTaken and an e-mail address already in use returns ErrExists.
	UpdateUserProfile(ctx context.Context, userID int64, username, firstName, lastName, email string, heightCm *float64) error
	// UpdateUserTimezone sets the user's IANA time zone. An unknown name is ErrInvalid.
	UpdateUserTimezone(ctx context.Context, userID int64, timezone string) error
	// UpdateUserBirthDate stores the user's birth date (nil clears it), encrypted when there is a key.
	// A date in the future is ErrInvalid.
	UpdateUserBirthDate(ctx context.Context, userID int64, birth *time.Time) error
	// UpdateUserSex stores the user's sex (empty clears it), encrypted when there is a key. A value
	// other than male, female or intersex is ErrInvalid.
	UpdateUserSex(ctx context.Context, userID int64, sex string) error
	// SetUserRole changes a role; demoting the last administrator returns ErrLastAdmin.
	SetUserRole(ctx context.Context, userID int64, role string) error
	// DeleteUser removes a user and all their data; removing the last administrator returns ErrLastAdmin.
	DeleteUser(ctx context.Context, userID int64) error
	// UpdateUserSettings stores the user's estimation settings, all of them at once.
	UpdateUserSettings(ctx context.Context, userID int64, settings UserSettings) error
	// SetUserStrengthLevelAuto lets an administrator allow or forbid Strength Level sync. Forbidding
	// it also clears the multi-day permission and deletes the user's stored Strength Level login.
	SetUserStrengthLevelAuto(ctx context.Context, userID int64, enabled bool) error
	// SetUserStrengthLevelBulk allows or forbids the multi-day sync on the settings page. It only
	// has an effect for users who may sync at all.
	SetUserStrengthLevelBulk(ctx context.Context, userID int64, enabled bool) error
	// SetUserWithingsAutoAllowed lets an administrator allow or forbid the daily Withings sync.
	// Forbidding it also clears the user's own switch.
	SetUserWithingsAutoAllowed(ctx context.Context, userID int64, allowed bool) error
	// SetUserWithingsAuto sets the user's own switch. It only has an effect when it is allowed.
	SetUserWithingsAuto(ctx context.Context, userID int64, on bool) error
	// SetUserWithingsVerboseAllowed lets an administrator allow or forbid the verbose Withings details
	// for a user. Forbidding them also clears the user's own switch.
	SetUserWithingsVerboseAllowed(ctx context.Context, userID int64, allowed bool) error
	// SetUserWithingsVerbose sets the user's own switch for the verbose Withings details. When they
	// are not allowed, nothing changes and it returns ErrNotFound.
	SetUserWithingsVerbose(ctx context.Context, userID int64, on bool) error
	// SetUserStrengthLevelPushAllowed lets an administrator allow or forbid the automatic push to
	// Strength Level after new scale data. Forbidding it also clears the user's own switch.
	SetUserStrengthLevelPushAllowed(ctx context.Context, userID int64, allowed bool) error
	// SetUserStrengthLevelPush sets the user's own switch. It only has an effect when it is allowed.
	SetUserStrengthLevelPush(ctx context.Context, userID int64, on bool) error
	// UpdateUserHiddenColumns stores which daily table columns the user has hidden.
	UpdateUserHiddenColumns(ctx context.Context, userID int64, keys []string) error
	// UpdateUserChartFields stores which graphs the user shows on the estimates chart. An empty list
	// is remembered as "none", which differs from never having chosen.
	UpdateUserChartFields(ctx context.Context, userID int64, keys []string) error
	// UpdateUserUncertaintyDisplay stores whether the user sees the band around the graphs of the
	// estimates chart and the ± on its tiles.
	UpdateUserUncertaintyDisplay(ctx context.Context, userID int64, chart, tiles bool) error
	// UpdateUserUnits stores the units the user reads and types weights and heights in; empty
	// means the default (kg and cm).
	UpdateUserUnits(ctx context.Context, userID int64, weight, height string) error

	// GetIntegration returns the provider data (e.g. OAuth tokens) stored for a user, or ErrNotFound.
	GetIntegration(ctx context.Context, userID int64, provider string) ([]byte, error)
	PutIntegration(ctx context.Context, userID int64, provider string, data []byte) error
	// DeleteIntegration removes the provider data; it is not an error if there is none.
	DeleteIntegration(ctx context.Context, userID int64, provider string) error

	// GetIdentity finds an identity by provider and subject.
	GetIdentity(ctx context.Context, provider, subject string) (models.Identity, error)
	// PutIdentity adds an identity, or updates the secret of an existing one.
	PutIdentity(ctx context.Context, id models.Identity) error
	DeleteIdentity(ctx context.Context, userID int64, provider string) error
	// ListUserIdentities returns one user's identities, oldest first. Secret is always empty.
	ListUserIdentities(ctx context.Context, userID int64) ([]models.Identity, error)
	// UserProviders returns the provider names of one user's identities, in name order.
	UserProviders(ctx context.Context, userID int64) ([]string, error)
	// IdentityProviders returns the provider names of every user's identities.
	IdentityProviders(ctx context.Context) (map[int64][]string, error)

	CreateSession(ctx context.Context, tokenHash string, userID int64, method string, expires time.Time) error
	// UserBySession returns the user of an unexpired session, or ErrNotFound.
	UserBySession(ctx context.Context, tokenHash string) (models.User, error)
	// Two-step verification with a one-time password. A setup is pending until ConfirmTOTP.
	GetTOTP(ctx context.Context, userID int64) (models.TOTP, error)
	PutPendingTOTP(ctx context.Context, userID int64, secret string) error
	ConfirmTOTP(ctx context.Context, userID, step int64) error
	// UseTOTPStep records a code step as used and reports whether it was fresh (replay guard).
	UseTOTPStep(ctx context.Context, userID, step int64) (bool, error)
	DeleteTOTP(ctx context.Context, userID int64) error
	ReplaceRecoveryCodes(ctx context.Context, userID int64, hashes []string) error
	UseRecoveryCode(ctx context.Context, userID int64, hash string) (bool, error)
	CountRecoveryCodes(ctx context.Context, userID int64) (int, error)
	TwoFactorUsers(ctx context.Context) (map[int64]bool, error)
	// Passkeys. EnsurePasskeyHandle returns the user's random WebAuthn user handle, creating it on
	// first use. UserProviders and IdentityProviders list the pseudo-provider "passkey" for users
	// who have at least one.
	EnsurePasskeyHandle(ctx context.Context, userID int64) (string, error)
	UserByPasskeyHandle(ctx context.Context, handle string) (models.User, error)
	ListPasskeys(ctx context.Context, userID int64) ([]models.Passkey, error)
	AddPasskey(ctx context.Context, p models.Passkey) error
	UpdatePasskeyUse(ctx context.Context, credentialID, credential string, signCount uint32) error
	RenamePasskey(ctx context.Context, userID int64, credentialID, name string) error
	DeletePasskey(ctx context.Context, userID int64, credentialID string) error
	// Password reset links. CompletePasswordReset sets the password and signs the user out
	// everywhere in one transaction; a link works once.
	CreatePasswordReset(ctx context.Context, tokenHash string, userID int64, createdBy *int64, expires time.Time) error
	PasswordResetUser(ctx context.Context, tokenHash string) (models.User, error)
	CompletePasswordReset(ctx context.Context, tokenHash, passwordHash string) (int64, error)
	DeletePasswordResets(ctx context.Context, userID int64) error
	// GetSession returns an unexpired session, or ErrNotFound.
	GetSession(ctx context.Context, tokenHash string) (models.Session, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteUserSessions(ctx context.Context, userID int64) error

	CreateAccessToken(ctx context.Context, t *models.AccessToken) error
	ListAccessTokens(ctx context.Context, userID int64) ([]models.AccessToken, error)
	DeleteAccessToken(ctx context.Context, userID, id int64) error
	// DeleteUserAccessTokens revokes every access token of a user.
	DeleteUserAccessTokens(ctx context.Context, userID int64) error
	// UserByTokenHash returns the user of an unexpired token and records its use, or ErrNotFound.
	UserByTokenHash(ctx context.Context, tokenHash string) (models.User, error)

	// GetSetting returns a server-wide setting, or ErrNotFound.
	GetSetting(ctx context.Context, name string) (string, error)
	PutSetting(ctx context.Context, name, value string) error
	DeleteSetting(ctx context.Context, name string) error
	// SettingsGeneration grows whenever a setting is written or deleted, by any process. A process
	// that caches the settings compares it with the number it last read to know when to reload.
	SettingsGeneration(ctx context.Context) (int64, error)

	ListAuthProviders(ctx context.Context) ([]models.AuthProvider, error)
	GetAuthProvider(ctx context.Context, slug string) (models.AuthProvider, error)
	PutAuthProvider(ctx context.Context, p models.AuthProvider) error
	// DeleteAuthProvider also removes the identities of that provider, so a later provider with
	// the same slug cannot inherit them.
	DeleteAuthProvider(ctx context.Context, slug string) error

	// The endpoints and signing keys a worker fetched from an identity provider. ErrNotFound until
	// a worker has fetched them. DeleteAuthProvider removes them with the provider.
	GetAuthProviderMetadata(ctx context.Context, slug string) (models.AuthProviderMetadata, error)
	PutAuthProviderMetadata(ctx context.Context, m models.AuthProviderMetadata) error
	DeleteAuthProviderMetadata(ctx context.Context, slug string) error

	// AddAuditEventCapped records the event only while fewer than cp.Max events like it (the same
	// actor and action, see AuditCap) exist since cp.Since, in one step, and reports whether it did.
	// The event needs an actor; counting and recording are atomic across processes.
	AddAuditEventCapped(ctx context.Context, e *models.AuditEvent, cp AuditCap) (bool, error)
	// AddAuditEvent records an event; ID and At are set.
	AddAuditEvent(ctx context.Context, e *models.AuditEvent) error
	// DeleteAuditEvent takes back an event recorded to reserve a place under a cap, for an action
	// that then did not happen. A missing event is no error.
	DeleteAuditEvent(ctx context.Context, id int64) error
	// ListAuditEvents returns events newest first.
	ListAuditEvents(ctx context.Context, f AuditFilter) ([]models.AuditEvent, error)
	// UseNonce records the nonce of a single-use value until it expires and reports whether this
	// is the first use. NonceSeen only looks. The state is in the database, so every backend
	// process agrees on what was spent.
	UseNonce(ctx context.Context, nonce string, expires time.Time) (first bool, err error)
	NonceSeen(ctx context.Context, nonce string) (bool, error)
	// PurgeNonces forgets nonces that expired before the cutoff and returns how many.
	PurgeNonces(ctx context.Context, before time.Time) (int64, error)

	// RecordFailure notes a failed attempt under key; CountFailures counts those since a time;
	// ClearFailures forgets a key's attempts (after a success). PurgeFailures drops old ones.
	RecordFailure(ctx context.Context, key string, at time.Time) error
	CountFailures(ctx context.Context, key string, since time.Time) (int, error)
	ClearFailures(ctx context.Context, key string) error
	PurgeFailures(ctx context.Context, before time.Time) (int64, error)

	// The queue of work for the workers. See pkg/store/sqlstore/jobs.go for the rules; in short,
	// every state change is conditional on the state and lease token it expects.
	EnqueueJob(ctx context.Context, j models.NewJob) (job models.Job, created bool, err error)
	GetJob(ctx context.Context, publicID string) (models.Job, error)
	// ClearJobResult drops the result of a job that ended, once whoever waited for it has read it (a
	// sign-in's identity is for one callback and is not kept with the job history).
	ClearJobResult(ctx context.Context, publicID string) error
	ListJobs(ctx context.Context, f models.JobFilter) ([]models.Job, error)
	LastFinishedStates(ctx context.Context, kind string, n int, since time.Time) ([]string, error)
	LeaseJob(ctx context.Context, req models.LeaseRequest, at time.Time) (job models.Job, ok bool, err error)
	HeartbeatJob(ctx context.Context, publicID, tokenHash string, extend time.Duration, progress *string, at time.Time) (cancel bool, err error)
	CompleteJob(ctx context.Context, publicID, tokenHash string, c models.Completion, at time.Time) (models.Job, error)
	ReleaseJob(ctx context.Context, publicID, tokenHash string, at, runAfter time.Time) error
	CancelJob(ctx context.Context, publicID string, userID int64, at time.Time) (models.Job, error)
	CancelJobs(ctx context.Context, userID int64, kinds []string, at time.Time) error
	ReapExpiredLeases(ctx context.Context, at time.Time, backoff func(models.Job) time.Duration) ([]models.Job, error)
	RunningJob(ctx context.Context, publicID, tokenHash string) (models.Job, error)
	JobStats(ctx context.Context, failedSince time.Time) ([]models.JobKindStats, error)
	ExpireQueuedJobs(ctx context.Context, at time.Time) (int64, error)
	PurgeJobs(ctx context.Context, before time.Time) (int64, error)
	TouchWorker(ctx context.Context, id string, kinds []string, version string, at time.Time) error
	ListWorkers(ctx context.Context, since time.Time) ([]models.WorkerInstance, error)
	PurgeWorkers(ctx context.Context, before time.Time) (int64, error)
	GetJobSchedule(ctx context.Context, userID int64, kind string) (models.JobSchedule, error)
	ListJobSchedules(ctx context.Context, kind string) ([]models.JobSchedule, error)
	PutJobSchedule(ctx context.Context, j models.JobSchedule) error
	DeleteJobSchedule(ctx context.Context, userID int64, kind string) error
	ListUsersWithIntegration(ctx context.Context, provider string) ([]int64, error)
	// SetUserJobPriority sets the 1-100 priority of a user's jobs (higher goes first).
	SetUserJobPriority(ctx context.Context, userID int64, priority int) error

	// Shared devices: a device used by a household (what kind it is stays with the code of that kind),
	// the pointers to readings that wait for an owner, a relay of messages between
	// processes, the notices shown to users and the moves of readings between them. Deleting a user
	// removes their household memberships and notices, the moves they took part in and their id in the
	// candidates of the pointers.
	CreateSharedDevice(ctx context.Context, d models.SharedDevice) (models.SharedDevice, error)
	GetSharedDevice(ctx context.Context, id int64) (models.SharedDevice, error)
	ListSharedDevices(ctx context.Context) ([]models.SharedDevice, error)
	UpdateSharedDevice(ctx context.Context, id int64, label, timeZone string, enabled bool) error
	// TouchSharedDevice records that the device was heard from, and its battery level when it gave one.
	TouchSharedDevice(ctx context.Context, id int64, battery *int, at time.Time) error
	// DeleteSharedDevice removes the device with its notices, moves and pointers.
	DeleteSharedDevice(ctx context.Context, id int64) error
	// Households: users who share devices. The changes of one household's members and devices are
	// serialised on its row. A member change that would take the household's last active owner away
	// is ErrLastOwner; only DeleteUser can leave a household without one, and a household without
	// active members is removed, its devices unbound and disabled.

	// CreateHousehold makes a household (name and CreatedBy of h) with ownerID as its first, active,
	// owner.
	CreateHousehold(ctx context.Context, h models.Household, ownerID int64) (models.Household, error)
	GetHousehold(ctx context.Context, id int64) (models.Household, error)
	ListHouseholds(ctx context.Context) ([]models.Household, error)
	RenameHousehold(ctx context.Context, id int64, name string) error
	// DeleteHousehold removes the household with its members and notices. Devices still bound to it
	// are unbound and disabled; a caller that wants them gone deletes them first.
	DeleteHousehold(ctx context.Context, id int64) error
	// InviteHouseholdMember adds a pending (or, for an administrator, active) member; one who is
	// pending or active, or declined within DeclinedInviteCooldown, is ErrExists.
	InviteHouseholdMember(ctx context.Context, actorID int64, m models.HouseholdMember) error
	AcceptHouseholdInvite(ctx context.Context, householdID, userID int64) error
	DeclineHouseholdInvite(ctx context.Context, householdID, userID int64) error
	CancelHouseholdInvite(ctx context.Context, householdID, userID int64) error
	PurgeHouseholdInvites(ctx context.Context, before time.Time) (int64, error)
	RemoveHouseholdMember(ctx context.Context, actorID, householdID, userID int64) error
	SetHouseholdMemberOwner(ctx context.Context, actorID, householdID, userID int64, owner bool) error
	GetHouseholdMember(ctx context.Context, householdID, userID int64) (models.HouseholdMember, error)
	ListHouseholdMembers(ctx context.Context, householdID int64) ([]models.HouseholdMember, error)
	ListUserHouseholdMemberships(ctx context.Context, userID int64) ([]models.HouseholdMember, error)
	ListHouseholdDevices(ctx context.Context, householdID int64) ([]models.SharedDevice, error)
	// Guest and child profiles: people of one household who cannot sign in. They are users rows (so
	// that slots, readings and moves know them like anybody) that no way of signing in accepts: every
	// method that would add one (identity, session, token, passkey, reset, role, address, membership
	// of another household) answers ErrNotFound for a profile, as do the lookups by credential.
	// ListUsers, HasUsers and Stats count accounts only. Only an active owner of the household may
	// make, change or delete one (ErrNotOwner).
	CreateProfile(ctx context.Context, actorID int64, p Profile) (models.User, error)
	UpdateProfile(ctx context.Context, actorID, userID int64, p Profile) error
	DeleteProfile(ctx context.Context, actorID, householdID, userID int64) error
	// ListProfiles lists the profiles of a household, by name; 0 lists those of every household.
	ListProfiles(ctx context.Context, householdID int64) ([]models.User, error)
	// BindSharedDevice puts an unbound device in a household. A bound one is ErrExists: a device
	// never changes household.
	BindSharedDevice(ctx context.Context, deviceID, householdID int64) error

	// Pointers to the groups the body service holds for a device because nobody owns them yet. The id
	// is the body service's; the candidates are sealed.
	AddUnattributedRef(ctx context.Context, ref models.UnattributedRef) error
	// SetUnattributedCandidates replaces the candidates of a pointer of the device, or returns
	// ErrNotFound when the device has no such pointer.
	SetUnattributedCandidates(ctx context.Context, deviceID, id int64, candidates []int64) error
	ListUnattributedRefs(ctx context.Context, deviceID int64) ([]models.UnattributedRef, error)
	ListUnattributedRefsForUser(ctx context.Context, userID int64) ([]models.UnattributedRef, error)
	GetUnattributedRef(ctx context.Context, id int64) (models.UnattributedRef, error)
	DeleteUnattributedRef(ctx context.Context, id int64) error
	// RemoveUnattributedCandidate takes a user off the possible owners of a pointer (ErrNotFound when
	// the pointer is gone or does not name them).
	RemoveUnattributedCandidate(ctx context.Context, id, userID int64) error
	TrimUnattributedRefs(ctx context.Context, deviceID int64, keep int) error
	PurgeUnattributedRefs(ctx context.Context, before time.Time) (int64, error)
	// The relay: messages of a channel and direction, read after an id, deleted once delivered.
	AppendRelayMessage(ctx context.Context, channel, direction, payload string) (int64, error)
	ReadRelayMessages(ctx context.Context, channel, direction string, afterID int64, limit int) ([]models.RelayMessage, error)
	DeleteRelayMessages(ctx context.Context, channel, direction string, upToID int64) (int64, error)
	DeleteRelayMessage(ctx context.Context, id int64) error
	LastRelayMessageID(ctx context.Context, channel, direction string) (int64, error)
	PurgeRelayMessages(ctx context.Context, before time.Time) (int64, error)
	AddDeviceNotice(ctx context.Context, n models.DeviceNotice) (models.DeviceNotice, error)
	ListDeviceNotices(ctx context.Context, userID int64, unreadOnly bool, limit int) ([]models.DeviceNotice, error)
	// MarkDeviceNoticesRead marks the given notices of the user (all unread ones when ids is empty).
	MarkDeviceNoticesRead(ctx context.Context, userID int64, ids []int64) (int64, error)
	PurgeDeviceNotices(ctx context.Context, before time.Time) (int64, error)
	RecordDeviceMove(ctx context.Context, m models.DeviceMove) (models.DeviceMove, error)
	GetDeviceMove(ctx context.Context, id int64) (models.DeviceMove, error)
	ListDeviceMoves(ctx context.Context, deviceID int64, limit int) ([]models.DeviceMove, error)
	ListUserDeviceMoves(ctx context.Context, userID int64) ([]models.DeviceMove, error)
	// MarkDeviceMoveUndone notes an undo; a move that is missing or already undone is ErrNotFound.
	MarkDeviceMoveUndone(ctx context.Context, id int64) error

	// Overlay content is immutable public data identified by its SHA-256, and an overlay is the
	// binding of one plan version to one content digest. Content can be deleted only while no
	// overlay binds it (ErrOverlayContentUsed).
	PutOverlayContent(ctx context.Context, c OverlayContent) error
	// RegisterOverlayContent stores c if its digest is new and otherwise updates only its source and
	// device folder. It is idempotent, for content a backend registers at start.
	RegisterOverlayContent(ctx context.Context, c OverlayContent) error
	GetOverlayContent(ctx context.Context, sha256 string) (OverlayContent, error)
	ListOverlayContents(ctx context.Context) ([]OverlayContent, error)
	DeleteOverlayContent(ctx context.Context, sha256 string) error
	PutOverlay(ctx context.Context, o Overlay) error
	GetOverlay(ctx context.Context, planID string) (Overlay, error)
	ListOverlays(ctx context.Context) ([]Overlay, error)
	DeleteOverlay(ctx context.Context, planID string) error

	// Shares: health metrics an account lets the account with an e-mail address read. Everything that
	// names a share also names whose it is, so that nobody else's is found (ErrNotFound).

	// CreateShare stores a pending share of sh.OwnerID with sh.Email; the id and the times of making
	// are set here. A pair with a pending or active share, or one the recipient declined within
	// DeclinedInviteCooldown, is ErrExists; an expired or ended one is replaced. More than
	// MaxPendingShares pending ones is ErrTooManyInvites.
	CreateShare(ctx context.Context, sh models.Share, tokenHash string) (models.Share, error)
	// UpdateShare changes what a pending or active share holds.
	UpdateShare(ctx context.Context, ownerID, id int64, metrics []string, since, endsAt *time.Time) error
	// RenewShare gives a pending share a new link and more time.
	RenewShare(ctx context.Context, ownerID, id int64, tokenHash string, expires time.Time) error
	// DeleteShare revokes a pending or active share. A declined one stays for its cooldown.
	DeleteShare(ctx context.Context, ownerID, id int64) error
	GetShare(ctx context.Context, ownerID, id int64) (models.Share, error)
	// ListShares lists what the owner shares, newest first, with the ended, expired and declined ones
	// that were not purged yet.
	ListShares(ctx context.Context, ownerID int64) ([]models.Share, error)
	// ListReceivedShares lists the shares the user can read now, and the pending ones for their address.
	ListReceivedShares(ctx context.Context, userID int64) ([]models.Share, error)
	// GetReceivedShare returns an active share that has not ended, for its recipient only.
	GetReceivedShare(ctx context.Context, userID, id int64) (models.Share, error)
	// ShareByToken returns the pending share of a link.
	ShareByToken(ctx context.Context, tokenHash string) (models.Share, error)
	// AcceptShare makes a pending share for the user's address active. With verified it is also
	// ErrNotFound while the address is not proven.
	AcceptShare(ctx context.Context, userID, id int64, verified bool) error
	DeclineShare(ctx context.Context, userID, id int64) error
	DeclineShareByToken(ctx context.Context, tokenHash string) error
	// LeaveShare removes an active share, by its recipient.
	LeaveShare(ctx context.Context, userID, id int64) error
	MarkShareViewed(ctx context.Context, id int64) error
	// MarkShareSignedUp notes that the link was used to make an account: it makes no second one until
	// it is sent again.
	MarkShareSignedUp(ctx context.Context, id int64) error
	// PurgeShares deletes the shares that expired, ended or were declined before the cutoff.
	PurgeShares(ctx context.Context, before time.Time) (int64, error)

	// CreateEmailVerification stores a link that proves email, the address it is mailed to. It
	// confirms nothing once the account has another one.
	CreateEmailVerification(ctx context.Context, tokenHash string, userID int64, email string, expires time.Time) error
	// ConfirmEmail uses a link up and marks the address as proven. An unknown, used or expired one is
	// ErrNotFound.
	ConfirmEmail(ctx context.Context, tokenHash string) (models.User, error)
	// SetEmailVerified marks the address as proven while it is still the account's (else ErrNotFound).
	SetEmailVerified(ctx context.Context, userID int64, email string) error
	PurgeEmailVerifications(ctx context.Context, before time.Time) (int64, error)

	// PurgeAuditEvents deletes events older than the cutoff and returns how many.
	PurgeAuditEvents(ctx context.Context, before time.Time) (int64, error)

	// AddDiagnostics stores a validated batch for an authenticated source, ignoring repeated IDs
	// and keeping only that source's newest 200 events within 24 hours of now.
	AddDiagnostics(ctx context.Context, source diagnostics.Source, events []diagnostics.Event, now time.Time) error
	// ListDiagnostics returns matching events within 24 hours of now, newest first and bounded
	// (100 by default, at most 200).
	ListDiagnostics(ctx context.Context, filter diagnostics.Filter, now time.Time) ([]diagnostics.Entry, error)
	// PurgeDiagnostics deletes diagnostic events older than 24 hours before now.
	PurgeDiagnostics(ctx context.Context, now time.Time) error

	Stats(ctx context.Context) (Stats, error)

	Close() error
}

// ParseDay parses a YYYY-MM-DD date as UTC midnight.
func ParseDay(s string) (time.Time, error) { return time.Parse("2006-01-02", s) }
