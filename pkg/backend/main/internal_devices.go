package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The routes of the shared devices (design sections 6.5 and 8): the person's page, the owner's page
// and the administrator's choice of owners. Every rule is checked here; the web process only passes
// the request on.

func (s *Backend) internalDeviceRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}/devices"
	mux.HandleFunc("GET "+p, s.internalUser(s.internalDevices))
	mux.HandleFunc("POST "+p+"/notices/read", s.internalUser(s.internalDeviceNoticesRead))
	mux.HandleFunc("POST "+p+"/invites/{device}", s.internalUser(s.internalDeviceInviteAnswer))
	mux.HandleFunc("POST "+p+"/unassigned/{uid}", s.internalUser(s.internalDeviceWeighInAnswer))
	mux.HandleFunc("GET "+p+"/scales/{device}", s.internalUser(s.internalOwnerDevice))
	mux.HandleFunc("POST "+p+"/scales/{device}/leave", s.internalUser(s.internalDeviceLeave))
	mux.HandleFunc("POST "+p+"/scales/{device}/move", s.internalUser(s.internalDeviceMove))
	mux.HandleFunc("POST "+p+"/scales/{device}/readings/{rid}/reject", s.internalUser(s.internalDeviceSendBack))
	mux.HandleFunc("POST "+p+"/scales/{device}/unassigned/{uid}/assign", s.internalUser(s.internalDeviceAssign))
	mux.HandleFunc("POST "+p+"/scales/{device}/members", s.internalUser(s.internalDeviceMembers))
	mux.HandleFunc("POST "+apiclient.Prefix+"/admin/devices/{device}/owners", s.internalAdmin(s.internalAdminDeviceOwner))
}

func deviceDone(w http.ResponseWriter, msg string) {
	internalJSON(w, http.StatusOK, apiclient.DeviceResult{Message: msg})
}

func deviceRefused(w http.ResponseWriter, msg string) {
	internalJSON(w, http.StatusOK, apiclient.DeviceResult{Message: msg, Refused: true})
}

const (
	lastOwnerMsg  = "This is the last owner of the scale. Make another member an owner first."
	alreadyHasMsg = "They already have this reading."
	notAMemberMsg = "Choose an active member of the scale."
)

// ---- the person's page ----

func (s *Backend) internalDevices(w http.ResponseWriter, r *http.Request, u models.User) {
	ctx := r.Context()
	page := apiclient.DevicesPage{
		Devices: []apiclient.MyDevice{}, Invites: []apiclient.DeviceInvite{}, Unassigned: []apiclient.DeviceWeighIn{},
		Received: []apiclient.ReceivedReading{}, Notices: []apiclient.DeviceNotice{},
	}
	names, err := s.userNames(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	memberships, err := s.store.ListUserMemberships(ctx, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	labels, owns := map[int64]string{}, map[int64]bool{}
	for _, m := range memberships {
		if m.State == models.DeviceMemberDeclined {
			continue
		}
		d, err := s.store.GetSharedDevice(ctx, m.DeviceID)
		if err != nil {
			internalError(w, err)
			return
		}
		if m.State == models.DeviceMemberPending {
			inv := apiclient.DeviceInvite{DeviceID: d.ID, Label: d.Label, At: m.InvitedAt}
			if m.InvitedBy != nil {
				if by, ok := names[*m.InvitedBy]; ok {
					inv.InvitedBy = userDisplayName(by)
				}
			}
			page.Invites = append(page.Invites, inv)
			continue
		}
		slots, err := s.devices.Slots(ctx, d.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		labels[d.ID], owns[d.ID] = d.Label, m.Owner
		page.Devices = append(page.Devices, apiclient.MyDevice{DeviceID: d.ID, Label: d.Label, ShortName: slots[u.ID].ShortName, Screens: slots[u.ID].Screens, Owner: m.Owner})
	}
	refs, err := s.store.ListUnattributedRefsForUser(ctx, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	for _, ref := range refs {
		label, member := labels[ref.DeviceID]
		if !member {
			continue
		}
		x := apiclient.DeviceWeighIn{ID: ref.ID, DeviceID: ref.DeviceID, Label: label, MeasuredAt: ref.MeasuredAt}
		if owns[ref.DeviceID] { // only an owner sees the weight of a weigh-in that may be someone else's
			g, err := s.body.c.GetUnattributed(ctx, bodyapi.DeviceRef(ref.DeviceID), ref.ID)
			if err != nil {
				log.Warn().Err(err).Int64("device", ref.DeviceID).Msg("could not read an unassigned weigh-in")
			} else if g.Group.Reading != nil {
				x.WeightKg, x.FatRatioPct = g.Group.Reading.WeightKg, g.Group.Reading.FatRatioPct
			}
		}
		page.Unassigned = append(page.Unassigned, x)
	}
	if page.Received, err = s.receivedReadings(ctx, u, names); err != nil {
		internalError(w, err)
		return
	}
	notices, err := s.store.ListDeviceNotices(ctx, u.ID, false, maxShownNotices)
	if err != nil {
		internalError(w, err)
		return
	}
	for _, n := range notices {
		page.Notices = append(page.Notices, apiclient.DeviceNotice{ID: n.ID, DeviceID: n.DeviceID, Kind: n.Kind, Text: n.Text, At: n.CreatedAt, Read: n.ReadAt != nil})
	}
	internalJSON(w, http.StatusOK, page)
}

// gotFrom reports whether the move gave u a reading that u can still send back.
func gotFrom(m models.DeviceMove, userID int64) bool {
	return m.ToUser == userID && m.ByUser != userID && m.UndoneAt == nil && time.Since(m.At) < ownerWindow
}

// receivedReadings lists the readings others gave the person, per device, as they are now. A body
// service that is down leaves the list empty: the rest of the page still shows.
func (s *Backend) receivedReadings(ctx context.Context, u models.User, names map[int64]models.User) ([]apiclient.ReceivedReading, error) {
	out := []apiclient.ReceivedReading{}
	moves, err := s.store.ListUserDeviceMoves(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	byDevice := map[int64]map[int64]bool{}
	for _, m := range moves {
		if gotFrom(m, u.ID) {
			if byDevice[m.DeviceID] == nil {
				byDevice[m.DeviceID] = map[int64]bool{}
			}
			byDevice[m.DeviceID][m.ReadingID] = true
		}
	}
	found := map[int64]map[int64]models.DeviceReading{}
	labels := map[int64]string{}
	for id, ids := range byDevice {
		d, err := s.store.GetSharedDevice(ctx, id)
		if err != nil {
			return nil, err
		}
		labels[id] = d.Label
		if found[id], err = s.deviceReadingsByID(ctx, id, ids); err != nil {
			log.Warn().Err(err).Int64("device", id).Msg("could not read the moved readings")
		}
	}
	for _, m := range moves {
		if x, ok := found[m.DeviceID][m.ReadingID]; ok && gotFrom(m, u.ID) && x.UserID == u.ID {
			v := apiclient.ReceivedReading{ReadingID: x.ID, DeviceID: m.DeviceID, Label: labels[m.DeviceID], At: m.At, MeasuredAt: x.MeasuredAt, WeightKg: x.WeightKg}
			if by, ok := names[m.ByUser]; ok {
				v.By = userDisplayName(by)
			}
			out = append(out, v)
		}
	}
	return out, nil
}

func (s *Backend) internalDeviceNoticesRead(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.DeviceNoticesRead
	if !internalDecode(w, r, &in) {
		return
	}
	if len(in.IDs) > maxShownNotices {
		deviceRefused(w, "Too many notices at once.")
		return
	}
	if _, err := s.store.MarkDeviceNoticesRead(r.Context(), u.ID, in.IDs); err != nil {
		internalError(w, err)
		return
	}
	deviceDone(w, "")
}

func (s *Backend) internalDeviceInviteAnswer(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathID(w, r, "device")
	if !ok {
		return
	}
	var in apiclient.DeviceAction
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	m, err := s.store.GetDeviceMember(ctx, id, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	switch in.Action {
	case apiclient.DeviceDecline:
		if err := s.store.DeclineDeviceInvite(ctx, id, u.ID); err != nil {
			internalError(w, err)
			return
		}
		s.audit(r, 0, auditDeviceDecline, deviceDetail(id))
		deviceDone(w, "The invitation was declined.")
	case apiclient.DeviceAccept:
		switch err := s.store.AcceptDeviceInvite(ctx, id, u.ID); {
		case errors.Is(err, store.ErrDeviceFull):
			deviceRefused(w, "This scale already has "+strconv.Itoa(store.MaxActiveDeviceMembers)+" members.")
			return
		case err != nil:
			internalError(w, err)
			return
		}
		if err := s.devices.AddMember(ctx, id, u); err != nil {
			log.Warn().Err(err).Int64("device", id).Msg("could not give a new member a place on a device")
		}
		var by int64
		if m.InvitedBy != nil {
			by = *m.InvitedBy
		}
		s.audit(r, by, auditDeviceAccept, deviceDetail(id))
		s.tellJoined(ctx, u, id)
		deviceDone(w, "You joined the scale.")
	default:
		deviceRefused(w, "Unknown action.")
	}
}

// tellJoined tells every owner of the device that someone accepted an invitation to it.
func (s *Backend) tellJoined(ctx context.Context, u models.User, deviceID int64) {
	d, err := s.store.GetSharedDevice(ctx, deviceID)
	if err == nil {
		var members map[int64]models.DeviceMember
		if members, _, err = s.activeMembers(ctx, deviceID); err == nil {
			for id, m := range members {
				if m.Owner && id != u.ID {
					s.notify(ctx, id, deviceID, auditDeviceAccept, userDisplayName(u)+" accepted the invitation to "+deviceName(d)+".")
				}
			}
			return
		}
	}
	log.Warn().Err(err).Int64("device", deviceID).Msg("could not tell the owners that a member joined")
}

// refOf loads an unassigned weigh-in by the id in the path.
func (s *Backend) refOf(w http.ResponseWriter, r *http.Request) (models.UnattributedRef, bool) {
	id, ok := pathID(w, r, "uid")
	if !ok {
		return models.UnattributedRef{}, false
	}
	ref, err := s.store.GetUnattributedRef(r.Context(), id)
	if err != nil {
		internalError(w, err)
		return ref, false
	}
	return ref, true
}

func (s *Backend) internalDeviceWeighInAnswer(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.DeviceAction
	if !internalDecode(w, r, &in) {
		return
	}
	ref, ok := s.refOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	m, err := s.store.GetDeviceMember(ctx, ref.DeviceID, u.ID)
	// Only a member of the device, and only one it named or an owner, knows that it exists.
	if err == nil && (m.State != models.DeviceMemberActive || (!m.Owner && !slices.Contains(ref.Candidates, u.ID))) {
		err = store.ErrNotFound
	}
	if err != nil {
		internalError(w, err)
		return
	}
	switch in.Action {
	case apiclient.DeviceReject:
		if err := s.store.RemoveUnattributedCandidate(ctx, ref.ID, u.ID); err != nil {
			internalError(w, err)
			return
		}
		s.audit(r, 0, auditDeviceReject, deviceDetail(ref.DeviceID))
		deviceDone(w, "The weigh-in was removed from your list.")
	case apiclient.DeviceClaim:
		if _, ok := s.claimWeighIn(w, r, ref, u); !ok {
			return
		}
		s.audit(r, 0, auditDeviceClaim, deviceDetail(ref.DeviceID))
		s.devices.ReadingsChanged(ctx, u.ID)
		deviceDone(w, "The weigh-in is yours now.")
	default:
		deviceRefused(w, "Unknown action.")
	}
}

// claimWeighIn moves an unassigned weigh-in into the readings of to and drops its pointer. It
// returns the id of the new reading (0 when the weigh-in held no weight).
func (s *Backend) claimWeighIn(w http.ResponseWriter, r *http.Request, ref models.UnattributedRef, to models.User) (int64, bool) {
	ctx := r.Context()
	deviceID, err := s.devices.DeviceID(ctx, ref.DeviceID)
	if err != nil {
		internalError(w, err)
		return 0, false
	}
	id, err := s.body.c.ClaimUnattributed(ctx, bodyapi.DeviceRef(ref.DeviceID), deviceID, ref.ID, s.body.subject(to))
	if err != nil {
		switch err = bodyErr(err); {
		case errors.Is(err, store.ErrExists):
			deviceRefused(w, alreadyHasMsg)
		case errors.Is(err, store.ErrInvalid):
			deviceRefused(w, "This weigh-in cannot be stored: "+err.Error())
		default:
			internalError(w, err)
		}
		return 0, false
	}
	if err := s.store.DeleteUnattributedRef(context.WithoutCancel(ctx), ref.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Warn().Err(err).Int64("device", ref.DeviceID).Msg("could not remove the pointer to a claimed weigh-in")
	}
	return id, true
}

// ---- leaving ----

func (s *Backend) internalDeviceLeave(w http.ResponseWriter, r *http.Request, u models.User) {
	d, _, ok := s.memberOf(w, r, u)
	if !ok || !s.dropMember(w, r, d.ID, u.ID) {
		return
	}
	s.audit(r, 0, auditDeviceLeave, deviceDetail(d.ID))
	members, _, err := s.activeMembers(r.Context(), d.ID)
	if err != nil {
		log.Warn().Err(err).Int64("device", d.ID).Msg("could not tell the owners that a member left")
	}
	for id, m := range members {
		if m.Owner {
			s.notify(r.Context(), id, d.ID, auditDeviceLeave, userDisplayName(u)+" left "+deviceName(d)+".")
		}
	}
	deviceDone(w, "You left the scale.")
}

// dropMember removes a membership and the member's place on the device.
func (s *Backend) dropMember(w http.ResponseWriter, r *http.Request, deviceID, userID int64) bool {
	ctx := r.Context()
	switch err := s.store.RemoveDeviceMember(ctx, deviceID, userID); {
	case errors.Is(err, store.ErrLastOwner):
		deviceRefused(w, lastOwnerMsg)
		return false
	case err != nil:
		internalError(w, err)
		return false
	}
	// The place of someone who is not an active member is ignored, so a failure here is not fatal.
	if err := s.devices.RemoveMember(context.WithoutCancel(ctx), deviceID, userID); err != nil {
		log.Warn().Err(err).Int64("device", deviceID).Msg("could not remove the place of a former member")
	}
	return true
}

// ---- the owner's page ----

func (s *Backend) internalOwnerDevice(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownerOf(w, r, u)
	if !ok {
		return
	}
	ctx := r.Context()
	members, _, err := s.activeMembers(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	names, err := s.userNames(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	slots, err := s.devices.Slots(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	view := apiclient.OwnerDeviceView{DeviceID: d.ID, Label: d.Label, Members: []apiclient.DevicePerson{}, Readings: []apiclient.DeviceOwnerReading{}, Unassigned: []apiclient.DeviceWeighIn{}}
	for id, m := range members {
		view.Members = append(view.Members, apiclient.DevicePerson{UserID: id, Name: userDisplayName(names[id]), ShortName: slots[id].ShortName, Screens: slots[id].Screens, Owner: m.Owner})
		if id == u.ID {
			continue
		}
		// The member can see that an owner looked at their readings, once a day.
		if _, err := s.auditCapped(r, u.ID, id, auditDeviceView, deviceDetail(d.ID), store.AuditCap{Max: 1, SameTarget: true, SameDetail: true}); err != nil {
			internalError(w, err)
			return
		}
	}
	slices.SortFunc(view.Members, func(a, b apiclient.DevicePerson) int {
		return strings.Compare(a.Name+"\x00"+strconv.FormatInt(a.UserID, 10), b.Name+"\x00"+strconv.FormatInt(b.UserID, 10))
	})
	ref := bodyapi.DeviceRef(d.ID)
	since := time.Now().Add(-ownerWindow)
	before := r.URL.Query().Get("before")
	rs, next, err := s.body.c.DeviceReadings(ctx, ref, bodyapi.Page{Since: since, Before: before})
	if err != nil {
		internalError(w, bodyErr(err))
		return
	}
	view.Next = next
	for _, x := range rs {
		if _, member := members[x.UserID]; !member {
			continue
		}
		moved := x.MovedFrom
		if _, member := members[moved]; !member {
			moved = 0
		}
		view.Readings = append(view.Readings, apiclient.DeviceOwnerReading{ID: x.ID, UserID: x.UserID, MeasuredAt: x.MeasuredAt, WeightKg: x.WeightKg, FatRatioPct: x.FatRatioPct, MovedFrom: moved})
	}
	if before == "" {
		if err := s.ownerWaiting(ctx, &view, since, r.URL.Query().Get("waiting")); err != nil {
			internalError(w, err)
			return
		}
	}
	internalJSON(w, http.StatusOK, view)
}

// ownerWaiting adds a page of the unassigned weigh-ins of the last 90 days to the owner's view,
// starting at the cursor, and gives a pointer to any that lost theirs.
func (s *Backend) ownerWaiting(ctx context.Context, view *apiclient.OwnerDeviceView, since time.Time, cursor string) error {
	refs, err := s.store.ListUnattributedRefs(ctx, view.DeviceID)
	if err != nil {
		return err
	}
	pointed := map[int64]bool{}
	for _, ref := range refs {
		pointed[ref.ID] = true
	}
	page := bodyapi.Page{Before: cursor}
	for {
		items, next, err := s.body.c.Unattributed(ctx, bodyapi.DeviceRef(view.DeviceID), page)
		if err != nil {
			return bodyErr(err)
		}
		for _, it := range items {
			if !it.UntrustedTime && it.MeasuredAt.Before(since) {
				continue
			}
			if !pointed[it.ID] {
				err := s.store.AddUnattributedRef(context.WithoutCancel(ctx), models.UnattributedRef{ID: it.ID, DeviceID: view.DeviceID, MeasuredAt: it.MeasuredAt})
				if err != nil && !errors.Is(err, store.ErrExists) {
					return err
				}
			}
			x := apiclient.DeviceWeighIn{ID: it.ID, DeviceID: view.DeviceID, MeasuredAt: it.MeasuredAt}
			if it.Group.Reading != nil {
				x.WeightKg, x.FatRatioPct = it.Group.Reading.WeightKg, it.Group.Reading.FatRatioPct
			}
			view.Unassigned = append(view.Unassigned, x)
		}
		// A page of only old ones is skipped: an untrusted time may be older still.
		if view.WaitingNext = next; len(view.Unassigned) > 0 || next == "" {
			return nil
		}
		page.Before = next
	}
}

// ---- moving readings ----

// movedReading is one reading that changed hands.
type movedReading struct {
	from int64
	at   time.Time
}

func (s *Backend) internalDeviceMove(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownerOf(w, r, u)
	if !ok {
		return
	}
	var in apiclient.DeviceMoveForm
	if !internalDecode(w, r, &in) {
		return
	}
	ids := map[int64]bool{}
	for _, id := range in.ReadingIDs {
		ids[id] = true
	}
	if len(in.ReadingIDs) == 0 || len(in.ReadingIDs) > maxMovesPerRequest || len(ids) != len(in.ReadingIDs) {
		deviceRefused(w, "Choose 1 to "+strconv.Itoa(maxMovesPerRequest)+" readings.")
		return
	}
	ctx := r.Context()
	members, _, err := s.activeMembers(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if _, member := members[in.ToUserID]; !member {
		deviceRefused(w, notAMemberMsg)
		return
	}
	if !s.internalConfirmPassword(w, r, u, in.Current) {
		return
	}
	found, err := s.deviceReadingsByID(ctx, d.ID, ids)
	if err != nil {
		internalError(w, err)
		return
	}
	for _, id := range in.ReadingIDs {
		x, ok := found[id]
		if _, member := members[x.UserID]; !ok || !member {
			internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
			return
		}
		if x.UserID == in.ToUserID {
			deviceRefused(w, "A reading in the list is theirs already.")
			return
		}
	}
	deviceID, err := s.devices.DeviceID(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	earlier, err := s.store.ListDeviceMoves(ctx, d.ID, 0)
	if err != nil {
		internalError(w, err)
		return
	}
	var moved []movedReading
	var had, gone, left int
	var stop string
	var failure error
	for _, id := range in.ReadingIDs {
		x := found[id]
		// Somebody may have left or been removed since the batch started.
		now, _, err := s.activeMembers(ctx, d.ID)
		if err != nil {
			failure = err
			break
		}
		if _, member := now[in.ToUserID]; !member {
			stop = notAMemberMsg
			break
		}
		if _, member := now[x.UserID]; !member {
			left++
			continue
		}
		event, err := s.reserveMove(r, u.ID, x.UserID, d.ID)
		if err != nil {
			failure = err
			break
		}
		if event == 0 {
			stop = "You can move at most " + strconv.Itoa(maxMovesPerDay) + " readings a day."
			break
		}
		newID, err := s.body.c.MoveReading(ctx, bodyapi.DeviceRef(d.ID), deviceID, x.UserID, in.ToUserID, id)
		if err != nil {
			err = bodyErr(err)
			switch {
			case errors.Is(err, store.ErrExists):
				had++
			case errors.Is(err, store.ErrNotFound):
				gone++
			default:
				failure = err // it may have happened: the record stays
			}
			if failure != nil {
				break
			}
			// The body service said no, so the move is not in the log and costs nothing.
			if err := s.store.DeleteAuditEvent(context.WithoutCancel(ctx), event); err != nil {
				log.Warn().Err(err).Int64("device", d.ID).Msg("could not take back the record of a move that did not happen")
			}
			continue
		}
		moved = append(moved, movedReading{from: x.UserID, at: x.MeasuredAt})
		s.recordMove(context.WithoutCancel(ctx), earlier, models.DeviceMove{DeviceID: d.ID, ReadingID: newID, FromUser: x.UserID, ToUser: in.ToUserID, ByUser: u.ID}, id)
	}
	s.tellMoved(r, u, d, in.ToUserID, moved)
	if failure != nil {
		internalError(w, failure)
		return
	}
	res := apiclient.DeviceResult{Done: len(moved), Message: strconv.Itoa(len(moved)) + " reading(s) moved."}
	for _, skipped := range []struct {
		n   int
		why string
	}{{had, alreadyHasMsg}, {gone, "The reading is no longer there."}, {left, "Its owner is no longer a member of the scale."}} {
		if skipped.n > 0 {
			res.Refused = true
			res.Message += " " + strconv.Itoa(skipped.n) + " could not be moved: " + skipped.why
		}
	}
	if stop != "" {
		res.Refused = true
		res.Message += " " + stop
	}
	internalJSON(w, http.StatusOK, res)
}

// reserveMove records a move before it is made, so that parallel requests cannot pass the daily
// limit together. It returns the id of the record, or 0 when the limit is reached.
func (s *Backend) reserveMove(r *http.Request, owner, from, deviceID int64) (int64, error) {
	e := models.AuditEvent{ActorID: &owner, TargetID: &from, Action: auditDeviceMove, Detail: deviceDetail(deviceID), IP: clientIP(r)}
	added, err := s.store.AddAuditEventCapped(r.Context(), &e, store.AuditCap{Since: time.Now().Add(-deviceDay), Max: maxMovesPerDay})
	if err != nil || !added {
		return 0, err
	}
	return e.ID, nil
}

// recordMove keeps the history of a move. An earlier move that gave the source the reading now moved
// (oldID) is over: it can no longer be sent back.
func (s *Backend) recordMove(ctx context.Context, earlier []models.DeviceMove, m models.DeviceMove, oldID int64) {
	for _, e := range earlier {
		if e.UndoneAt == nil && e.ReadingID == oldID && e.ToUser == m.FromUser {
			if err := s.store.MarkDeviceMoveUndone(ctx, e.ID); err != nil {
				log.Warn().Err(err).Int64("device", m.DeviceID).Msg("could not close an earlier move")
			}
		}
	}
	if _, err := s.store.RecordDeviceMove(ctx, m); err != nil {
		log.Warn().Err(err).Int64("device", m.DeviceID).Msg("could not record a move")
	}
}

// tellMoved audits and notifies both sides of the moved readings, and lets the device learn the new
// weights.
func (s *Backend) tellMoved(r *http.Request, owner models.User, d models.SharedDevice, to int64, moved []movedReading) {
	if len(moved) == 0 {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	names, err := s.userNames(ctx)
	if err != nil {
		log.Warn().Err(err).Int64("device", d.ID).Msg("could not look up who to tell about a move")
	}
	what := func(list []movedReading, u models.User) string {
		if len(list) == 1 {
			return "a reading of " + noticeTime(list[0].at, u)
		}
		return strconv.Itoa(len(list)) + " readings"
	}
	bySource := map[int64][]movedReading{}
	for _, m := range moved {
		bySource[m.from] = append(bySource[m.from], m)
	}
	who := userDisplayName(owner)
	users := []int64{to}
	for from, list := range bySource {
		users = append(users, from)
		if from != owner.ID {
			s.notify(ctx, from, d.ID, auditDeviceMove, who+" moved "+what(list, names[from])+" from you on "+deviceName(d)+".")
		}
	}
	s.audit(r, to, auditDeviceReceived, deviceDetail(d.ID)+" readings="+strconv.Itoa(len(moved)))
	if to != owner.ID {
		s.notify(ctx, to, d.ID, auditDeviceReceived, who+" moved "+what(moved, names[to])+" to you on "+deviceName(d)+". If it is not yours, you can send it back.")
	}
	s.devices.ReadingsChanged(ctx, users...)
}

// internalDeviceSendBack is "not me": a reading somebody else gave the person goes back to the
// unassigned list of the device. It needs no membership: the reading is theirs.
func (s *Backend) internalDeviceSendBack(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathID(w, r, "device")
	if !ok {
		return
	}
	rid, ok := pathID(w, r, "rid")
	if !ok {
		return
	}
	ctx := r.Context()
	moves, err := s.store.ListDeviceMoves(ctx, id, 0)
	if err != nil {
		internalError(w, err)
		return
	}
	i := slices.IndexFunc(moves, func(m models.DeviceMove) bool { return m.ReadingID == rid && gotFrom(m, u.ID) })
	if i < 0 {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	move := moves[i]
	d, err := s.store.GetSharedDevice(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	members, _, err := s.activeMembers(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	deviceID, err := s.devices.DeviceID(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	res, err := s.body.c.UnassignReading(ctx, bodyapi.DeviceRef(id), deviceID, u.ID, rid)
	if err != nil {
		internalError(w, bodyErr(err))
		return
	}
	done := context.WithoutCancel(ctx)
	ref := models.UnattributedRef{ID: res.ID, DeviceID: id, MeasuredAt: res.MeasuredAt}
	if _, member := members[move.FromUser]; member {
		ref.Candidates = []int64{move.FromUser} // whoever had it may claim it again
	}
	err = s.store.AddUnattributedRef(done, ref)
	if errors.Is(err, store.ErrExists) { // the owner's page made the pointer a moment ago, with nobody on it
		err = s.store.SetUnattributedCandidates(done, id, ref.ID, ref.Candidates)
	}
	if err != nil {
		internalError(w, err)
		return
	}
	if err := s.store.TrimUnattributedRefs(done, id, store.MaxUnattributedPerScale); err != nil {
		log.Warn().Err(err).Int64("device", id).Msg("could not trim the unassigned weigh-ins")
	}
	if err := s.store.MarkDeviceMoveUndone(done, move.ID); err != nil {
		log.Warn().Err(err).Int64("device", id).Msg("could not close a move")
	}
	s.audit(r, move.ByUser, auditDeviceReject, deviceDetail(id))
	text := userDisplayName(u) + " says a reading on " + deviceName(d) + " was not theirs. It is unassigned again."
	for _, who := range slices.Compact([]int64{move.ByUser, move.FromUser}) {
		if _, member := members[who]; member && who != u.ID {
			s.notify(done, who, id, auditDeviceReject, text)
		}
	}
	s.devices.ReadingsChanged(done, u.ID)
	deviceDone(w, "The reading was sent back.")
}

func (s *Backend) internalDeviceAssign(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownerOf(w, r, u)
	if !ok {
		return
	}
	var in apiclient.DeviceAssignForm
	if !internalDecode(w, r, &in) {
		return
	}
	uid, ok := pathID(w, r, "uid")
	if !ok {
		return
	}
	ctx := r.Context()
	// The body service is asked, not the pointer: a weigh-in whose pointer got lost can still be
	// assigned. It only finds a weigh-in of this device.
	it, err := s.body.c.GetUnattributed(ctx, bodyapi.DeviceRef(d.ID), uid)
	if err != nil {
		internalError(w, bodyErr(err))
		return
	}
	if !it.UntrustedTime && it.MeasuredAt.Before(time.Now().Add(-ownerWindow)) { // the owner does not see it either
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	ref := models.UnattributedRef{ID: uid, DeviceID: d.ID, MeasuredAt: it.MeasuredAt}
	members, _, err := s.activeMembers(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if _, member := members[in.ToUserID]; !member {
		deviceRefused(w, notAMemberMsg)
		return
	}
	to, err := s.store.GetUser(ctx, in.ToUserID)
	if err != nil {
		internalError(w, err)
		return
	}
	readingID, ok := s.claimWeighIn(w, r, ref, to)
	if !ok {
		return
	}
	done := context.WithoutCancel(ctx)
	if readingID > 0 && to.ID != u.ID { // so that they can send it back
		s.recordMove(done, nil, models.DeviceMove{DeviceID: d.ID, ReadingID: readingID, ToUser: to.ID, ByUser: u.ID}, 0)
	}
	s.audit(r, to.ID, auditDeviceAssign, deviceDetail(d.ID))
	if to.ID != u.ID {
		s.notify(done, to.ID, d.ID, auditDeviceAssign, userDisplayName(u)+" assigned you a weigh-in of "+noticeTime(ref.MeasuredAt, to)+
			" on "+deviceName(d)+". If it is not yours, you can send it back.")
	}
	s.devices.ReadingsChanged(done, to.ID)
	deviceDone(w, "The weigh-in was assigned.")
}

// ---- members ----

func (s *Backend) internalDeviceMembers(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownerOf(w, r, u)
	if !ok {
		return
	}
	var in apiclient.DeviceMembersForm
	if !internalDecode(w, r, &in) {
		return
	}
	n := 0
	for _, set := range []bool{in.Invite != "", in.Cancel != "", in.Remove != 0, in.Slot != nil, in.Owner != nil} {
		if set {
			n++
		}
	}
	switch {
	case n != 1:
		deviceRefused(w, "Choose one change.")
	case in.Invite != "":
		s.inviteMember(w, r, u, d, strings.TrimSpace(in.Invite))
	case in.Cancel != "":
		s.cancelInvite(w, r, d, strings.TrimSpace(in.Cancel))
	case in.Remove != 0:
		s.removeMember(w, r, u, d, in.Remove)
	case in.Owner != nil:
		s.setOwner(w, r, d, *in.Owner)
	default:
		s.changeSlot(w, r, d, *in.Slot)
	}
}

// userByLogin finds an account by username or e-mail address.
func (s *Backend) userByLogin(ctx context.Context, login string) (models.User, error) {
	if strings.Contains(login, "@") {
		return s.store.GetUserByEmail(ctx, login)
	}
	names, err := s.userNames(ctx)
	if err != nil {
		return models.User{}, err
	}
	for _, x := range names {
		if strings.EqualFold(x.Username, login) {
			return x, nil
		}
	}
	return models.User{}, store.ErrNotFound
}

// inviteSent is the answer to every invitation that passed the limits, so that it says nothing about
// whether the account exists.
const inviteSent = "If that user exists, they have been invited."

func (s *Backend) inviteMember(w http.ResponseWriter, r *http.Request, u models.User, d models.SharedDevice, login string) {
	ctx := r.Context()
	if login == "" || len(login) > maxInviteNameLength {
		deviceRefused(w, "Enter a username or an e-mail address.")
		return
	}
	// Both limits are checked before the account is looked up, so they say nothing about it either.
	_, pending, err := s.activeMembers(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if pending >= maxPendingInvites {
		deviceRefused(w, "There are too many invitations waiting for this scale.")
		return
	}
	allowed, err := s.auditCapped(r, u.ID, 0, auditDeviceInvite, deviceDetail(d.ID), store.AuditCap{Max: maxInvitesPerDay})
	if err != nil {
		internalError(w, err)
		return
	}
	if !allowed {
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, "You can send at most "+strconv.Itoa(maxInvitesPerDay)+" invitations a day.")
		return
	}
	x, err := s.userByLogin(ctx, login)
	if err == nil {
		err = s.store.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: d.ID, UserID: x.ID, State: models.DeviceMemberPending, InvitedBy: &u.ID})
		if err == nil {
			s.auditAs(r, 0, x.ID, auditDeviceInvited, deviceDetail(d.ID))
			s.notify(ctx, x.ID, d.ID, auditDeviceInvite, userDisplayName(u)+" invited you to "+deviceName(d)+
				". Its owners can see and move the readings taken on it. Accept or decline on your Scales page.")
		}
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrExists) {
		internalError(w, err)
		return
	}
	deviceDone(w, inviteSent)
}

// inviteWithdrawn is the answer to every withdrawal, so that it says nothing about whether the
// account exists or was invited.
const inviteWithdrawn = "If that user had an invitation waiting, it was withdrawn."

func (s *Backend) cancelInvite(w http.ResponseWriter, r *http.Request, d models.SharedDevice, login string) {
	ctx := r.Context()
	if login == "" || len(login) > maxInviteNameLength {
		deviceRefused(w, "Enter a username or an e-mail address.")
		return
	}
	x, err := s.userByLogin(ctx, login)
	if err == nil {
		if err = s.store.CancelDeviceInvite(ctx, d.ID, x.ID); err == nil {
			// As for the invitation: the record names the invited, not the owner, who must not learn
			// from their own log that the account exists.
			s.auditAs(r, 0, x.ID, auditDeviceCancel, deviceDetail(d.ID))
		}
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		internalError(w, err)
		return
	}
	deviceDone(w, inviteWithdrawn)
}

// activeTarget refuses a user who is not an active member of the device.
func (s *Backend) activeTarget(w http.ResponseWriter, r *http.Request, deviceID, userID int64) bool {
	m, err := s.store.GetDeviceMember(r.Context(), deviceID, userID)
	if err == nil && m.State != models.DeviceMemberActive {
		err = store.ErrNotFound
	}
	if err != nil {
		internalError(w, err)
		return false
	}
	return true
}

func (s *Backend) removeMember(w http.ResponseWriter, r *http.Request, u models.User, d models.SharedDevice, userID int64) {
	if !s.activeTarget(w, r, d.ID, userID) || !s.dropMember(w, r, d.ID, userID) {
		return
	}
	s.audit(r, userID, auditDeviceRemove, deviceDetail(d.ID))
	if userID != u.ID {
		s.notify(r.Context(), userID, d.ID, auditDeviceRemove, userDisplayName(u)+" removed you from "+deviceName(d)+".")
	}
	deviceDone(w, "The member was removed.")
}

// setOwner gives or takes the owner role of an active member, and tells them.
func (s *Backend) setOwner(w http.ResponseWriter, r *http.Request, d models.SharedDevice, f apiclient.DeviceOwnerForm) {
	ctx := r.Context()
	if !s.activeTarget(w, r, d.ID, f.UserID) {
		return
	}
	switch err := s.store.SetDeviceMemberOwner(ctx, d.ID, f.UserID, f.Owner); {
	case errors.Is(err, store.ErrLastOwner):
		deviceRefused(w, lastOwnerMsg)
		return
	case err != nil:
		internalError(w, err)
		return
	}
	s.audit(r, f.UserID, auditDeviceOwner, deviceDetail(d.ID)+" owner="+strconv.FormatBool(f.Owner))
	if f.UserID != currentUser(r).ID {
		verb := "You are no longer an owner of "
		if f.Owner {
			verb = "You are now an owner of "
		}
		s.notify(ctx, f.UserID, d.ID, auditDeviceOwner, verb+deviceName(d)+".")
	}
	deviceDone(w, "The owners were saved.")
}

func (s *Backend) changeSlot(w http.ResponseWriter, r *http.Request, d models.SharedDevice, f apiclient.DeviceSlotForm) {
	if !s.activeTarget(w, r, d.ID, f.UserID) {
		return
	}
	ctx := r.Context()
	target, err := s.store.GetUser(ctx, f.UserID)
	if err != nil {
		internalError(w, err)
		return
	}
	refusal, err := s.devices.SetSlot(ctx, d.ID, target, deviceSlot{ShortName: f.ShortName, Screens: f.Screens})
	switch {
	case err != nil:
		internalError(w, err)
	case refusal != "":
		deviceRefused(w, refusal)
	default:
		s.audit(r, f.UserID, auditDeviceSlot, deviceDetail(d.ID))
		deviceDone(w, "Saved.")
	}
}

// internalAdminDeviceOwner lets an administrator set or remove an owner of any device.
func (s *Backend) internalAdminDeviceOwner(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := pathID(w, r, "device")
	if !ok {
		return
	}
	var in apiclient.DeviceOwnerForm
	if !internalDecode(w, r, &in) {
		return
	}
	d, err := s.store.GetSharedDevice(r.Context(), id)
	if err != nil {
		internalError(w, err)
		return
	}
	s.setOwner(w, r, d, in)
}
