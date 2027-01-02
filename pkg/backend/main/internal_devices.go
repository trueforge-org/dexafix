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

// The routes of the shared devices (design sections 6.5, 8 and 24): the person's page and the owner's
// page of a scale. Members and roles belong to the household (internal_households.go). Every rule is
// checked here; the web process only passes the request on.

func (s *Backend) internalDeviceRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}/devices"
	mux.HandleFunc("GET "+p, s.internalUser(s.internalDevices))
	mux.HandleFunc("POST "+p+"/notices/read", s.internalUser(s.internalDeviceNoticesRead))
	mux.HandleFunc("POST "+p+"/unassigned/{uid}", s.internalUser(s.internalDeviceWeighInAnswer))
	mux.HandleFunc("GET "+p+"/scales/{device}", s.internalUser(s.internalOwnerDevice))
	mux.HandleFunc("POST "+p+"/scales/{device}/move", s.internalUser(s.internalDeviceMove))
	mux.HandleFunc("POST "+p+"/scales/{device}/readings/{rid}/reject", s.internalUser(s.internalDeviceSendBack))
	mux.HandleFunc("POST "+p+"/scales/{device}/unassigned/{uid}/assign", s.internalUser(s.internalDeviceAssign))
	mux.HandleFunc("DELETE "+p+"/scales/{device}/unassigned/{uid}", s.internalUser(s.internalDeviceDiscard))
	mux.HandleFunc("POST "+p+"/scales/{device}/slots", s.internalUser(s.internalDeviceSlot))
	mux.HandleFunc("POST "+apiclient.Prefix+"/users/{id}/households/{hid}/devices/{device}/setup", s.internalUser(s.internalDeviceSetup))
}

func deviceDone(w http.ResponseWriter, msg string) {
	internalJSON(w, http.StatusOK, apiclient.DeviceResult{Message: msg})
}

func deviceRefused(w http.ResponseWriter, msg string) {
	internalJSON(w, http.StatusOK, apiclient.DeviceResult{Message: msg, Refused: true})
}

const (
	alreadyHasMsg = "They already have this reading."
	notAMemberMsg = "Choose an active member of the scale."
)

// ---- the person's page ----

// myScale is a shared scale with the person's membership of its household.
type myScale struct {
	device models.SharedDevice
	member models.HouseholdMember
}

func householdMatView(d models.SharedDevice, owner bool) apiclient.HouseholdMat {
	return apiclient.HouseholdMat{DeviceID: d.ID, HouseholdID: d.HouseholdID, Label: d.Label, TimeZone: d.TimeZone, Enabled: d.Enabled, LastSeenAt: d.LastSeenAt, Owner: owner}
}

// memberDevices are the shared devices of the households the person is an active member of, split
// into scales and Sleep mats.
func (s *Backend) memberDevices(ctx context.Context, memberships []models.HouseholdMember) (scales []myScale, mats []apiclient.HouseholdMat, err error) {
	for _, m := range memberships {
		if m.State != models.HouseholdMemberActive {
			continue
		}
		devices, err := s.store.ListHouseholdDevices(ctx, m.HouseholdID)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range devices {
			if isSleepMat(d) {
				mats = append(mats, householdMatView(d, m.Owner))
			} else {
				scales = append(scales, myScale{device: d, member: m})
			}
		}
	}
	return scales, mats, nil
}

// scalesOf are the scales of the households the person is an active member of.
func (s *Backend) scalesOf(ctx context.Context, memberships []models.HouseholdMember) ([]myScale, error) {
	scales, _, err := s.memberDevices(ctx, memberships)
	return scales, err
}

// claimableWeighIns are the unassigned weigh-ins that name the person, on the scales they are on.
func (s *Backend) claimableWeighIns(ctx context.Context, userID int64, scales []myScale) ([]models.UnattributedRef, error) {
	refs, err := s.store.ListUnattributedRefsForUser(ctx, userID)
	return slices.DeleteFunc(refs, func(ref models.UnattributedRef) bool {
		return !slices.ContainsFunc(scales, func(x myScale) bool { return x.device.ID == ref.DeviceID })
	}), err
}

func (s *Backend) internalDevices(w http.ResponseWriter, r *http.Request, u models.User) {
	ctx := r.Context()
	page := apiclient.DevicesPage{
		Devices: []apiclient.MyDevice{}, Mats: []apiclient.HouseholdMat{}, Unassigned: []apiclient.DeviceWeighIn{},
		Received: []apiclient.ReceivedReading{}, Notices: []apiclient.DeviceNotice{},
	}
	names, err := s.userNames(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	memberships, err := s.store.ListUserHouseholdMemberships(ctx, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	scales, mats, err := s.memberDevices(ctx, memberships)
	if err != nil {
		internalError(w, err)
		return
	}
	page.Mats = append(page.Mats, mats...)
	labels, owns := map[int64]string{}, map[int64]bool{}
	for _, x := range scales {
		d, m := x.device, x.member
		slots, err := s.devices.Slots(ctx, d.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		_, options, err := s.devices.Options(ctx, d.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		p := options[u.ID]
		if p.BodyType == "" {
			p.BodyType = slots[u.ID].BodyType
		}
		labels[d.ID], owns[d.ID] = d.Label, m.Owner
		page.Devices = append(page.Devices, apiclient.MyDevice{DeviceID: d.ID, HouseholdID: m.HouseholdID, Label: d.Label, ShortName: slots[u.ID].ShortName, Screens: slots[u.ID].Screens, BodyType: p.BodyType, Owner: m.Owner, ScreenNames: p.Screens, Pacemaker: p.Pacemaker, Features: p.Features})
	}
	refs, err := s.claimableWeighIns(ctx, u.ID, scales)
	if err != nil {
		internalError(w, err)
		return
	}
	for _, ref := range refs {
		label := labels[ref.DeviceID]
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
		page.Notices = append(page.Notices, apiclient.DeviceNotice{ID: n.ID, DeviceID: n.DeviceID, HouseholdID: n.HouseholdID, Kind: n.Kind, Text: n.Text, At: n.CreatedAt, Read: n.ReadAt != nil})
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
	members, err := s.activeMembers(ctx, ref.DeviceID)
	// Only a member of the device, and only one it named or an owner, knows that it exists.
	if m, member := members[u.ID]; err == nil && (!member || (!m.Owner && !slices.Contains(ref.Candidates, u.ID))) {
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

// ---- the owner's page ----

func (s *Backend) internalOwnerDevice(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownerOf(w, r, u)
	if !ok {
		return
	}
	ctx := r.Context()
	members, err := s.activeMembers(ctx, d.ID)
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
	leftOut, err := s.devices.LeftOut(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	bodyTypes, err := s.devices.BodyTypes(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	pacemakers, err := s.devices.Pacemakers(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	options, people, err := s.devices.Options(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	view := apiclient.OwnerDeviceView{ScaleOptions: options, DeviceID: d.ID, HouseholdID: d.HouseholdID, Label: d.Label, CanBodyType: bodyTypes, CanPacemaker: pacemakers, Members: []apiclient.DevicePerson{}, Readings: []apiclient.DeviceOwnerReading{}, Unassigned: []apiclient.DeviceWeighIn{}}
	for id, m := range members {
		view.Members = append(view.Members, apiclient.DevicePerson{UserID: id, Name: userDisplayName(names[id]), ShortName: slots[id].ShortName, Screens: slots[id].Screens, BodyType: slots[id].BodyType, Pacemaker: slots[id].Pacemaker, Owner: m.Owner, Missing: leftOut[id], SlotOptions: people[id].SlotOptions})
		if id == u.ID || names[id].IsProfile() {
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
// starting at the cursor.
func (s *Backend) ownerWaiting(ctx context.Context, view *apiclient.OwnerDeviceView, since time.Time, cursor string) error {
	items, next, err := s.waitingOf(ctx, view.DeviceID, since, bodyapi.Page{Before: cursor}, 1)
	if err != nil {
		return err
	}
	for _, it := range items {
		view.Unassigned = append(view.Unassigned, deviceWeighIn(view.DeviceID, it))
	}
	view.WaitingNext = next
	return nil
}

// deviceWeighIn is an unassigned weigh-in as an owner sees it.
func deviceWeighIn(deviceID int64, it models.UnattributedReading) apiclient.DeviceWeighIn {
	x := apiclient.DeviceWeighIn{ID: it.ID, DeviceID: deviceID, MeasuredAt: it.MeasuredAt}
	if it.Group.Reading != nil {
		x.WeightKg, x.FatRatioPct = it.Group.Reading.WeightKg, it.Group.Reading.FatRatioPct
	}
	return x
}

// waitingOf reads the unassigned weigh-ins of a device that an owner sees, newest first, from the
// page on until it has at least atLeast of them or there are no more, and gives a pointer to any that
// lost theirs. next asks for what follows.
func (s *Backend) waitingOf(ctx context.Context, deviceID int64, since time.Time, page bodyapi.Page, atLeast int) (out []models.UnattributedReading, next string, err error) {
	refs, err := s.store.ListUnattributedRefs(ctx, deviceID)
	if err != nil {
		return nil, "", err
	}
	pointed := map[int64]bool{}
	for _, ref := range refs {
		pointed[ref.ID] = true
	}
	for {
		items, next, err := s.body.c.Unattributed(ctx, bodyapi.DeviceRef(deviceID), page)
		if err != nil {
			return nil, "", bodyErr(err)
		}
		for _, it := range items {
			if !it.UntrustedTime && it.MeasuredAt.Before(since) {
				continue
			}
			if !pointed[it.ID] {
				err := s.store.AddUnattributedRef(context.WithoutCancel(ctx), models.UnattributedRef{ID: it.ID, DeviceID: deviceID, MeasuredAt: it.MeasuredAt})
				if err != nil && !errors.Is(err, store.ErrExists) {
					return nil, "", err
				}
			}
			out = append(out, it)
		}
		// A page of only old ones is skipped: an untrusted time may be older still.
		if len(out) >= atLeast || next == "" {
			return out, next, nil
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
	members, err := s.activeMembers(ctx, d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if _, member := members[in.ToUserID]; !member {
		deviceRefused(w, notAMemberMsg)
		return
	}
	if !s.recentCode(w, r, u) {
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
		now, err := s.activeMembers(ctx, d.ID)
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
	members, err := s.activeMembers(ctx, id)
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
	s.assignWeighIn(w, r, u, d)
}

// assignWeighIn gives the unassigned weigh-in {uid} of the device to an active member of its
// household. The caller has checked that u is an owner of it.
func (s *Backend) assignWeighIn(w http.ResponseWriter, r *http.Request, u models.User, d models.SharedDevice) {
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
	members, err := s.activeMembers(ctx, d.ID)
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

func (s *Backend) internalDeviceDiscard(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownerOf(w, r, u)
	if !ok {
		return
	}
	s.discardWeighIn(w, r, d)
}

// discardWeighIn deletes the unassigned weigh-in {uid} of the device and the pointer to it. The
// caller has checked that the person is an owner of the device's household; the body service only
// finds a weigh-in of this device. The 90 days of the owner's view apply, as for assigning.
func (s *Backend) discardWeighIn(w http.ResponseWriter, r *http.Request, d models.SharedDevice) {
	uid, ok := pathID(w, r, "uid")
	if !ok {
		return
	}
	ctx := r.Context()
	it, err := s.body.c.GetUnattributed(ctx, bodyapi.DeviceRef(d.ID), uid)
	if err != nil {
		internalError(w, bodyErr(err))
		return
	}
	if !it.UntrustedTime && it.MeasuredAt.Before(time.Now().Add(-ownerWindow)) {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	if err := s.body.c.DeleteUnattributed(ctx, bodyapi.DeviceRef(d.ID), uid); err != nil {
		internalError(w, bodyErr(err))
		return
	}
	s.audit(r, 0, auditDeviceDiscard, deviceDetail(d.ID))
	// A pointer that stays behind is harmless (nothing can be assigned through it) and expires.
	if err := s.store.DeleteUnattributedRef(context.WithoutCancel(ctx), uid); err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Warn().Err(err).Int64("device", d.ID).Msg("could not remove the pointer of a deleted weigh-in")
	}
	deviceDone(w, "The weigh-in was deleted.")
}

// ---- slots ----

// internalDeviceSlot lets an owner change the slot of a member of the household.
func (s *Backend) internalDeviceSlot(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownerOf(w, r, u)
	if !ok {
		return
	}
	var f apiclient.DeviceSlotForm
	if !internalDecode(w, r, &f) {
		return
	}
	ctx := r.Context()
	if _, err := s.activeMembership(ctx, d.HouseholdID, f.UserID); err != nil {
		internalError(w, err)
		return
	}
	target, err := s.store.GetUser(ctx, f.UserID)
	if err != nil {
		internalError(w, err)
		return
	}
	refusal, err := s.devices.SetSlot(ctx, d.ID, target, deviceSlot{ShortName: f.ShortName, Screens: f.Screens, BodyType: f.BodyType, Pacemaker: f.Pacemaker})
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

func (s *Backend) internalDeviceSetup(w http.ResponseWriter, r *http.Request, u models.User) {
	hid, ok := pathID(w, r, "hid")
	if !ok {
		return
	}
	d, ok := s.ownerOf(w, r, u)
	if !ok {
		return
	}
	if hid != d.HouseholdID {
		internalError(w, store.ErrNotFound)
		return
	}
	s.saveDeviceSetup(w, r, d.ID)
}

func (s *Backend) saveDeviceSetup(w http.ResponseWriter, r *http.Request, id int64) {
	var f apiclient.ScaleSetupForm
	if !internalDecode(w, r, &f) {
		return
	}
	refusal, err := s.devices.SetSetup(r.Context(), id, f)
	switch {
	case err != nil:
		internalError(w, err)
	case refusal != "":
		deviceRefused(w, refusal)
	default:
		s.audit(r, 0, auditDeviceSetup, deviceDetail(id))
		deviceDone(w, "Saved. The scale receives these settings the next time it connects.")
	}
}
