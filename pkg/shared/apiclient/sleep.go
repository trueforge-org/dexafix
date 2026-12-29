package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// Sleep data of a Withings Sleep mat (WSM02): the nights of one person, the detail of one night, the
// unassigned nights of a household owner and the device and sleeper management of an administrator.
// Night detail is always the signed-in person's own; an owner sees only the metadata of unassigned
// nights, never their values.

// SleepScorePart is one weighted part of a score, from 0 to 100.
type SleepScorePart struct {
	Name   string  `json:"name"`
	Value  float64 `json:"value"`
	Weight int     `json:"weight"`
}

// SleepScore is a score of 0 to 100 with the parts it is made of, or the reason it has none.
type SleepScore struct {
	Value      *int             `json:"value,omitempty"`
	Reason     string           `json:"reason,omitempty"`
	Components []SleepScorePart `json:"components,omitempty"`
}

// SleepStats summarises the minutes that had a usable value.
type SleepStats struct {
	Min     float64 `json:"min"`
	Avg     float64 `json:"avg"`
	Max     float64 `json:"max"`
	Minutes int     `json:"minutes"`
}

// SleepAFib is the mat's atrial fibrillation probability over the minutes asleep.
type SleepAFib struct {
	Max            int `json:"max"`
	HighMinutes    int `json:"high_minutes"`
	CoveredMinutes int `json:"covered_minutes"`
}

// SleepNightSummary is one session of a mat: a night, a nap or a rest. Durations are in minutes.
type SleepNightSummary struct {
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	DeviceRef string    `json:"device_ref,omitempty"`
	Kind      string    `json:"kind"`   // night, nap or rest
	Source    string    `json:"source"` // the label shown to the person, for example Sleep mat (Bed)

	InBedMinutes    int `json:"in_bed_minutes"`
	AsleepMinutes   int `json:"asleep_minutes"`
	AwakeMinutes    int `json:"awake_minutes"`
	OutOfBedMinutes int `json:"out_of_bed_minutes"`
	UnknownMinutes  int `json:"unknown_minutes"`
	LightMinutes    int `json:"light_minutes"`
	DeepMinutes     int `json:"deep_minutes"`
	REMMinutes      int `json:"rem_minutes"`

	SleepScore    SleepScore `json:"sleep_score"`
	RecoveryScore SleepScore `json:"recovery_score"`

	HR        *SleepStats `json:"hr,omitempty"`
	RR        *SleepStats `json:"rr,omitempty"`
	RMSSD     *SleepStats `json:"rmssd,omitempty"`
	SDNN      *SleepStats `json:"sdnn,omitempty"`
	Movement  *SleepStats `json:"movement,omitempty"`
	AHI       *SleepStats `json:"ahi,omitempty"`
	Breathing *SleepStats `json:"breathing,omitempty"`

	SnoringMinutes *int       `json:"snoring_minutes,omitempty"`
	AFib           *SleepAFib `json:"afib,omitempty"`
}

// SleepRecord is a summary or activity record of the night, as the mat sent it.
type SleepRecord struct {
	Kind       string    `json:"kind"`
	ExternalID string    `json:"external_id"`
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	Raw        string    `json:"raw,omitempty"`
}

// SleepNightDetail is one night with its minutes, records and the few values that are not part of
// the summary.
type SleepNightDetail struct {
	SleepNightSummary
	TimeToSleepMinutes     *int                 `json:"time_to_sleep_minutes,omitempty"`
	TimeToWakeUpMinutes    *int                 `json:"time_to_wake_up_minutes,omitempty"`
	Interruptions          int                  `json:"interruptions"`
	AwakeAfterOnsetMinutes int                  `json:"awake_after_onset_minutes"`
	Minutes                []models.SleepMinute `json:"minutes,omitempty"`
	Records                []SleepRecord        `json:"records,omitempty"`
}

// SleepOverview is the Sleep page of a person: the nights of the requested window, newest first,
// and the bed state now when the latest minutes are recent enough to say.
type SleepOverview struct {
	Days       int                 `json:"days"`
	Nights     []SleepNightSummary `json:"nights"`
	State      string              `json:"state,omitempty"`
	StateSince *time.Time          `json:"state_since,omitempty"`
	Mats       []SleepMatSummary   `json:"mats,omitempty"`
	Beds       []SleepBedSummary   `json:"beds,omitempty"`
}

// SleepMatSummary describes the signed-in person's own mat and most recent recorded night.
type SleepMatSummary struct {
	DeviceRef string            `json:"device_ref"`
	Label     string            `json:"label"`
	Current   bool              `json:"current"`
	State     string            `json:"state,omitempty"`
	Since     *time.Time        `json:"since,omitempty"`
	LastNight *SleepNightDetail `json:"last_night,omitempty"`
}

// SleepBedSummary carries only the occupancy results available to this viewer.
type SleepBedSummary struct {
	Mats   []SleepMatSummary `json:"mats"`
	Anyone *bool             `json:"anyone,omitempty"`
	Both   *bool             `json:"both,omitempty"`
}

// SleepSleeper maps a mat's wire sleeper id to a person over a half-open time range.
type SleepSleeper struct {
	WireID     int        `json:"wire_id"`
	UserID     int64      `json:"user_id"`
	Name       string     `json:"name"`
	Profile    bool       `json:"profile,omitempty"`
	ValidFrom  time.Time  `json:"valid_from"`
	ValidUntil *time.Time `json:"valid_until,omitempty"`
}

// SleepMember is an active member of the mat's household who may be mapped to it.
type SleepMember struct {
	UserID  int64  `json:"user_id"`
	Name    string `json:"name"`
	Owner   bool   `json:"owner,omitempty"`
	Profile bool   `json:"profile,omitempty"`
}

// SleepUnassignedNight is one group of unassigned minutes of a mat. It carries metadata only.
type SleepUnassignedNight struct {
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Minutes int       `json:"minutes"`
}

// SleepDevice is a Sleep mat as the Admin page and the owner's household page show it. Secrets are
// never part of it.
type SleepDevice struct {
	DeviceID   int64      `json:"device_id"`
	MAC        string     `json:"mac"`
	Label      string     `json:"label"`
	TimeZone   string     `json:"time_zone"`
	Enabled    bool       `json:"enabled"`
	Firmware   int        `json:"firmware"`
	Bootloader int        `json:"bootloader"`
	State      string     `json:"state"`
	LastSecure bool       `json:"last_secure"`
	LastSeen   *time.Time `json:"last_seen,omitempty"`
	LastUpload *time.Time `json:"last_upload,omitempty"`
	Settings   string     `json:"settings,omitempty"`
	// SnoringClips says that snoring clips are opted in for the mat.
	SnoringClips    bool             `json:"snoring_clips,omitempty"`
	UpdateAvailable int              `json:"update_available,omitempty"`
	Ind             SleepIndSettings `json:"ind"`

	HouseholdID int64  `json:"household_id,omitempty"`
	Household   string `json:"household,omitempty"`

	Maintenance *SleepMaintenance      `json:"maintenance,omitempty"`
	Members     []SleepMember          `json:"members"`
	Sleepers    []SleepSleeper         `json:"sleepers"`
	Unassigned  []SleepUnassignedNight `json:"unassigned,omitempty"`
}

// SleepMaintenance contains only capabilities and status, never network credentials or keys.
type SleepMaintenance struct {
	Wifi          string `json:"wifi,omitempty"`
	Bluetooth     string `json:"bluetooth,omitempty"`
	WifiCode      int    `json:"wifi_code,omitempty"`
	BluetoothCode int    `json:"bluetooth_code,omitempty"`
	CanWifi       bool   `json:"can_wifi,omitempty"`
	CanRekey      bool   `json:"can_rekey,omitempty"`
	CanCommand    bool   `json:"can_command,omitempty"`
}

// SleepMaintenanceForm queues a remote change for the next secure check-in.
type SleepMaintenanceForm struct {
	Action   string `json:"action"`
	SSID     string `json:"ssid,omitempty"`
	Password string `json:"password,omitempty"`
}

func (c *Client) HouseholdSleepMaintenance(ctx context.Context, userID, hid, id int64, f SleepMaintenanceForm) (DeviceResult, error) {
	var out DeviceResult
	err := c.Post(ctx, sleepDevicePath(sleepHouseholdPath(userID, hid, ""), id, "/maintenance"), f, &out)
	return out, err
}

func (c *Client) AdminSleepMaintenance(ctx context.Context, id int64, f SleepMaintenanceForm) (DeviceResult, error) {
	var out DeviceResult
	err := c.Post(ctx, sleepAdminPath(id, "/maintenance"), f, &out)
	return out, err
}

// SleepDevicesPage is the Sleep mats with the range of their unassigned nights.
type SleepDevicesPage struct {
	Devices []SleepDevice `json:"devices"`
	From    time.Time     `json:"from"`
	To      time.Time     `json:"to"`
}

// SleepIndSettings are the editable, non-secret settings sent in the mat's next session reply.
// A nil switch leaves the device default unchanged.
type SleepIndSettings struct {
	Locale       string `json:"lg,omitempty"`
	MuteMic      *bool  `json:"mm,omitempty"`
	Presence     *bool  `json:"ps,omitempty"`
	Apnea        *bool  `json:"apnea,omitempty"`
	HighFreqSync *bool  `json:"highfreqsync,omitempty"`
}

// SleepDeviceForm changes the label, the time zone, whether the mat may log in and whether it may
// record snoring clips.
type SleepDeviceForm struct {
	Label    string `json:"label"`
	TimeZone string `json:"time_zone"`
	Enabled  bool   `json:"enabled"`
	// SnoringClips opts the mat in to recording and storing snoring clips (bedroom audio).
	SnoringClips bool `json:"snoring_clips,omitempty"`
}

// SleepSleeperForm maps the sleeper of a mat, from From (zero: now); UserID 0 closes the open
// mapping.
type SleepSleeperForm struct {
	UserID int64     `json:"user_id"`
	From   time.Time `json:"from,omitempty"`
}

// SleepUnassignedForm claims or deletes the unassigned minutes in [From, To). ToUserID is the
// member the claim gives them to.
type SleepUnassignedForm struct {
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	ToUserID int64     `json:"to_user_id,omitempty"`
}

func sleepUserPath(userID int64, tail string) string {
	return "/users/" + strconv.FormatInt(userID, 10) + "/sleep" + tail
}

func sleepHouseholdPath(userID, householdID int64, tail string) string {
	return "/users/" + strconv.FormatInt(userID, 10) + "/households/" + strconv.FormatInt(householdID, 10) + "/sleep" + tail
}

func sleepAdminPath(id int64, tail string) string {
	if id == 0 {
		return "/admin/sleep"
	}
	return "/admin/sleep/" + strconv.FormatInt(id, 10) + tail
}

func sleepDevicePath(base string, deviceID int64, tail string) string {
	return base + "/" + strconv.FormatInt(deviceID, 10) + tail
}

// SleepOverview is the person's Sleep page: nights of the last days days (1 to 30).
func (c *Client) SleepOverview(ctx context.Context, userID int64, days int) (SleepOverview, error) {
	var out SleepOverview
	err := c.Get(ctx, sleepUserPath(userID, "?days="+strconv.Itoa(days)), &out)
	return out, err
}

// SleepNight is the detail of the person's night that begins at the Unix second at.
func (c *Client) SleepNight(ctx context.Context, userID, at int64, deviceRef ...string) (SleepNightDetail, error) {
	var out SleepNightDetail
	path := sleepUserPath(userID, "/nights/"+strconv.FormatInt(at, 10))
	if len(deviceRef) != 0 && deviceRef[0] != "" {
		path += "?" + (url.Values{"mat": {deviceRef[0]}}).Encode()
	}
	err := c.Get(ctx, path, &out)
	return out, err
}

// SleepClips returns the person's own snoring clips that start in [from, to), oldest first,
// without audio. A zero from and to asks for the default window.
func (c *Client) SleepClips(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepClip, error) {
	var out struct {
		Items []models.SleepClip `json:"items"`
	}
	err := c.Get(ctx, sleepUserPath(userID, "/clips")+sleepRangeQuery(from, to), &out)
	return out.Items, err
}

// SleepClipAudio opens the playback WAV of one of the person's own clips, forwarding a Range
// header. The caller reads and closes the response body.
func (c *Client) SleepClipAudio(ctx context.Context, userID, id int64, rangeHeader string) (*http.Response, error) {
	h := http.Header{}
	if rangeHeader != "" {
		h.Set("Range", rangeHeader)
	}
	return c.Raw(ctx, http.MethodGet, sleepUserPath(userID, "/clips/"+strconv.FormatInt(id, 10)), nil, h)
}

func sleepRangeQuery(from, to time.Time) string {
	if from.IsZero() || to.IsZero() {
		return ""
	}
	q := url.Values{}
	q.Set("from", from.UTC().Format(time.RFC3339Nano))
	q.Set("to", to.UTC().Format(time.RFC3339Nano))
	return "?" + q.Encode()
}

// HouseholdSleep is the owner's view of the household's Sleep mats and their unassigned nights. A
// zero from and to asks for the default window.
func (c *Client) HouseholdSleep(ctx context.Context, userID, householdID int64, from, to time.Time) (SleepDevicesPage, error) {
	var out SleepDevicesPage
	err := c.Get(ctx, sleepHouseholdPath(userID, householdID, sleepRangeQuery(from, to)), &out)
	return out, err
}

// HouseholdSleepSettings saves the non-secret sleep settings of a mat in the owner's household.
func (c *Client) HouseholdSleepSettings(ctx context.Context, userID, householdID, deviceID int64, f SleepIndSettings) (DeviceResult, error) {
	var out DeviceResult
	err := c.Post(ctx, sleepDevicePath(sleepHouseholdPath(userID, householdID, ""), deviceID, "/settings"), f, &out)
	return out, err
}

// HouseholdSleepSave saves a mat's label, time zone and enabled flag.
func (c *Client) HouseholdSleepSave(ctx context.Context, userID, householdID, deviceID int64, f SleepDeviceForm) (DeviceResult, error) {
	var out DeviceResult
	err := c.Post(ctx, sleepDevicePath(sleepHouseholdPath(userID, householdID, ""), deviceID, ""), f, &out)
	return out, err
}

// HouseholdSleepDelete removes a mat; uploaded nights stay with their owners.
func (c *Client) HouseholdSleepDelete(ctx context.Context, userID, householdID, deviceID int64) (DeviceResult, error) {
	var out DeviceResult
	_, err := c.Do(ctx, http.MethodDelete, sleepDevicePath(sleepHouseholdPath(userID, householdID, ""), deviceID, ""), nil, &out)
	return out, err
}

// HouseholdSleepSleeper maps the open sleeper of a mat, or closes it with UserID 0.
func (c *Client) HouseholdSleepSleeper(ctx context.Context, userID, householdID, deviceID int64, f SleepSleeperForm) (DeviceResult, error) {
	var out DeviceResult
	err := c.Post(ctx, sleepDevicePath(sleepHouseholdPath(userID, householdID, ""), deviceID, "/sleeper"), f, &out)
	return out, err
}

// HouseholdSleepClaim assigns unassigned nights to a member of the household.
func (c *Client) HouseholdSleepClaim(ctx context.Context, userID, householdID, deviceID int64, f SleepUnassignedForm) (DeviceResult, error) {
	var out DeviceResult
	err := c.Post(ctx, sleepDevicePath(sleepHouseholdPath(userID, householdID, ""), deviceID, "/unassigned/claim"), f, &out)
	return out, err
}

// HouseholdSleepDeleteUnassigned deletes unassigned nights of a mat.
func (c *Client) HouseholdSleepDeleteUnassigned(ctx context.Context, userID, householdID, deviceID int64, f SleepUnassignedForm) (DeviceResult, error) {
	var out DeviceResult
	err := c.Post(ctx, sleepDevicePath(sleepHouseholdPath(userID, householdID, ""), deviceID, "/unassigned/delete"), f, &out)
	return out, err
}

// AdminSleep lists every Sleep mat with its sleepers and unassigned nights.
func (c *Client) AdminSleep(ctx context.Context) (SleepDevicesPage, error) {
	var out SleepDevicesPage
	err := c.Get(ctx, sleepAdminPath(0, ""), &out)
	return out, err
}

// AdminSleepSave saves a mat's label, time zone and enabled flag.
func (c *Client) AdminSleepSave(ctx context.Context, id int64, f SleepDeviceForm) (AdminResult, error) {
	var out AdminResult
	err := c.Post(ctx, sleepAdminPath(id, ""), f, &out)
	return out, err
}

// AdminSleepDelete removes a mat; uploaded nights stay with their owners.
func (c *Client) AdminSleepDelete(ctx context.Context, id int64) (AdminResult, error) {
	var out AdminResult
	_, err := c.Do(ctx, http.MethodDelete, sleepAdminPath(id, ""), nil, &out)
	return out, err
}

// AdminSleepSleeper maps the open sleeper of a mat, or closes it with UserID 0.
func (c *Client) AdminSleepSleeper(ctx context.Context, id int64, f SleepSleeperForm) (AdminResult, error) {
	var out AdminResult
	err := c.Post(ctx, sleepAdminPath(id, "/sleeper"), f, &out)
	return out, err
}

// AdminSleepClaim assigns unassigned nights to a member of the mat's household.
func (c *Client) AdminSleepClaim(ctx context.Context, id int64, f SleepUnassignedForm) (AdminResult, error) {
	var out AdminResult
	err := c.Post(ctx, sleepAdminPath(id, "/unassigned/claim"), f, &out)
	return out, err
}

// AdminSleepDeleteUnassigned deletes unassigned nights of a mat.
func (c *Client) AdminSleepDeleteUnassigned(ctx context.Context, id int64, f SleepUnassignedForm) (AdminResult, error) {
	var out AdminResult
	err := c.Post(ctx, sleepAdminPath(id, "/unassigned/delete"), f, &out)
	return out, err
}

// AdminSleepSettings saves only the mat settings, independently of its name and sync switch.
func (c *Client) AdminSleepSettings(ctx context.Context, id int64, f SleepIndSettings) (AdminResult, error) {
	var out AdminResult
	err := c.Post(ctx, sleepAdminPath(id, "/settings"), f, &out)
	return out, err
}
