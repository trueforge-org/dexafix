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

// Shared devices: who may use a device and look after the readings taken on it, which the household
// the device is bound to decides. This file holds what the routes of internal_devices.go and
// internal_households.go share: the hooks into the feature that runs a kind of device,
// the audit limits, the notices and the names. Nothing here knows what kind of device it is.

// deviceHooks is what the feature behind a kind of device does when its members or their readings
// change. A slot is how the device knows a member.
type deviceHooks interface {
	// DeviceID is the identifier the device puts on the readings it takes (for example its MAC).
	DeviceID(ctx context.Context, deviceID int64) (string, error)
	// Slots returns the slots of the device by user.
	Slots(ctx context.Context, deviceID int64) (map[int64]deviceSlot, error)
	// LeftOut names by user what keeps a person with a slot from being sent to the device.
	LeftOut(ctx context.Context, deviceID int64) (map[int64]string, error)
	// BodyTypes says whether the device takes a body type per person.
	BodyTypes(ctx context.Context, deviceID int64) (bool, error)
	// Pacemakers says whether the device accepts a pacemaker feature setting.
	Pacemakers(ctx context.Context, deviceID int64) (bool, error)
	// Options returns the scale settings and a configuration preview by member.
	Options(ctx context.Context, deviceID int64) (apiclient.ScaleOptions, map[int64]deviceOptions, error)
	SetSetup(ctx context.Context, deviceID int64, form apiclient.ScaleSetupForm) (refusal string, err error)
	// SetSlot changes the slot of a member; refusal is a message for the person.
	SetSlot(ctx context.Context, deviceID int64, u models.User, slot deviceSlot) (refusal string, err error)
	// AddMember gives a new active member a slot, if the device has room.
	AddMember(ctx context.Context, deviceID int64, u models.User) error
	// RemoveMember drops the slot of someone who left or was removed.
	RemoveMember(ctx context.Context, deviceID, userID int64) error
	// ReadingsChanged is called after readings of these users were claimed or moved.
	ReadingsChanged(ctx context.Context, userIDs ...int64)
}

type deviceSlot struct {
	ShortName, Screens, BodyType string
	Pacemaker                    bool
}

// noDeviceHooks stands in while no feature runs devices: there are none to have members.
type deviceOptions struct {
	apiclient.SlotOptions
	Screens   []apiclient.ScreenOption
	BodyType  string
	Pacemaker *bool
}

type noDeviceHooks struct{}

func (noDeviceHooks) Options(context.Context, int64) (apiclient.ScaleOptions, map[int64]deviceOptions, error) {
	return apiclient.ScaleOptions{}, nil, nil
}

func (noDeviceHooks) SetSetup(context.Context, int64, apiclient.ScaleSetupForm) (string, error) {
	return "", store.ErrNotFound
}

func (noDeviceHooks) DeviceID(context.Context, int64) (string, error) { return "", store.ErrNotFound }
func (noDeviceHooks) Slots(context.Context, int64) (map[int64]deviceSlot, error) {
	return nil, nil
}
func (noDeviceHooks) LeftOut(context.Context, int64) (map[int64]string, error) {
	return nil, nil
}
func (noDeviceHooks) BodyTypes(context.Context, int64) (bool, error) {
	return false, nil
}
func (noDeviceHooks) Pacemakers(context.Context, int64) (bool, error) {
	return false, nil
}
func (noDeviceHooks) SetSlot(context.Context, int64, models.User, deviceSlot) (string, error) {
	return "", store.ErrNotFound
}
func (noDeviceHooks) AddMember(context.Context, int64, models.User) error { return nil }
func (noDeviceHooks) RemoveMember(context.Context, int64, int64) error    { return nil }
func (noDeviceHooks) ReadingsChanged(context.Context, ...int64)           {}

// The limits of the design (sections 6.5 and 17, S3 and S13).
const (
	maxInvitesPerDay   = 10
	maxPendingInvites  = 20
	maxMovesPerRequest = 50
	maxMovesPerDay     = 200
	ownerWindow        = 90 * 24 * time.Hour
	deviceDay          = 24 * time.Hour
	maxShownNotices    = 50
	maxNoticeBytes     = 600
	// The most of an inviter's and a household's name in an invitation: with these the consent text
	// that follows them always fits in a notice.
	maxNoticeInviter    = 100
	maxNoticeHousehold  = 140
	pendingInviteLife   = 30 * 24 * time.Hour
	maxInviteNameLength = 254
)

// Audit actions of the households and their shared devices.
const (
	auditHouseholdCreate  = "household.create"
	auditHouseholdRename  = "household.rename"
	auditHouseholdDelete  = "household.delete"
	auditHouseholdInvite  = "household.invite"
	auditHouseholdInvited = "household.invited"
	auditHouseholdAccept  = "household.accept"
	auditHouseholdDecline = "household.decline"
	auditHouseholdCancel  = "household.invite_withdrawn"
	auditHouseholdAdd     = "household.member_added"
	auditHouseholdLeave   = "household.leave"
	auditHouseholdRemove  = "household.remove"
	auditHouseholdOwner   = "household.owner"
	auditDeviceSlot       = "device.slot"
	auditDeviceSetup      = "device.setup"
	auditDeviceView       = "device.view"
	auditDeviceMove       = "device.move"
	auditDeviceReceived   = "device.move_received"
	auditDeviceAssign     = "device.assign"
	auditDeviceClaim      = "device.claim"
	auditDeviceReject     = "device.reject"
	auditDeviceDiscard    = "device.discard"
)

func init() {
	for k, v := range map[string]string{
		auditHouseholdCreate: "Household created", auditHouseholdRename: "Household renamed", auditHouseholdDelete: "Household deleted",
		auditHouseholdInvite: "Invitation to a household sent", auditHouseholdInvited: "Invited to a household",
		auditHouseholdAccept: "Invitation to a household accepted", auditHouseholdDecline: "Invitation to a household declined",
		auditHouseholdCancel: "Invitation to a household withdrawn", auditHouseholdAdd: "Member added to a household by an administrator",
		auditHouseholdLeave: "Left a household", auditHouseholdRemove: "Removed from a household", auditHouseholdOwner: "Owner role of a household changed",
		auditDeviceSlot:  "Place on a shared device changed",
		auditDeviceSetup: "Shared scale settings changed",
		auditDeviceView:  "Readings of a shared device viewed by an owner", auditDeviceMove: "Reading moved on a shared device",
		auditDeviceReceived: "Reading moved to you on a shared device", auditDeviceAssign: "Weigh-in of a shared device assigned",
		auditDeviceClaim: "Weigh-in of a shared device claimed", auditDeviceReject: "Reading of a shared device sent back",
		auditDeviceDiscard: "Unassigned weigh-in of a shared device deleted",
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

// cutBytes cuts a text to at most n bytes, between characters.
func cutBytes(text string, n int) string {
	if len(text) <= n {
		return text
	}
	for !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n]
}

// clipNotice cuts a text to what a notice holds.
func clipNotice(text string) string { return cutBytes(text, maxNoticeBytes) }

// clipName cuts a name to at most n bytes and marks the cut, so that a long name cannot push the
// text after it out of a notice.
func clipName(name string, n int) string {
	if len(name) <= n {
		return name
	}
	return cutBytes(name, n-len("…")) + "…"
}

// notify tells a user something about a device. A notice that cannot be stored is only logged: the
// change it reports has been made, and it is in the audit log.
func (s *Backend) notify(ctx context.Context, userID, deviceID int64, kind, text string) {
	s.addNotice(ctx, models.DeviceNotice{UserID: userID, DeviceID: deviceID, Kind: kind, Text: text})
}

// notifyHousehold tells a user something about a household; 0 for one that is gone.
func (s *Backend) notifyHousehold(ctx context.Context, userID, householdID int64, kind, text string) {
	s.addNotice(ctx, models.DeviceNotice{UserID: userID, HouseholdID: householdID, Kind: kind, Text: text})
}

func (s *Backend) addNotice(ctx context.Context, n models.DeviceNotice) {
	// A profile reads nothing.
	if u, err := s.store.GetUser(context.WithoutCancel(ctx), n.UserID); err == nil && u.IsProfile() {
		return
	}
	n.Text = clipNotice(n.Text)
	if _, err := s.store.AddDeviceNotice(context.WithoutCancel(ctx), n); err != nil {
		log.Warn().Err(err).Int64("user", n.UserID).Str("kind", n.Kind).Msg("could not store a device notice")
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

// userNames are the people a page may have to name: the accounts and the profiles.
func (s *Backend) userNames(ctx context.Context) (map[int64]models.User, error) {
	us, err := s.everyone(ctx)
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

// activeHouseholdMembers are the members of a household who accepted, by user. Household 0, the one
// of an unbound device, has nobody.
func (s *Backend) activeHouseholdMembers(ctx context.Context, householdID int64) (map[int64]models.HouseholdMember, error) {
	out := map[int64]models.HouseholdMember{}
	if householdID == 0 {
		return out, nil
	}
	all, err := s.store.ListHouseholdMembers(ctx, householdID)
	if err != nil {
		return nil, err
	}
	for _, m := range all {
		if m.State == models.HouseholdMemberActive {
			out[m.UserID] = m
		}
	}
	return out, nil
}

// activeMembers are the active members of the household a device is bound to.
func (s *Backend) activeMembers(ctx context.Context, deviceID int64) (map[int64]models.HouseholdMember, error) {
	d, err := s.store.GetSharedDevice(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return s.activeHouseholdMembers(ctx, d.HouseholdID)
}

// activeMembership is the user's active place in the household, or ErrNotFound.
func (s *Backend) activeMembership(ctx context.Context, householdID, userID int64) (models.HouseholdMember, error) {
	m, err := s.store.GetHouseholdMember(ctx, householdID, userID)
	if err == nil && m.State != models.HouseholdMemberActive {
		err = store.ErrNotFound
	}
	return m, err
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

// memberOf loads the person's active membership of the household of the device of the path. To
// someone who is not an active member the device does not exist.
func (s *Backend) memberOf(w http.ResponseWriter, r *http.Request, u models.User) (models.SharedDevice, models.HouseholdMember, bool) {
	var m models.HouseholdMember
	id, ok := pathID(w, r, "device")
	if !ok {
		return models.SharedDevice{}, m, false
	}
	d, err := s.store.GetSharedDevice(r.Context(), id)
	if err == nil {
		m, err = s.activeMembership(r.Context(), d.HouseholdID, u.ID)
	}
	if err != nil {
		internalError(w, err)
		return models.SharedDevice{}, m, false
	}
	return d, m, true
}

// ownerOf is memberOf for an owner; another member is refused.
func (s *Backend) ownerOf(w http.ResponseWriter, r *http.Request, u models.User) (models.SharedDevice, bool) {
	d, m, ok := s.memberOf(w, r, u)
	if ok && isSleepMat(d) {
		internalError(w, store.ErrNotFound)
		return d, false
	}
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
