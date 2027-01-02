package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
)

// The YOW scales of the Admin page (design section 8). The scale's secret is never part of any of
// these: it goes in once, in an enrolment record, and is never returned.

// YOWCapture is the state of the capture of a scale's settings from Withings.
type YOWCapture struct {
	State string `json:"state"` // "", "pending", "captured" or "failed"
	At    string `json:"at,omitempty"`
	Error string `json:"error,omitempty"`
}

// YOWCaptured is one person of the roster captured from Withings. A slot with their number puts a
// member in their place.
type YOWCaptured struct {
	YOWUserID int64  `json:"yow_user_id"`
	ShortName string `json:"short_name"`
	Name      string `json:"name,omitempty"`
}

// YOWSlot is a person's place on a scale. In a request either UserID or Username names the person;
// YOWUserID 0 takes the lowest free number.
type YOWSlot struct {
	SlotOptions
	YOWUserID int    `json:"yow_user_id"`
	UserID    int64  `json:"user_id"`
	Username  string `json:"username,omitempty"`
	Name      string `json:"name,omitempty"`
	ShortName string `json:"short_name"`
	Screens   string `json:"screens,omitempty"`
	// BodyType is "standard", "athlete" or empty (no choice).
	BodyType  string `json:"body_type,omitempty"`
	Pacemaker bool   `json:"pacemaker,omitempty"`
	// ReferenceKg (requests only) is the weight to recognise the person by until a reading of theirs
	// replaces it. It is never returned: it is the person's body data.
	ReferenceKg float64 `json:"reference_kg,omitempty"`
	// Missing (answers only) names what keeps the person from being sent to the scale.
	Missing string `json:"missing,omitempty"`
}

// YOWScale is a scale as the Admin page shows it.
type YOWScale struct {
	ID           int64      `json:"id"`
	MAC          string     `json:"mac"`
	Model        string     `json:"model"`
	ModelLabel   string     `json:"model_label"`
	Label        string     `json:"label"`
	Firmware     int        `json:"firmware"`
	Transport    string     `json:"transport"` // "ble" or "classic"
	OwnerHost    string     `json:"owner_host,omitempty"`
	TimeZone     string     `json:"time_zone"`
	LastSeen     string     `json:"last_seen,omitempty"`
	Battery      *int       `json:"battery,omitempty"`
	Capture      YOWCapture `json:"capture"`
	NeedsCapture bool       `json:"needs_capture"`
	// CanCapture is false for the models that keep their own list of people.
	CanCapture bool          `json:"can_capture"`
	Captured   []YOWCaptured `json:"captured,omitempty"`
	ScaleOptions
	// CanBodyType: the scale picks its body-fat calculation by each person's body type.
	CanBodyType  bool      `json:"can_body_type,omitempty"`
	CanPacemaker bool      `json:"can_pacemaker,omitempty"`
	Enabled      bool      `json:"enabled"`
	Slots        []YOWSlot `json:"slots"`
	// HouseholdID and Household are the household the scale is bound to; 0 for none.
	HouseholdID int64  `json:"household_id,omitempty"`
	Household   string `json:"household,omitempty"`
	// Members are the active members of the household, on a slot or not.
	Members []YOWMember `json:"members,omitempty"`
}

// YOWMember is an active member of the household of a scale.
type YOWMember struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Owner    bool   `json:"owner"`
}

// YOWEnrollForm is a pasted enrolment record; it holds the scale's secret.
type YOWEnrollForm struct {
	Device   json.RawMessage `json:"device"`
	Label    string          `json:"label"`
	TimeZone string          `json:"time_zone"`
}

// YOWScaleForm changes the label, the time zone and whether the scale may log in.
type YOWScaleForm struct {
	Label    string `json:"label"`
	TimeZone string `json:"time_zone"`
	Enabled  bool   `json:"enabled"`
}

// YOWSlotsResult answers a change of the slots: the scale as it is now, and a message when the
// change was refused or when it did more than was asked (a member was added).
type YOWSlotsResult struct {
	Scale   *YOWScale `json:"scale,omitempty"`
	Message string    `json:"message,omitempty"`
}

// YOWEnrollResult answers an enrolment.
type YOWEnrollResult struct {
	Scale   *YOWScale `json:"scale,omitempty"`
	Message string    `json:"message,omitempty"`
}

func yowScalePath(id int64, tail string) string {
	return "/admin/yow/scales/" + strconv.FormatInt(id, 10) + tail
}

// AdminYOWScales lists the scales.
func (c *Client) AdminYOWScales(ctx context.Context) ([]YOWScale, error) {
	var out []YOWScale
	if err := c.Get(ctx, "/admin/yow/scales", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// AdminYOWEnroll enrols a scale from a record.
func (c *Client) AdminYOWEnroll(ctx context.Context, f YOWEnrollForm) (YOWEnrollResult, error) {
	var out YOWEnrollResult
	err := c.Post(ctx, "/admin/yow/scales/enroll", f, &out)
	return out, err
}

// AdminYOWSaveScale saves the label, the time zone and the enabled flag.
func (c *Client) AdminYOWSaveScale(ctx context.Context, id int64, f YOWScaleForm) (AdminResult, error) {
	return c.adminDo(ctx, http.MethodPost, yowScalePath(id, ""), f)
}

// AdminYOWDeleteScale removes a scale; its readings stay.
func (c *Client) AdminYOWDeleteScale(ctx context.Context, id int64) (AdminResult, error) {
	return c.adminDo(ctx, http.MethodDelete, yowScalePath(id, ""), nil)
}

// AdminYOWSaveSlots replaces the slots of a scale.
func (c *Client) AdminYOWSaveSlots(ctx context.Context, id int64, slots []YOWSlot) (YOWSlotsResult, error) {
	var out YOWSlotsResult
	err := c.Post(ctx, yowScalePath(id, "/slots"), slots, &out)
	return out, err
}

// AdminYOWCapture asks for the scale's settings to be captured from Withings again.
func (c *Client) AdminYOWCapture(ctx context.Context, id int64) (AdminResult, error) {
	return c.adminDo(ctx, http.MethodPost, yowScalePath(id, "/capture"), nil)
}

// AdminYOWSetup saves or clears a scale-wide setup override.
func (c *Client) AdminYOWSetup(ctx context.Context, id int64, f ScaleSetupForm) (DeviceResult, error) {
	return c.deviceDo(ctx, yowScalePath(id, "/setup"), f)
}
