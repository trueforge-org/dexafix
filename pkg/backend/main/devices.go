package mainbackend

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Shared devices: who may use a device and look after the readings taken on it. This file holds what
// the routes of internal_devices.go share: the hooks into the feature that runs a kind of device,
// the audit limits, the notices and the names. Nothing here knows what kind of device it is.

// deviceHooks is what the feature behind a kind of device does when its members or their readings
// change. A slot is how the device knows a member.
type deviceHooks interface {
	// DeviceID is the identifier the device puts on the readings it takes (for example its MAC).
	DeviceID(ctx context.Context, deviceID int64) (string, error)
	// Slots returns the slots of the device by user.
	Slots(ctx context.Context, deviceID int64) (map[int64]deviceSlot, error)
	// SetSlot changes the slot of a member; refusal is a message for the person.
	SetSlot(ctx context.Context, deviceID int64, u models.User, slot deviceSlot) (refusal string, err error)
	// AddMember gives a new active member a slot, if the device has room.
	AddMember(ctx context.Context, deviceID int64, u models.User) error
	// RemoveMember drops the slot of someone who left or was removed.
	RemoveMember(ctx context.Context, deviceID, userID int64) error
	// ReadingsChanged is called after readings of these users were claimed or moved.
	ReadingsChanged(ctx context.Context, userIDs ...int64)
}

type deviceSlot struct{ ShortName, Screens string }

// noDeviceHooks stands in while no feature runs devices: there are none to have members.
type noDeviceHooks struct{}

func (noDeviceHooks) DeviceID(context.Context, int64) (string, error) { return "", store.ErrNotFound }
func (noDeviceHooks) Slots(context.Context, int64) (map[int64]deviceSlot, error) {
	return nil, nil
}
func (noDeviceHooks) SetSlot(context.Context, int64, models.User, deviceSlot) (string, error) {
	return "", store.ErrNotFound
}
func (noDeviceHooks) AddMember(context.Context, int64, models.User) error { return nil }
func (noDeviceHooks) RemoveMember(context.Context, int64, int64) error    { return nil }
func (noDeviceHooks) ReadingsChanged(context.Context, ...int64)           {}

// The limits of the design (sections 6.5 and 17, S3 and S13).
const (
	maxInvitesPerDay    = 10
	maxPendingInvites   = 20
	maxMovesPerRequest  = 50
	maxMovesPerDay      = 200
	ownerWindow         = 90 * 24 * time.Hour
	deviceDay           = 24 * time.Hour
	maxShownNotices     = 50
	maxNoticeBytes      = 500
	pendingInviteLife   = 30 * 24 * time.Hour
	maxInviteNameLength = 254
)

// Audit actions of the shared devices.
const (
	auditDeviceInvite   = "device.invite"
	auditDeviceInvited  = "device.invited"
	auditDeviceAccept   = "device.accept"
	auditDeviceDecline  = "device.decline"
	auditDeviceCancel   = "device.invite_withdrawn"
	auditDeviceLeave    = "device.leave"
	auditDeviceRemove   = "device.remove"
	auditDeviceOwner    = "device.owner"
	auditDeviceSlot     = "device.slot"
	auditDeviceView     = "device.view"
	auditDeviceMove     = "device.move"
	auditDeviceReceived = "device.move_received"
	auditDeviceAssign   = "device.assign"
	auditDeviceClaim    = "device.claim"
	auditDeviceReject   = "device.reject"
)

func init() {
	for k, v := range map[string]string{
		auditDeviceInvite: "Invitation to a shared device sent", auditDeviceInvited: "Invited to a shared device",
		auditDeviceAccept: "Invitation to a shared device accepted", auditDeviceDecline: "Invitation to a shared device declined",
		auditDeviceCancel: "Invitation to a shared device withdrawn", auditDeviceLeave: "Left a shared device", auditDeviceRemove: "Removed from a shared device",
		auditDeviceOwner: "Owner role of a shared device changed", auditDeviceSlot: "Place on a shared device changed",
		auditDeviceView: "Readings of a shared device viewed by an owner", auditDeviceMove: "Reading moved on a shared device",
		auditDeviceReceived: "Reading moved to you on a shared device", auditDeviceAssign: "Weigh-in of a shared device assigned",
		auditDeviceClaim: "Weigh-in of a shared device claimed", auditDeviceReject: "Reading of a shared device sent back",
	} {
		auditLabels[k] = v
	}
}

func deviceDetail(deviceID int64) string { return "device=" + strconv.FormatInt(deviceID, 10) }

// auditCapped records an action of actor only while fewer than cp.Max of them were recorded in the
// last day, and says whether it did. An error means the action must not happen.
func (s *Backend) auditCapped(r *http.Request, actor, target int64, action, detail string, cp store.AuditCap) (bool, error) {
	cp.Since = time.Now().Add(-deviceDay)
	e := models.AuditEvent{ActorID: &actor, Action: action, Detail: detail, IP: clientIP(r)}
	if target != 0 {
		e.TargetID = &target
	}
	return s.store.AddAuditEventCapped(r.Context(), &e, cp)
}

// clipNotice cuts a text to what a notice holds, between characters.
func clipNotice(text string) string {
	if len(text) <= maxNoticeBytes {
		return text
	}
	n := maxNoticeBytes
	for !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n]
}

// notify tells a user something about a device. A notice that cannot be stored is only logged: the
// change it reports has been made, and it is in the audit log.
func (s *Backend) notify(ctx context.Context, userID, deviceID int64, kind, text string) {
	if _, err := s.store.AddDeviceNotice(context.WithoutCancel(ctx), models.DeviceNotice{UserID: userID, DeviceID: deviceID, Kind: kind, Text: clipNotice(text)}); err != nil {
		log.Warn().Err(err).Int64("user", userID).Str("kind", kind).Msg("could not store a device notice")
	}
}

// deviceName is how a notice names a device.
func deviceName(d models.SharedDevice) string {
	if d.Label == "" {
		return "a shared scale"
	}
	return "the scale " + strconv.Quote(d.Label)
}

func userDisplayName(u models.User) string {
	if n := strings.TrimSpace(u.FirstName + " " + u.LastName); n != "" {
		return n
	}
	return u.Username
}

func (s *Backend) userNames(ctx context.Context) (map[int64]models.User, error) {
	us, err := s.store.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[int64]models.User, len(us))
	for _, u := range us {
		m[u.ID] = u
	}
	return m, nil
}

// noticeTime is a time as a person reads it in their own zone.
func noticeTime(at time.Time, u models.User) string {
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		loc = time.UTC
	}
	return at.In(loc).Format("2 Jan, 15:04")
}

// activeMembers are the members of a device who accepted, by user.
func (s *Backend) activeMembers(ctx context.Context, deviceID int64) (map[int64]models.DeviceMember, int, error) {
	all, err := s.store.ListDeviceMembers(ctx, deviceID)
	if err != nil {
		return nil, 0, err
	}
	out, pending := map[int64]models.DeviceMember{}, 0
	for _, m := range all {
		switch m.State {
		case models.DeviceMemberActive:
			out[m.UserID] = m
		case models.DeviceMemberPending:
			pending++
		}
	}
	return out, pending, nil
}

// pathID reads a numeric id of the path; a bad one is not found.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return 0, false
	}
	return id, true
}

// memberOf loads the person's active membership of the device of the path. To someone who is not an
// active member the device does not exist.
func (s *Backend) memberOf(w http.ResponseWriter, r *http.Request, u models.User) (models.SharedDevice, models.DeviceMember, bool) {
	id, ok := pathID(w, r, "device")
	if !ok {
		return models.SharedDevice{}, models.DeviceMember{}, false
	}
	m, err := s.store.GetDeviceMember(r.Context(), id, u.ID)
	if err == nil && m.State != models.DeviceMemberActive {
		err = store.ErrNotFound
	}
	if err != nil {
		internalError(w, err)
		return models.SharedDevice{}, m, false
	}
	d, err := s.store.GetSharedDevice(r.Context(), id)
	if err != nil {
		internalError(w, err)
		return models.SharedDevice{}, m, false
	}
	return d, m, true
}

// ownerOf is memberOf for an owner; another member is refused.
func (s *Backend) ownerOf(w http.ResponseWriter, r *http.Request, u models.User) (models.SharedDevice, bool) {
	d, m, ok := s.memberOf(w, r, u)
	if ok && !m.Owner {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "Only an owner of this scale can do that.")
		return d, false
	}
	return d, ok
}

// deviceReadingsByID finds readings taken on the device within the owner's window.
func (s *Backend) deviceReadingsByID(ctx context.Context, deviceID int64, ids map[int64]bool) (map[int64]models.DeviceReading, error) {
	found := map[int64]models.DeviceReading{}
	page := bodyapi.Page{Since: time.Now().Add(-ownerWindow)}
	for len(found) < len(ids) {
		rs, next, err := s.body.c.DeviceReadings(ctx, bodyapi.DeviceRef(deviceID), page)
		if err != nil {
			return nil, bodyErr(err)
		}
		for _, x := range rs {
			if ids[x.ID] {
				found[x.ID] = x
			}
		}
		if next == "" {
			break
		}
		page.Before = next
	}
	return found, nil
}
