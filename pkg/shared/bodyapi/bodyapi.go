// Package bodyapi is the contract between the main backend and the body service, the part that
// holds a user's scale readings and DEXA scans and computes their estimates.
//
// Every call carries two headers. X-Dexafix-Body is the body secret that the two services share.
// X-Dexafix-Body-Token is a short-lived token that the main backend signs with an Ed25519 key for
// one user and one scope; the body service only holds the public key, so it can check tokens but
// never make one. The token also carries the settings of the user's row that the estimates depend
// on, so the body service does not have to trust a request body for them.
//
// The package uses nothing but the standard library and pkg/models and pkg/estimate (pure data and
// maths); it imports neither a backend nor the store.
package bodyapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
)

const (
	// Prefix is the path every endpoint lives under.
	Prefix = "/body/v1"
	// HeaderSecret carries the secret the main backend and the body service share.
	HeaderSecret = "X-Dexafix-Body"
	// HeaderToken carries the signed token for the user and scope of one call.
	HeaderToken = "X-Dexafix-Body-Token"
	// HeaderTargetToken carries the second token of a call that involves two users (a move or a
	// claim): the one for the user who receives the reading.
	HeaderTargetToken = "X-Dexafix-Body-Target-Token"
	// Audience is what a token must name, so a token made for another service is not accepted.
	Audience = "DexaFix body"
	// MaxTokenAge is the longest a token may live. The signer sets it; the verifier refuses more.
	MaxTokenAge = 60 * time.Second
)

// Scope says what a token allows. Each scope includes the ones before it.
type Scope string

const (
	// ScopeRead reads one user's data.
	ScopeRead Scope = "read"
	// ScopeWrite also changes one user's data.
	ScopeWrite Scope = "write"
	// ScopeAdmin also deletes a user's data and, with subject 0, reads totals and lists users.
	ScopeAdmin Scope = "admin"
)

// The device scopes are not part of the ranking: a token of one of them allows nothing else, and the
// other scopes allow nothing of theirs. A token with a device scope names the device it is for
// (Claims.Device) and is accepted only for a request about that device.
const (
	// ScopeDeviceUnattributed reads and changes the weigh-ins of one shared device that nobody owns
	// yet (subject 0), and lists the readings taken on it. It is also the first token of a claim.
	ScopeDeviceUnattributed Scope = "device-unattributed"
	// ScopeDeviceMove moves a reading taken on one shared device. The token of a move has the user
	// the reading leaves as its subject; a second token of the same scope, for the user it goes to,
	// goes in HeaderTargetToken (also for a claim). With subject 0 it lists the readings taken on
	// the device.
	ScopeDeviceMove Scope = "device-move"
	// ScopeDeviceSleep stores the sleep minutes and records of one sleep mat and works with the
	// minutes of that mat that nobody owns yet (subject 0). A call that stores for or claims to a
	// user carries that user's write token in HeaderTargetToken.
	ScopeDeviceSleep Scope = "device-sleep"
)

// ScopeDiagnostics is the non-ranked scope for the body service's passive diagnostic snapshot: a
// token of it allows only that read, with subject 0, and a ranked scope allows nothing of it.
const ScopeDiagnostics Scope = "diagnostics"

// IsDevice reports whether s is one of the device scopes.
func (s Scope) IsDevice() bool {
	return s == ScopeDeviceUnattributed || s == ScopeDeviceMove || s == ScopeDeviceSleep
}

func (s Scope) rank() int {
	switch s {
	case ScopeRead:
		return 1
	case ScopeWrite:
		return 2
	case ScopeAdmin:
		return 3
	}
	return 0
}

// Allows reports whether a token of scope s may do what need asks for. A device scope allows only
// itself, and only together with a matching device: see Claims.AllowsDevice. The diagnostic scope
// is non-ranked too: it allows only itself, and no ranked scope allows it.
func (s Scope) Allows(need Scope) bool {
	if need.IsDevice() || s.IsDevice() {
		return false
	}
	if need == ScopeDiagnostics || s == ScopeDiagnostics {
		return s == ScopeDiagnostics && need == ScopeDiagnostics
	}
	return s.rank() > 0 && s.rank() >= need.rank()
}

// EstimateParams are the settings of a user's row that the estimates and the import of readings
// depend on. The main backend puts them in the token; the body service uses nothing else.
type EstimateParams struct {
	Timezone       string   `json:"timezone"`
	Ranking        []string `json:"ranking"`
	AthleteDefault bool     `json:"athlete_default"`
	HeightCm       *float64 `json:"height_cm,omitempty"`
	// WeightSmoothingOff and DexaCalibrationOff switch off parts of the estimates (see
	// estimate.Options). They are named so that a token without them means on.
	WeightSmoothingOff bool `json:"weight_smoothing_off,omitempty"`
	DexaCalibrationOff bool `json:"dexa_calibration_off,omitempty"`
}

// Location is the user's time zone; an empty or unknown name is UTC, as for a user.
func (p EstimateParams) Location() *time.Location {
	return models.User{Timezone: p.Timezone}.Location()
}

// Subject is who a call is for: the user's id and the settings the call may need.
type Subject struct {
	ID     int64
	Params EstimateParams
}

// Page selects a window of scans or readings, newest first. The zero value means all of them.
type Page struct {
	Limit        int       // at most this many; 0 means all
	Before       string    // continue after the cursor an earlier page returned
	Since, Until time.Time // inclusive bounds on the measurement time; zero means no bound
	Kind         string    // measurements only: the kind to list (models.Kind*); empty means every kind
	// Keys is for measurements only: list those that have at least one of these values, of any kind.
	// A page then holds at most Limit matches, and may be shorter (or empty) with a Next.
	Keys []string
	// Without is for measurements only: leave out those whose values are all among these keys.
	Without []string
	// WithoutKinds is for measurements only: leave out those of these kinds (models.Kind*).
	WithoutKinds []string
}

// Point is one value of one key at one time, for a chart.
type Point struct {
	T   time.Time `json:"t"`
	Key string    `json:"key"`
	V   float64   `json:"v"`
}

// MaxPoints is the most points one call returns: the newest ones when a user has more.
const MaxPoints = 20000

// ReconcileRequest is what a source (Withings, ...) returned for a user. The body service decides
// what to store (see the rules on plan in pkg/backend/body).
type ReconcileRequest struct {
	Source  string                `json:"source"`
	Fetched []models.ScaleReading `json:"fetched"`
	// Measurements are the other values of the same groups (blood pressure, temperature, pulse
	// wave velocity, ...) and the raw groups. The service sets their kind itself.
	Measurements []models.Measurement `json:"measurements,omitempty"`
	// DeviceRef is the reference of the shared device the readings were taken on (for example
	// "device:7"; at most MaxDeviceRef characters). Only the main backend sets it. The service stores
	// it in a plain column of the readings and measurements, so that the readings of a device can be
	// listed and moved. Empty for sources that have no shared device.
	DeviceRef string `json:"device_ref,omitempty"`
	// Devices are the devices the source lists as linked now. They are only kept, and never
	// removed by an import.
	Devices []models.Device `json:"devices,omitempty"`
	// Series are the signals of ECGs and the heart rate of days. They are only kept (an import
	// replaces a series with the same id and never removes one).
	Series []models.Series `json:"series,omitempty"`
	// Families are the families of measurements the source returned in full (models.Family*). A day
	// import removes only stored measurements of these; without it only "meas" counts.
	Families []string `json:"families,omitempty"`
	// InsertOnly leaves every stored reading and measurement as it is: one whose external id the
	// user has already counts as unchanged. For imports of files, whose external ids are the same
	// for everyone who has the file.
	InsertOnly bool     `json:"insert_only,omitempty"`
	Seen       []string `json:"seen"`
	DayMode    bool     `json:"day_mode"`
	Day        string   `json:"day,omitempty"` // YYYY-MM-DD, set when DayMode is
}

// MaxDeviceRef is the longest device reference.
const MaxDeviceRef = 64

// DeviceRef is the reference under which the readings taken on the shared device with this id are
// kept.
func DeviceRef(deviceID int64) string { return "device:" + strconv.FormatInt(deviceID, 10) }

// UnassignResult names the unassigned group a reading became, and when it was measured.
type UnassignResult struct {
	ID         int64     `json:"id"`
	MeasuredAt time.Time `json:"measured_at"`
}

// ImportResult reports what an import did.
type ImportResult struct {
	Imported    int      `json:"imported"`               // new readings stored
	Updated     int      `json:"updated"`                // existing readings whose values changed
	Unchanged   int      `json:"unchanged"`              // readings already stored with identical values
	Removed     int      `json:"removed"`                // stored readings the source no longer returns (day re-import only)
	Skipped     int      `json:"skipped"`                // days left alone because they hold manual readings
	SkippedDays []string `json:"skipped_days,omitempty"` // those days as YYYY-MM-DD

	MeasurementsImported int `json:"measurements_imported,omitempty"` // new measurements stored
	MeasurementsUpdated  int `json:"measurements_updated,omitempty"`  // stored measurements that changed
	MeasurementsRemoved  int `json:"measurements_removed,omitempty"`  // stored measurements the source no longer returns (day re-import only)
}

// UnattributedInput is a group of a shared device that nobody owns yet, to be stored. The token
// names the device; UntrustedTime marks a group whose time the device could not vouch for.
type UnattributedInput struct {
	MeasuredAt    time.Time                `json:"measured_at"`
	UntrustedTime bool                     `json:"untrusted_time,omitempty"`
	Group         models.UnattributedGroup `json:"group"`
}

// DeviceMoveRequest names the device (by its own identifier, for example a MAC address) that a moved
// reading or a claimed group must have been taken on. The body service checks it against the opened
// data, next to the device reference in the token and in SQL. The users come from the tokens only.
type DeviceMoveRequest struct {
	DeviceID string `json:"device_id"`
}

// PurgeRequest asks for the unattributed groups older than Days days to be deleted (subject 0, admin).
// The sleep purge uses it for unassigned sleep data.
type PurgeRequest struct {
	Days int `json:"days"`
}

// SleepPutRequest is what a sleep mat uploads: its device reference, the user it is stored for
// (0: nobody yet, which then needs no target token), and the minutes and summary/activity records of
// this upload. Minutes keep their own Detail flag (true for the CSV detail upload).
type SleepPutRequest struct {
	DeviceRef  string               `json:"device_ref"`
	TargetUser int64                `json:"target_user,omitempty"`
	Minutes    []models.SleepMinute `json:"minutes,omitempty"`
	Records    []models.SleepRecord `json:"records,omitempty"`
}

// SleepRange is a window [From, To) for claiming or deleting unassigned sleep data.
type SleepRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// SleepResult is what a sleep write, claim or delete did: the number of minutes and records.
type SleepResult struct {
	Minutes int `json:"minutes"`
	Records int `json:"records"`
}

// SleepClipPutRequest is a parsed snoring clip of a sleep device to store. The device is in the path
// and named in DeviceRef; TargetUser 0 means nobody owns the clip yet (no target token is needed).
// Audio is the clip as a 16-bit mono PCM WAV file for playback, at most models.MaxSleepClipAudio bytes.
type SleepClipPutRequest struct {
	DeviceRef  string    `json:"device_ref"`
	TargetUser int64     `json:"target_user,omitempty"`
	ClipID     string    `json:"clip_id"`
	Start      time.Time `json:"start"`
	DurationMs int64     `json:"duration_ms"`
	SampleRate int       `json:"sample_rate"`
	Shift      int       `json:"shift"`
	Aborted    bool      `json:"aborted"`
	Audio      []byte    `json:"audio"`
}

// SleepClipCount is what a clip claim, delete or purge did.
type SleepClipCount struct {
	Clips int `json:"clips"`
}

// Export is all of a user's scans, readings, measurements and sleep data. SleepClips holds the
// metadata of the user's clips; their audio is not part of the export.
type Export struct {
	DexaScans     []models.DexaScan     `json:"dexa_scans"`
	ScaleReadings []models.ScaleReading `json:"scale_readings"`
	Measurements  []models.Measurement  `json:"measurements"`
	Devices       []models.Device       `json:"devices"`
	SleepMinutes  []models.SleepMinute  `json:"sleep_minutes"`
	SleepRecords  []models.SleepRecord  `json:"sleep_records"`
	SleepClips    []models.SleepClip    `json:"sleep_clips"`
}

// Stats counts what the body service holds.
type Stats struct {
	DexaScans     int `json:"dexa_scans"`
	ScaleReadings int `json:"scale_readings"`
}

// DiagnosticsSnapshot is the body service's bounded recent operational events, newest first.
type DiagnosticsSnapshot struct {
	Events []diagnostics.Event `json:"events"`
}

// WithingsModelUser is one user the Withings model is fitted for. The body service knows nothing
// about people: it gets the id and what the formula needs (the height, the sex and the birth date, to
// work out the age on the day of each reading), and keeps none of it.
type WithingsModelUser struct {
	ID        int64      `json:"id"`
	HeightCm  *float64   `json:"height_cm,omitempty"`
	BirthDate *time.Time `json:"birth_date,omitempty"`
	Sex       string     `json:"sex,omitempty"` // models.SexMale, models.SexFemale, ...; empty when not known
}

// WithingsModelRequest asks for the Withings model of each of these users (subject 0, admin scope).
// Every user is fitted on their own readings: a scale's formulas depend on settings that the API does
// not show (athlete mode above all), so users are never pooled.
type WithingsModelRequest struct {
	Users []WithingsModelUser `json:"users"`
}

// WithingsModelUserResult is one user's model.
type WithingsModelUserResult struct {
	User  int64                  `json:"user"`
	Model estimate.WithingsModel `json:"model"`
}

// WithingsModelResult is the answer to WithingsModel, in the order of the request.
type WithingsModelResult struct {
	Users []WithingsModelUserResult `json:"users"`
}

// Error codes in an error answer.
const (
	CodeNotFound     = "not_found"
	CodeInvalid      = "invalid"
	CodeConflict     = "conflict"
	CodeUnauthorized = "unauthorized"
	CodeForbidden    = "forbidden"
	CodeUnavailable  = "unavailable"
	CodeInternal     = "internal"
)

// Error is an error answer. Compare with errors.Is against the Err* values below.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// Is lets errors.Is match any *Error with the same code to the sentinels below.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code && t.Message == ""
}

// Sentinels for errors.Is.
var (
	ErrNotFound     = &Error{Code: CodeNotFound}
	ErrInvalid      = &Error{Code: CodeInvalid}
	ErrConflict     = &Error{Code: CodeConflict}
	ErrUnauthorized = &Error{Code: CodeUnauthorized}
	ErrForbidden    = &Error{Code: CodeForbidden}
	ErrUnavailable  = &Error{Code: CodeUnavailable}
)

// StatusFor is the HTTP status that goes with a code.
func StatusFor(code string) int {
	switch code {
	case CodeNotFound:
		return http.StatusNotFound
	case CodeInvalid:
		return http.StatusBadRequest
	case CodeConflict:
		return http.StatusConflict
	case CodeUnauthorized:
		return http.StatusUnauthorized
	case CodeForbidden:
		return http.StatusForbidden
	case CodeUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}
