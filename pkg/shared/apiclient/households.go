package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Households: the users who share devices (design section 24). The backend decides who may see and
// change what. A change answers a DeviceResult; one that needs a second factor first fails with
// CodeStepUp (see StepUp).

// The answers to an invitation.
const (
	HouseholdAccept  = "accept"
	HouseholdDecline = "decline"
)

// Who may create a household (the household_creation setting).
const (
	HouseholdsByAdmins = "admins"
	HouseholdsByUsers  = "users"
)

// MyHousehold is a household the person is an active member of.
type MyHousehold struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Owner bool   `json:"owner"`
	// Waiting counts the unassigned weigh-ins of its scales; owners only.
	Waiting int `json:"waiting,omitempty"`
}

// HouseholdInvite is an invitation that waits for the person's answer.
type HouseholdInvite struct {
	HouseholdID int64     `json:"household_id"`
	Name        string    `json:"name"`
	InvitedBy   string    `json:"invited_by,omitempty"`
	At          time.Time `json:"at"`
}

// HouseholdsPage is the person's households and invitations.
type HouseholdsPage struct {
	Households []MyHousehold     `json:"households"`
	Invites    []HouseholdInvite `json:"invites"`
	// CanCreate says whether the person may make a household now.
	CanCreate bool `json:"can_create"`
}

// HouseholdPerson is an active member.
type HouseholdPerson struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	Owner  bool   `json:"owner"`
	// Missing names what keeps the person from being sent to a scale of the household; owners see
	// it for everyone, others for themselves.
	Missing string `json:"missing,omitempty"`
	// Profile marks a guest or child profile, which only owners see.
	Profile bool `json:"profile,omitempty"`
}

// HouseholdScale is a scale of a household. The capture fields and PlacesTaken (how many of the
// scale's 8 places are in use) are for owners only.
type HouseholdScale struct {
	DeviceID     int64      `json:"device_id"`
	Label        string     `json:"label"`
	TimeZone     string     `json:"time_zone"`
	Enabled      bool       `json:"enabled"`
	Battery      *int       `json:"battery,omitempty"`
	LastSeenAt   *time.Time `json:"last_seen_at,omitempty"`
	CanCapture   bool       `json:"can_capture,omitempty"`
	CaptureState string     `json:"capture_state,omitempty"`
	CaptureError string     `json:"capture_error,omitempty"`
	PlacesTaken  int        `json:"places_taken,omitempty"`
}

// HouseholdMat is a Sleep mat of a household. Owner says whether the person looking owns the
// household.
type HouseholdMat struct {
	DeviceID    int64      `json:"device_id"`
	HouseholdID int64      `json:"household_id"`
	Label       string     `json:"label"`
	TimeZone    string     `json:"time_zone"`
	Enabled     bool       `json:"enabled"`
	LastSeenAt  *time.Time `json:"last_seen_at,omitempty"`
	Owner       bool       `json:"owner"`
}

// HouseholdView is one household. A member who is not an owner sees only the owners and themselves.
type HouseholdView struct {
	ID      int64             `json:"id"`
	Name    string            `json:"name"`
	Owner   bool              `json:"owner"`
	Members []HouseholdPerson `json:"members"`
	Scales  []HouseholdScale  `json:"scales"`
	Mats    []HouseholdMat    `json:"mats"`
}

// HouseholdWaiting is a page of the unassigned weigh-ins of all the scales of a household, newest
// first. Next asks for the older ones. Unread names the scales that could not be read.
type HouseholdWaiting struct {
	Weighins []DeviceWeighIn `json:"weigh_ins"`
	Next     string          `json:"next,omitempty"`
	Unread   []string        `json:"unread,omitempty"`
}

// HouseholdForm names a new household, or renames one.
type HouseholdForm struct {
	Name string `json:"name"`
	// FirstOwner (administrator only) is the username or e-mail address of the first owner; empty
	// makes the administrator it.
	FirstOwner string `json:"first_owner,omitempty"`
}

// HouseholdResult answers the creation of a household.
type HouseholdResult struct {
	ID      int64  `json:"id,omitempty"`
	Message string `json:"message,omitempty"`
	Refused bool   `json:"refused,omitempty"`
}

// HouseholdOwnerForm gives or takes the owner role.
type HouseholdOwnerForm struct {
	UserID int64 `json:"user_id"`
	Owner  bool  `json:"owner"`
}

// HouseholdMembersForm is one change of the members: exactly one of Invite, Cancel, Add, Remove and
// Owner is set. Invite and Cancel (which withdraws an invitation) are a username or an e-mail
// address; Add (administrator only) is one too, and makes an active member at once.
type HouseholdMembersForm struct {
	Invite string              `json:"invite,omitempty"`
	Cancel string              `json:"cancel,omitempty"`
	Add    string              `json:"add,omitempty"`
	Remove int64               `json:"remove,omitempty"`
	Owner  *HouseholdOwnerForm `json:"owner,omitempty"`
}

// HouseholdAnswer accepts or declines an invitation.
type HouseholdAnswer struct {
	Action string `json:"action"`
}

// AdminHouseholdPerson is a member in any state as an administrator sees them.
type AdminHouseholdPerson struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Owner    bool   `json:"owner"`
	State    string `json:"state"`
	// Profile marks a guest or child profile: a person who cannot sign in, with no username.
	Profile bool `json:"profile,omitempty"`
}

// AdminHousehold is a household on the Admin page. NoOwner flags one whose last owner's account was
// deleted.
type AdminHousehold struct {
	ID      int64                  `json:"id"`
	Name    string                 `json:"name"`
	Members []AdminHouseholdPerson `json:"members"`
	Scales  []HouseholdScale       `json:"scales"`
	Mats    []HouseholdMat         `json:"mats"`
	NoOwner bool                   `json:"no_owner,omitempty"`
}

// AdminHouseholdsPage is every household and who may create one.
type AdminHouseholdsPage struct {
	Creation   string           `json:"creation"`
	Households []AdminHousehold `json:"households"`
}

// HouseholdSettingsForm sets who may create a household.
type HouseholdSettingsForm struct {
	Creation string `json:"creation"`
}

// FirmwareSettingsForm sets how many days firmware is kept (0: without end).
type FirmwareSettingsForm struct {
	Days int `json:"days"`
}

// YOWBindForm puts an unbound scale in a household.
type YOWBindForm struct {
	HouseholdID int64 `json:"household_id"`
}

func householdsPath(userID int64, tail string) string {
	return "/users/" + strconv.FormatInt(userID, 10) + "/households" + tail
}

func householdPath(userID, householdID int64, tail string) string {
	return householdsPath(userID, "/"+strconv.FormatInt(householdID, 10)+tail)
}

func householdDevicePath(userID, householdID, deviceID int64, tail string) string {
	return householdPath(userID, householdID, "/devices/"+strconv.FormatInt(deviceID, 10)+tail)
}

func adminHouseholdPath(householdID int64, tail string) string {
	return "/admin/households/" + strconv.FormatInt(householdID, 10) + tail
}

func (c *Client) householdDo(ctx context.Context, method, path string, in any) (DeviceResult, error) {
	var out DeviceResult
	_, err := c.Do(ctx, method, path, in, &out)
	return out, err
}

// Households is the person's households and invitations.
func (c *Client) Households(ctx context.Context, userID int64) (HouseholdsPage, error) {
	var out HouseholdsPage
	err := c.Get(ctx, householdsPath(userID, ""), &out)
	return out, err
}

// CreateHousehold makes a household with the person as its owner.
func (c *Client) CreateHousehold(ctx context.Context, userID int64, name string) (HouseholdResult, error) {
	var out HouseholdResult
	err := c.Post(ctx, householdsPath(userID, ""), HouseholdForm{Name: name}, &out)
	return out, err
}

// Household is one household of the person.
func (c *Client) Household(ctx context.Context, userID, householdID int64) (HouseholdView, error) {
	var out HouseholdView
	err := c.Get(ctx, householdPath(userID, householdID, ""), &out)
	return out, err
}

// HouseholdWaiting is the unassigned weigh-ins of the household's scales (owners). before is the
// Next of the page before, or empty.
func (c *Client) HouseholdWaiting(ctx context.Context, userID, householdID int64, before string) (HouseholdWaiting, error) {
	var out HouseholdWaiting
	tail := "/unassigned"
	if before != "" {
		tail += "?" + url.Values{"before": {before}}.Encode()
	}
	err := c.Get(ctx, householdPath(userID, householdID, tail), &out)
	return out, err
}

// HouseholdAssign gives an unassigned weigh-in of a scale of the household to a member (owners).
func (c *Client) HouseholdAssign(ctx context.Context, userID, householdID, deviceID, weighInID, toUserID int64) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, householdDevicePath(userID, householdID, deviceID, "/unassigned/"+strconv.FormatInt(weighInID, 10)+"/assign"),
		DeviceAssignForm{ToUserID: toUserID})
}

// HouseholdDiscard deletes an unassigned weigh-in of a scale of the household (owners).
func (c *Client) HouseholdDiscard(ctx context.Context, userID, householdID, deviceID, weighInID int64) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodDelete, householdDevicePath(userID, householdID, deviceID, "/unassigned/"+strconv.FormatInt(weighInID, 10)), nil)
}

// RenameHousehold changes the name (owners).
func (c *Client) RenameHousehold(ctx context.Context, userID, householdID int64, name string) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, householdPath(userID, householdID, ""), HouseholdForm{Name: name})
}

// DeleteHousehold removes the household and its scales (owners, with step-up).
func (c *Client) DeleteHousehold(ctx context.Context, userID, householdID int64) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodDelete, householdPath(userID, householdID, ""), nil)
}

// HouseholdMembers changes the members (owners).
func (c *Client) HouseholdMembers(ctx context.Context, userID, householdID int64, f HouseholdMembersForm) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, householdPath(userID, householdID, "/members"), f)
}

// HouseholdInviteAnswer accepts or declines an invitation.
func (c *Client) HouseholdInviteAnswer(ctx context.Context, userID, householdID int64, action string) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, householdPath(userID, householdID, "/answer"), HouseholdAnswer{Action: action})
}

// HouseholdLeave leaves a household.
func (c *Client) HouseholdLeave(ctx context.Context, userID, householdID int64) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, householdPath(userID, householdID, "/leave"), nil)
}

// HouseholdSaveScale saves the label, time zone and enabled flag of a scale (owners).
func (c *Client) HouseholdSaveScale(ctx context.Context, userID, householdID, deviceID int64, f YOWScaleForm) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, householdDevicePath(userID, householdID, deviceID, ""), f)
}

// HouseholdDeleteScale removes a scale (owners, with step-up).
func (c *Client) HouseholdDeleteScale(ctx context.Context, userID, householdID, deviceID int64) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodDelete, householdDevicePath(userID, householdID, deviceID, ""), nil)
}

// HouseholdCapture asks for the scale's settings to be captured from Withings again (owners).
func (c *Client) HouseholdCapture(ctx context.Context, userID, householdID, deviceID int64) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, householdDevicePath(userID, householdID, deviceID, "/capture"), nil)
}

// AdminHouseholds lists every household.
func (c *Client) AdminHouseholds(ctx context.Context) (AdminHouseholdsPage, error) {
	var out AdminHouseholdsPage
	err := c.Get(ctx, "/admin/households", &out)
	return out, err
}

// AdminCreateHousehold makes a household, for another user when f.FirstOwner names one.
func (c *Client) AdminCreateHousehold(ctx context.Context, f HouseholdForm) (HouseholdResult, error) {
	var out HouseholdResult
	err := c.Post(ctx, "/admin/households", f, &out)
	return out, err
}

// AdminRenameHousehold changes the name of any household.
func (c *Client) AdminRenameHousehold(ctx context.Context, householdID int64, name string) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, adminHouseholdPath(householdID, ""), HouseholdForm{Name: name})
}

// AdminDeleteHousehold removes any household and its scales (with step-up).
func (c *Client) AdminDeleteHousehold(ctx context.Context, householdID int64) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodDelete, adminHouseholdPath(householdID, ""), nil)
}

// AdminHouseholdMembers changes the members of any household.
func (c *Client) AdminHouseholdMembers(ctx context.Context, householdID int64, f HouseholdMembersForm) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, adminHouseholdPath(householdID, "/members"), f)
}

// AdminHouseholdSettings sets who may create a household.
func (c *Client) AdminHouseholdSettings(ctx context.Context, f HouseholdSettingsForm) (AdminResult, error) {
	return c.adminDo(ctx, http.MethodPost, "/admin/households/settings", f)
}

// AdminFirmwareSettings saves the firmware retention setting.
func (c *Client) AdminFirmwareSettings(ctx context.Context, f FirmwareSettingsForm) (AdminResult, error) {
	return c.adminDo(ctx, http.MethodPost, "/admin/yow/firmware/settings", f)
}

// AdminYOWBind puts an unbound scale in a household.
func (c *Client) AdminYOWBind(ctx context.Context, deviceID, householdID int64) (AdminResult, error) {
	return c.adminDo(ctx, http.MethodPost, yowScalePath(deviceID, "/household"), YOWBindForm{HouseholdID: householdID})
}

// StepUp reports whether the person has to enter a code before a risky change.
func (c *Client) StepUp(ctx context.Context, userID int64) (bool, error) {
	var out struct {
		Needed bool `json:"needed"`
	}
	err := c.Get(ctx, "/users/"+strconv.FormatInt(userID, 10)+"/step-up", &out)
	return out.Needed, err
}

// StepUpVerify checks a code for risky changes. On success the proof cookie is relayed.
func (c *Client) StepUpVerify(ctx context.Context, userID int64, code string) (SecondStep, error) {
	var o SecondStep
	err := c.Post(ctx, "/users/"+strconv.FormatInt(userID, 10)+"/step-up", map[string]string{"code": code}, &o)
	return o, err
}
