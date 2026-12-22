package apiclient

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// Shared devices: the Scales page of a person and of an owner of a device (design section 8). The
// users who may see what, and what a change needs, are decided by the backend.

// MyDevice is a device the person is an active member of.
type MyDevice struct {
	DeviceID  int64  `json:"device_id"`
	Label     string `json:"label"`
	ShortName string `json:"short_name,omitempty"`
	Screens   string `json:"screens,omitempty"`
	Owner     bool   `json:"owner"`
}

// DeviceInvite is an invitation that waits for the person's answer.
type DeviceInvite struct {
	DeviceID  int64     `json:"device_id"`
	Label     string    `json:"label"`
	InvitedBy string    `json:"invited_by,omitempty"`
	At        time.Time `json:"at"`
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

// DeviceNotice is something the person is told about a device.
type DeviceNotice struct {
	ID       int64     `json:"id"`
	DeviceID int64     `json:"device_id"`
	Kind     string    `json:"kind"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	Read     bool      `json:"read"`
}

// DevicesPage is what the person's Scales page shows.
type DevicesPage struct {
	Devices    []MyDevice        `json:"devices"`
	Invites    []DeviceInvite    `json:"invites"`
	Unassigned []DeviceWeighIn   `json:"unassigned"`
	Received   []ReceivedReading `json:"received"`
	Notices    []DeviceNotice    `json:"notices"`
}

// DevicePerson is an active member as an owner sees them.
type DevicePerson struct {
	UserID    int64  `json:"user_id"`
	Name      string `json:"name"`
	ShortName string `json:"short_name,omitempty"`
	Screens   string `json:"screens,omitempty"`
	Owner     bool   `json:"owner"`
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
	DeviceID   int64                `json:"device_id"`
	Label      string               `json:"label"`
	Members    []DevicePerson       `json:"members"`
	Readings   []DeviceOwnerReading `json:"readings"`
	Next       string               `json:"next,omitempty"`
	Unassigned []DeviceWeighIn      `json:"unassigned"`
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

// The actions on an invitation or an unassigned weigh-in.
const (
	DeviceAccept  = "accept"
	DeviceDecline = "decline"
	DeviceClaim   = "claim"
	DeviceReject  = "reject"
)

// DeviceAction is one of the actions above.
type DeviceAction struct {
	Action string `json:"action"`
}

// DeviceMoveForm moves readings taken on the device to another member. Current is the person's
// password (empty when they have none and the session is recent).
type DeviceMoveForm struct {
	ReadingIDs []int64 `json:"reading_ids"`
	ToUserID   int64   `json:"to_user_id"`
	Current    string  `json:"current,omitempty"`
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
}

// DeviceOwnerForm gives or takes the owner role.
type DeviceOwnerForm struct {
	UserID int64 `json:"user_id"`
	Owner  bool  `json:"owner"`
}

// DeviceMembersForm is one change of the members: exactly one field is set. Invite and Cancel (which
// withdraws an invitation) are a username or an e-mail address.
type DeviceMembersForm struct {
	Invite string           `json:"invite,omitempty"`
	Cancel string           `json:"cancel,omitempty"`
	Remove int64            `json:"remove,omitempty"`
	Slot   *DeviceSlotForm  `json:"slot,omitempty"`
	Owner  *DeviceOwnerForm `json:"owner,omitempty"`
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

// DeviceInviteAnswer accepts or declines an invitation.
func (c *Client) DeviceInviteAnswer(ctx context.Context, userID, deviceID int64, action string) (DeviceResult, error) {
	return c.deviceDo(ctx, devicesPath(userID, "/invites/"+strconv.FormatInt(deviceID, 10)), DeviceAction{Action: action})
}

// DeviceWeighInAnswer claims or rejects an unassigned weigh-in.
func (c *Client) DeviceWeighInAnswer(ctx context.Context, userID, weighInID int64, action string) (DeviceResult, error) {
	return c.deviceDo(ctx, devicesPath(userID, "/unassigned/"+strconv.FormatInt(weighInID, 10)), DeviceAction{Action: action})
}

// DeviceLeave leaves a device.
func (c *Client) DeviceLeave(ctx context.Context, userID, deviceID int64) (DeviceResult, error) {
	return c.deviceDo(ctx, ownedDevicePath(userID, deviceID, "/leave"), nil)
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

// DeviceMembers changes the members of a device.
func (c *Client) DeviceMembers(ctx context.Context, userID, deviceID int64, f DeviceMembersForm) (DeviceResult, error) {
	return c.deviceDo(ctx, ownedDevicePath(userID, deviceID, "/members"), f)
}

// AdminDeviceOwner sets or removes an owner of any device.
func (c *Client) AdminDeviceOwner(ctx context.Context, deviceID int64, f DeviceOwnerForm) (DeviceResult, error) {
	return c.deviceDo(ctx, "/admin/devices/"+strconv.FormatInt(deviceID, 10)+"/owners", f)
}
