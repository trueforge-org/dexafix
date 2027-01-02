package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Shared devices: the Scales page of a person and of a household owner (design section 8). The
// users who may see what, and what a change needs, are decided by the backend.

// MyDevice is a scale of a household the person is an active member of.
type MyDevice struct {
	ScreenNames []ScreenOption `json:"screen_names,omitempty"`
	Pacemaker   *bool          `json:"pacemaker,omitempty"`
	Features    []ScaleFeature `json:"features,omitempty"`
	DeviceID    int64          `json:"device_id"`
	HouseholdID int64          `json:"household_id"`
	Label       string         `json:"label"`
	ShortName   string         `json:"short_name,omitempty"`
	Screens     string         `json:"screens,omitempty"`
	BodyType    string         `json:"body_type,omitempty"`
	Owner       bool           `json:"owner"`
}

// ScreenOption is a named screen in a scale's configuration.
type ScreenOption struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type ScreenChoiceView struct {
	Fixed       ScreenOption   `json:"fixed"`
	Shown       []ScreenOption `json:"shown"`
	Hidden      []ScreenOption `json:"hidden"`
	Locked      bool           `json:"locked,omitempty"`
	UseDefaults bool           `json:"use_defaults"`
	Stored      string         `json:"stored,omitempty"`
}

type ScaleFeature struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type SlotOptions struct {
	ScreenChoice *ScreenChoiceView `json:"screen_choice,omitempty"`
	Features     []ScaleFeature    `json:"features,omitempty"`
}

type ScaleSetupValues struct {
	IMT int64 `json:"imt"`
	F   int64 `json:"f"`
	G   int64 `json:"g"`
}

type ScaleSetupSettings struct {
	Values   *ScaleSetupValues `json:"values,omitempty"`
	Source   string            `json:"source"`
	Editable bool              `json:"editable"`
	Override bool              `json:"override,omitempty"`
}

type ScaleSetupInput struct {
	IMT *int64 `json:"imt"`
	F   *int64 `json:"f"`
	G   *int64 `json:"g"`
}

type ScaleSetupForm struct {
	Values *ScaleSetupInput `json:"values,omitempty"`
	Reset  bool             `json:"reset,omitempty"`
}

type ScaleOptions struct {
	CanChoose              bool                `json:"can_choose_screens"`
	CompositionNeedsScreen bool                `json:"composition_needs_screen,omitempty"`
	Catalogue              []ScreenOption      `json:"screen_catalogue,omitempty"`
	NewScreenChoice        *ScreenChoiceView   `json:"new_screen_choice,omitempty"`
	Setup                  *ScaleSetupSettings `json:"setup,omitempty"`
}

// DeviceWeighIn is a weigh-in of a device that nobody owns. The weight is set only for an owner of
// the device.
type DeviceWeighIn struct {
	ID          int64     `json:"id"`
	DeviceID    int64     `json:"device_id"`
	Label       string    `json:"label,omitempty"`
	MeasuredAt  time.Time `json:"measured_at"`
	WeightKg    *float64  `json:"weight_kg,omitempty"`
	FatRatioPct *float64  `json:"fat_ratio_pct,omitempty"`
	// Reason says why it has no owner; set in a household's list.
	Reason string `json:"reason,omitempty"`
}

// ReceivedReading is a reading of the person that somebody else moved or assigned to them, and that
// they can send back.
type ReceivedReading struct {
	ReadingID  int64     `json:"reading_id"`
	DeviceID   int64     `json:"device_id"`
	Label      string    `json:"label"`
	By         string    `json:"by,omitempty"`
	At         time.Time `json:"at"`
	MeasuredAt time.Time `json:"measured_at"`
	WeightKg   *float64  `json:"weight_kg,omitempty"`
}

// DeviceNotice is something the person is told about a device or a household.
type DeviceNotice struct {
	ID          int64     `json:"id"`
	DeviceID    int64     `json:"device_id"`
	HouseholdID int64     `json:"household_id,omitempty"`
	Kind        string    `json:"kind"`
	Text        string    `json:"text"`
	At          time.Time `json:"at"`
	Read        bool      `json:"read"`
}

// DevicesPage is what the person's Scales page shows.
type DevicesPage struct {
	Devices    []MyDevice        `json:"devices"`
	Mats       []HouseholdMat    `json:"mats"`
	Unassigned []DeviceWeighIn   `json:"unassigned"`
	Received   []ReceivedReading `json:"received"`
	Notices    []DeviceNotice    `json:"notices"`
}

// DevicePerson is an active member as an owner sees them.
type DevicePerson struct {
	SlotOptions
	UserID    int64  `json:"user_id"`
	Name      string `json:"name"`
	ShortName string `json:"short_name,omitempty"`
	Screens   string `json:"screens,omitempty"`
	BodyType  string `json:"body_type,omitempty"`
	Pacemaker bool   `json:"pacemaker,omitempty"`
	Owner     bool   `json:"owner"`
	// Missing names what keeps the person from being sent to the device.
	Missing string `json:"missing,omitempty"`
}

// DeviceOwnerReading is a reading taken on the device. It carries weight and fat percentage only.
type DeviceOwnerReading struct {
	ID          int64     `json:"id"`
	UserID      int64     `json:"user_id"`
	MeasuredAt  time.Time `json:"measured_at"`
	WeightKg    *float64  `json:"weight_kg,omitempty"`
	FatRatioPct *float64  `json:"fat_ratio_pct,omitempty"`
	MovedFrom   int64     `json:"moved_from,omitempty"`
}

// OwnerDeviceView is what an owner sees of a device: its members, the readings taken on it in the
// last 90 days (a page of them; Next asks for the older ones) and, on the first page, the weigh-ins
// nobody owns.
type OwnerDeviceView struct {
	ScaleOptions
	HouseholdID int64  `json:"household_id"`
	DeviceID    int64  `json:"device_id"`
	Label       string `json:"label"`
	// CanBodyType says that the scale picks its body-fat calculation by each member's body type.
	CanBodyType  bool                 `json:"can_body_type,omitempty"`
	CanPacemaker bool                 `json:"can_pacemaker,omitempty"`
	Members      []DevicePerson       `json:"members"`
	Readings     []DeviceOwnerReading `json:"readings"`
	Next         string               `json:"next,omitempty"`
	Unassigned   []DeviceWeighIn      `json:"unassigned"`
	// WaitingNext asks for the older unassigned weigh-ins.
	WaitingNext string `json:"waiting_next,omitempty"`
}

// DeviceResult answers a change. Refused says that nothing (or not everything) was done, and Message
// why; Done counts the readings moved.
type DeviceResult struct {
	Message string `json:"message,omitempty"`
	Refused bool   `json:"refused,omitempty"`
	Done    int    `json:"done,omitempty"`
}

// The actions on an unassigned weigh-in.
const (
	DeviceClaim  = "claim"
	DeviceReject = "reject"
)

// DeviceAction is one of the actions above.
type DeviceAction struct {
	Action string `json:"action"`
}

// DeviceMoveForm moves readings taken on the device to another member.
type DeviceMoveForm struct {
	ReadingIDs []int64 `json:"reading_ids"`
	ToUserID   int64   `json:"to_user_id"`
}

// DeviceAssignForm gives an unassigned weigh-in to a member.
type DeviceAssignForm struct {
	ToUserID int64 `json:"to_user_id"`
}

// DeviceSlotForm edits how the device knows a member.
type DeviceSlotForm struct {
	UserID    int64  `json:"user_id"`
	ShortName string `json:"short_name"`
	Screens   string `json:"screens,omitempty"`
	BodyType  string `json:"body_type,omitempty"`
	Pacemaker bool   `json:"pacemaker,omitempty"`
}

// DeviceNoticesRead marks notices read; no ids means all of them.
type DeviceNoticesRead struct {
	IDs []int64 `json:"ids,omitempty"`
}

func devicesPath(userID int64, tail string) string {
	return "/users/" + strconv.FormatInt(userID, 10) + "/devices" + tail
}

func ownedDevicePath(userID, deviceID int64, tail string) string {
	return devicesPath(userID, "/scales/"+strconv.FormatInt(deviceID, 10)+tail)
}

func (c *Client) deviceDo(ctx context.Context, path string, in any) (DeviceResult, error) {
	var out DeviceResult
	err := c.Post(ctx, path, in, &out)
	return out, err
}

// Devices is the person's Scales page.
func (c *Client) Devices(ctx context.Context, userID int64) (DevicesPage, error) {
	var out DevicesPage
	err := c.Get(ctx, devicesPath(userID, ""), &out)
	return out, err
}

// DeviceNoticesMarkRead marks notices read.
func (c *Client) DeviceNoticesMarkRead(ctx context.Context, userID int64, ids []int64) (DeviceResult, error) {
	return c.deviceDo(ctx, devicesPath(userID, "/notices/read"), DeviceNoticesRead{IDs: ids})
}

// DeviceWeighInAnswer claims or rejects an unassigned weigh-in.
func (c *Client) DeviceWeighInAnswer(ctx context.Context, userID, weighInID int64, action string) (DeviceResult, error) {
	return c.deviceDo(ctx, devicesPath(userID, "/unassigned/"+strconv.FormatInt(weighInID, 10)), DeviceAction{Action: action})
}

// OwnerDevice is the owner's view of a device. before is the Next of the page before and waiting the
// WaitingNext, or empty.
func (c *Client) OwnerDevice(ctx context.Context, userID, deviceID int64, before, waiting string) (OwnerDeviceView, error) {
	var out OwnerDeviceView
	q := url.Values{}
	if before != "" {
		q.Set("before", before)
	}
	if waiting != "" {
		q.Set("waiting", waiting)
	}
	tail := ""
	if len(q) > 0 {
		tail = "?" + q.Encode()
	}
	err := c.Get(ctx, ownedDevicePath(userID, deviceID, tail), &out)
	return out, err
}

// DeviceMove moves readings to another member.
func (c *Client) DeviceMove(ctx context.Context, userID, deviceID int64, f DeviceMoveForm) (DeviceResult, error) {
	return c.deviceDo(ctx, ownedDevicePath(userID, deviceID, "/move"), f)
}

// DeviceSendBack sends a reading that was moved to the person back to the unassigned list.
func (c *Client) DeviceSendBack(ctx context.Context, userID, deviceID, readingID int64) (DeviceResult, error) {
	return c.deviceDo(ctx, ownedDevicePath(userID, deviceID, "/readings/"+strconv.FormatInt(readingID, 10)+"/reject"), nil)
}

// DeviceAssign gives an unassigned weigh-in to a member.
func (c *Client) DeviceAssign(ctx context.Context, userID, deviceID, weighInID, toUserID int64) (DeviceResult, error) {
	return c.deviceDo(ctx, ownedDevicePath(userID, deviceID, "/unassigned/"+strconv.FormatInt(weighInID, 10)+"/assign"), DeviceAssignForm{ToUserID: toUserID})
}

// DeviceDiscard deletes an unassigned weigh-in (owners).
func (c *Client) DeviceDiscard(ctx context.Context, userID, deviceID, weighInID int64) (DeviceResult, error) {
	var out DeviceResult
	_, err := c.Do(ctx, http.MethodDelete, ownedDevicePath(userID, deviceID, "/unassigned/"+strconv.FormatInt(weighInID, 10)), nil, &out)
	return out, err
}

// DeviceSlot changes the slot of a member on a scale (owners).
func (c *Client) DeviceSlot(ctx context.Context, userID, deviceID int64, f DeviceSlotForm) (DeviceResult, error) {
	return c.deviceDo(ctx, ownedDevicePath(userID, deviceID, "/slots"), f)
}

// DeviceSetup saves or clears the owner's scale-wide setup override.
func (c *Client) DeviceSetup(ctx context.Context, userID, householdID, deviceID int64, f ScaleSetupForm) (DeviceResult, error) {
	path := "/users/" + strconv.FormatInt(userID, 10) + "/households/" + strconv.FormatInt(householdID, 10) + "/devices/" + strconv.FormatInt(deviceID, 10) + "/setup"
	return c.deviceDo(ctx, path, f)
}
