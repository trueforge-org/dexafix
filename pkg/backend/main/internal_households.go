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
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The routes of the households (design section 24): the person's households and invitations, what a
// household's owners may do with it, and the administrator's view of all of them. A person who joins
// a household gets a place on each of its scales and loses them all on leaving. Every rule is checked
// here.

const (
	// maxOwnedHouseholds is how many households someone who is not an administrator can make.
	maxOwnedHouseholds = 3

	householdLastOwnerMsg = "This is the last owner of the household. Make another member an owner first, or delete the household."
	householdNameMsg      = "The name is required, with at most 64 characters and no control characters."
	householdSavedMsg     = "The household was saved."
	householdNotOwnerMsg  = "Only an owner of this household can do that."
	tooManyWaitingMsg     = "There are too many invitations waiting for this household."
)

var householdFullMsg = "This household already has " + strconv.Itoa(store.MaxHouseholdMembers) + " members."

func (s *Backend) internalHouseholdRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}/households"
	mux.HandleFunc("GET "+p, s.internalUser(s.internalHouseholds))
	mux.HandleFunc("POST "+p, s.internalUser(s.internalHouseholdCreate))
	mux.HandleFunc("GET "+p+"/{hid}", s.internalUser(s.internalHousehold))
	mux.HandleFunc("POST "+p+"/{hid}", s.internalUser(s.internalHouseholdRename))
	mux.HandleFunc("DELETE "+p+"/{hid}", s.internalUser(s.internalHouseholdDelete))
	mux.HandleFunc("POST "+p+"/{hid}/members", s.internalUser(s.internalHouseholdMembers))
	mux.HandleFunc("POST "+p+"/{hid}/answer", s.internalUser(s.internalHouseholdAnswer))
	mux.HandleFunc("POST "+p+"/{hid}/leave", s.internalUser(s.internalHouseholdLeave))
	mux.HandleFunc("POST "+p+"/{hid}/devices/{device}", s.internalUser(s.internalHouseholdScaleSave))
	mux.HandleFunc("DELETE "+p+"/{hid}/devices/{device}", s.internalUser(s.internalHouseholdScaleDelete))
	mux.HandleFunc("POST "+p+"/{hid}/devices/{device}/capture", s.internalUser(s.internalHouseholdCapture))
	s.internalProfileRoutes(mux)
	mux.HandleFunc("GET "+p+"/{hid}/unassigned", s.internalUser(s.internalHouseholdWaiting))
	mux.HandleFunc("POST "+p+"/{hid}/devices/{device}/unassigned/{uid}/assign", s.internalUser(s.internalHouseholdAssign))
	s.internalImportRoutes(mux, p)
	mux.HandleFunc("DELETE "+p+"/{hid}/devices/{device}/unassigned/{uid}", s.internalUser(s.internalHouseholdDiscard))
	a := apiclient.Prefix + "/admin/households"
	mux.HandleFunc("GET "+a, s.internalAdmin(s.internalAdminHouseholds))
	mux.HandleFunc("POST "+a, s.internalAdmin(s.internalAdminHouseholdCreate))
	mux.HandleFunc("POST "+a+"/settings", s.internalAdmin(s.internalAdminHouseholdSettings))
	mux.HandleFunc("POST "+a+"/{hid}", s.internalAdmin(s.internalAdminHouseholdRename))
	mux.HandleFunc("DELETE "+a+"/{hid}", s.internalAdmin(s.internalAdminHouseholdDelete))
	mux.HandleFunc("POST "+a+"/{hid}/members", s.internalAdmin(s.internalAdminHouseholdMembers))
}

func householdDetail(id int64) string { return "household=" + strconv.FormatInt(id, 10) }

func householdQuoted(h models.Household) string { return "the household " + strconv.Quote(h.Name) }

func (s *Backend) householdCreation() string {
	if s.cfg().usersMayMakeHouseholds {
		return apiclient.HouseholdsByUsers
	}
	return apiclient.HouseholdsByAdmins
}

// stepUp asks for what a risky change of a household needs: a recent code from someone with
// two-step verification, and the password.
func (s *Backend) stepUp(w http.ResponseWriter, r *http.Request, u models.User, current string) bool {
	return s.recentCode(w, r, u) && s.internalConfirmPassword(w, r, u, current)
}

// recentCode asks someone with two-step verification for a recent code.
func (s *Backend) recentCode(w http.ResponseWriter, r *http.Request, u models.User) bool {
	need, err := s.needsSecondFactor(r, u)
	if err != nil {
		internalError(w, err)
		return false
	}
	if need {
		internalFail(w, http.StatusForbidden, apiclient.CodeStepUp, "enter a verification code first")
		return false
	}
	return true
}

// memberHousehold loads the household of the path for an active member; to anyone else it does not
// exist.
func (s *Backend) memberHousehold(w http.ResponseWriter, r *http.Request, u models.User) (models.Household, models.HouseholdMember, bool) {
	var h models.Household
	var m models.HouseholdMember
	id, ok := pathID(w, r, "hid")
	if !ok {
		return h, m, false
	}
	m, err := s.activeMembership(r.Context(), id, u.ID)
	if err == nil {
		h, err = s.store.GetHousehold(r.Context(), id)
	}
	if err != nil {
		internalError(w, err)
		return h, m, false
	}
	return h, m, true
}

// ownerHousehold is memberHousehold for an owner; another member is refused.
func (s *Backend) ownerHousehold(w http.ResponseWriter, r *http.Request, u models.User) (models.Household, bool) {
	h, m, ok := s.memberHousehold(w, r, u)
	if ok && !m.Owner {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, householdNotOwnerMsg)
		return h, false
	}
	return h, ok
}

// anyHousehold loads the household of the path, for an administrator.
func (s *Backend) anyHousehold(w http.ResponseWriter, r *http.Request) (models.Household, bool) {
	id, ok := pathID(w, r, "hid")
	if !ok {
		return models.Household{}, false
	}
	h, err := s.store.GetHousehold(r.Context(), id)
	if err != nil {
		internalError(w, err)
		return h, false
	}
	return h, true
}

// householdsHeld is what counts against maxOwnedHouseholds: the households the user owns or, when
// that is more, those they made that still exist. Handing one over or leaving it frees no place.
func (s *Backend) householdsHeld(ctx context.Context, userID int64) (int, error) {
	all, err := s.store.ListUserHouseholdMemberships(ctx, userID)
	if err != nil {
		return 0, err
	}
	households, err := s.store.ListHouseholds(ctx)
	owned, created := 0, 0
	for _, m := range all {
		if m.Owner && m.State == models.HouseholdMemberActive {
			owned++
		}
	}
	for _, h := range households {
		if h.CreatedBy == userID {
			created++
		}
	}
	return max(owned, created), err
}

// ---- the person's households ----

func (s *Backend) internalHouseholds(w http.ResponseWriter, r *http.Request, u models.User) {
	ctx := r.Context()
	page := apiclient.HouseholdsPage{Households: []apiclient.MyHousehold{}, Invites: []apiclient.HouseholdInvite{}}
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
	for _, m := range memberships {
		if m.State == models.HouseholdMemberDeclined {
			continue
		}
		h, err := s.store.GetHousehold(ctx, m.HouseholdID)
		if err != nil {
			internalError(w, err)
			return
		}
		if m.State == models.HouseholdMemberPending {
			inv := apiclient.HouseholdInvite{HouseholdID: h.ID, Name: h.Name, At: m.InvitedAt}
			if m.InvitedBy != nil {
				if by, ok := names[*m.InvitedBy]; ok {
					inv.InvitedBy = userDisplayName(by)
				}
			}
			page.Invites = append(page.Invites, inv)
			continue
		}
		mine := apiclient.MyHousehold{ID: h.ID, Name: h.Name, Owner: m.Owner}
		if m.Owner {
			if mine.Waiting, err = s.countWaiting(ctx, h.ID); err != nil {
				internalError(w, err)
				return
			}
		}
		page.Households = append(page.Households, mine)
	}
	page.CanCreate = u.IsAdmin()
	if !page.CanCreate && s.cfg().usersMayMakeHouseholds {
		held, err := s.householdsHeld(ctx, u.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		page.CanCreate = held < maxOwnedHouseholds
	}
	internalJSON(w, http.StatusOK, page)
}

// householdName reads and checks the name of a form.
func householdName(w http.ResponseWriter, r *http.Request) (apiclient.HouseholdForm, bool) {
	var in apiclient.HouseholdForm
	if !internalDecode(w, r, &in) {
		return in, false
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || !validScaleLabel(in.Name) {
		deviceRefused(w, householdNameMsg)
		return in, false
	}
	return in, true
}

func (s *Backend) internalHouseholdCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	if !u.IsAdmin() && !s.cfg().usersMayMakeHouseholds {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "Only an administrator can create a household.")
		return
	}
	in, ok := householdName(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	h, err := s.store.CreateHousehold(ctx, models.Household{Name: in.Name, CreatedBy: u.ID}, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if !u.IsAdmin() {
		// Counted after it was made, so that requests at once cannot pass the limit together.
		n, err := s.householdsHeld(ctx, u.ID)
		if err != nil || n > maxOwnedHouseholds {
			if derr := s.store.DeleteHousehold(context.WithoutCancel(ctx), h.ID); derr != nil {
				log.Warn().Err(derr).Int64("household", h.ID).Msg("could not take back a household over the limit")
			}
			if err != nil {
				internalError(w, err)
				return
			}
			deviceRefused(w, "You can own at most "+strconv.Itoa(maxOwnedHouseholds)+" households.")
			return
		}
	}
	s.audit(r, 0, auditHouseholdCreate, householdDetail(h.ID))
	internalJSON(w, http.StatusOK, apiclient.HouseholdResult{ID: h.ID, Message: "The household was created."})
}

// householdScales are the scales of a household as a page shows them; details adds what only its
// owners and administrators see.
func (s *Backend) householdScales(ctx context.Context, householdID int64, details bool) ([]apiclient.HouseholdScale, error) {
	devices, err := s.store.ListHouseholdDevices(ctx, householdID)
	if err != nil {
		return nil, err
	}
	out := make([]apiclient.HouseholdScale, 0, len(devices))
	for _, d := range devices {
		x := apiclient.HouseholdScale{DeviceID: d.ID, Label: d.Label, TimeZone: d.TimeZone, Enabled: d.Enabled, Battery: d.BatteryLevel, LastSeenAt: d.LastSeenAt}
		if details && s.yow != nil {
			if err := s.yowScaleState(ctx, &x); err != nil {
				return nil, err
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func (s *Backend) internalHousehold(w http.ResponseWriter, r *http.Request, u models.User) {
	h, me, ok := s.memberHousehold(w, r, u)
	if !ok {
		return
	}
	ctx := r.Context()
	members, err := s.activeHouseholdMembers(ctx, h.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	names, err := s.userNames(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	view := apiclient.HouseholdView{ID: h.ID, Name: h.Name, Owner: me.Owner, Members: []apiclient.HouseholdPerson{}}
	for id, m := range members {
		if me.Owner || m.Owner || id == u.ID {
			view.Members = append(view.Members, apiclient.HouseholdPerson{UserID: id, Name: userDisplayName(names[id]), Owner: m.Owner, Profile: names[id].IsProfile()})
		}
	}
	slices.SortFunc(view.Members, func(a, b apiclient.HouseholdPerson) int {
		return strings.Compare(a.Name+"\x00"+strconv.FormatInt(a.UserID, 10), b.Name+"\x00"+strconv.FormatInt(b.UserID, 10))
	})
	if view.Scales, err = s.householdScales(ctx, h.ID, me.Owner); err != nil {
		internalError(w, err)
		return
	}
	for _, scale := range view.Scales {
		leftOut, err := s.devices.LeftOut(ctx, scale.DeviceID)
		if err != nil {
			internalError(w, err)
			return
		}
		for i, m := range view.Members {
			if missing := leftOut[m.UserID]; missing != "" && (me.Owner || m.UserID == u.ID) {
				view.Members[i].Missing = missing
			}
		}
	}
	internalJSON(w, http.StatusOK, view)
}

func (s *Backend) internalHouseholdRename(w http.ResponseWriter, r *http.Request, u models.User) {
	if h, ok := s.ownerHousehold(w, r, u); ok {
		s.renameHousehold(w, r, h)
	}
}

func (s *Backend) renameHousehold(w http.ResponseWriter, r *http.Request, h models.Household) {
	in, ok := householdName(w, r)
	if !ok {
		return
	}
	if err := s.store.RenameHousehold(r.Context(), h.ID, in.Name); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditHouseholdRename, householdDetail(h.ID))
	deviceDone(w, householdSavedMsg)
}

func (s *Backend) internalHouseholdDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	if h, ok := s.ownerHousehold(w, r, u); ok {
		s.deleteHousehold(w, r, u, userDisplayName(u), h)
	}
}

// deleteHousehold removes the scales of the household and then the household. who is how the other
// members are told who did it.
func (s *Backend) deleteHousehold(w http.ResponseWriter, r *http.Request, u models.User, who string, h models.Household) {
	var in apiclient.PasswordForm
	if !internalDecode(w, r, &in) || !s.stepUp(w, r, u, in.Current) {
		return
	}
	ctx := r.Context()
	members, err := s.activeHouseholdMembers(ctx, h.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	devices, err := s.store.ListHouseholdDevices(ctx, h.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	profiles, err := s.store.ListProfiles(ctx, h.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	// The scales go first, so that a failure leaves the household to be deleted again.
	for _, d := range devices {
		if _, err := s.removeScale(ctx, d.ID); err != nil {
			internalError(w, err)
			return
		}
		s.audit(r, 0, auditYowDeleted, deviceDetail(d.ID))
	}
	if err := s.store.DeleteHousehold(ctx, h.ID); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditHouseholdDelete, householdDetail(h.ID))
	s.forgetGoneProfiles(ctx, profiles)
	s.yowDropHouseholdBridges(ctx, h.ID)
	for id := range members {
		if id != u.ID {
			s.notifyHousehold(ctx, id, 0, auditHouseholdDelete, who+" deleted "+householdQuoted(h)+" and removed its scales.")
		}
	}
	deviceDone(w, "The household was deleted.")
}

// ---- slots ----

// joinSlots gives a new member a place on each scale of the household, where there is room. A
// failure is only logged: the membership stands, and an owner can add the place.
func (s *Backend) joinSlots(ctx context.Context, householdID, userID int64) {
	ctx = context.WithoutCancel(ctx)
	u, err := s.store.GetUser(ctx, userID)
	var devices []models.SharedDevice
	if err == nil {
		devices, err = s.store.ListHouseholdDevices(ctx, householdID)
	}
	if err != nil {
		log.Warn().Err(err).Int64("household", householdID).Msg("could not give a new member a place on the scales")
		return
	}
	for _, d := range devices {
		err := s.withMemberSlotsOnly(ctx, d.ID, householdID, func() error { return s.devices.AddMember(ctx, d.ID, u) })
		if err != nil {
			log.Warn().Err(err).Int64("device", d.ID).Msg("could not give a new member a place on a device")
		}
	}
}

// dropStaleSlots takes away the places on the device of everyone who is not an active member of the
// household.
func (s *Backend) dropStaleSlots(ctx context.Context, deviceID, householdID int64) error {
	slots, err := s.devices.Slots(ctx, deviceID)
	if err != nil {
		return err
	}
	members, err := s.activeHouseholdMembers(ctx, householdID)
	if err != nil {
		return err
	}
	for id := range slots {
		if _, member := members[id]; member {
			continue
		}
		if err := s.devices.RemoveMember(ctx, deviceID, id); err != nil {
			return err
		}
	}
	return nil
}

// withMemberSlotsOnly runs add between two sweeps of the places of non-members: the first frees
// places a failed removal left, the second takes back one that was added for somebody who was
// removed while add ran.
func (s *Backend) withMemberSlotsOnly(ctx context.Context, deviceID, householdID int64, add func() error) error {
	if err := s.dropStaleSlots(ctx, deviceID, householdID); err != nil {
		return err
	}
	if err := add(); err != nil {
		return err
	}
	return s.dropStaleSlots(ctx, deviceID, householdID)
}

// dropMember removes a member: first the membership, which the store refuses for the last owner and
// for an actor who is no owner any more, and then their places on the scales, so that a refusal
// touches none. A place that stays behind is not sent to the scale, and the next filling of the
// places drops it.
func (s *Backend) dropMember(w http.ResponseWriter, r *http.Request, actorID, householdID, userID int64) bool {
	ctx := context.WithoutCancel(r.Context())
	// Before the removal: one that empties the household unbinds its scales.
	devices, err := s.store.ListHouseholdDevices(ctx, householdID)
	if err != nil {
		internalError(w, err)
		return false
	}
	// One that empties the household takes its profiles with it.
	profiles, err := s.store.ListProfiles(ctx, householdID)
	if err != nil {
		internalError(w, err)
		return false
	}
	switch err := s.store.RemoveHouseholdMember(ctx, actorID, householdID, userID); {
	case errors.Is(err, store.ErrLastOwner):
		deviceRefused(w, householdLastOwnerMsg)
		return false
	case err != nil:
		internalError(w, err)
		return false
	}
	for _, d := range devices {
		if err := s.devices.RemoveMember(ctx, d.ID, userID); err != nil && !errors.Is(err, store.ErrNotFound) {
			log.Warn().Err(err).Int64("device", d.ID).Msg("could not take the place of a removed member off a device")
			if s.yow != nil {
				s.yow.svc.InvalidateRoster(d.ID)
			}
		}
	}
	s.forgetGoneProfiles(ctx, profiles)
	s.yowDropBridge(ctx, userID)
	return true
}

// ---- leaving and answering ----

// tellOwners tells the owners of the household, except the one who did it.
func (s *Backend) tellOwners(ctx context.Context, householdID, except int64, kind, text string) {
	members, err := s.activeHouseholdMembers(ctx, householdID)
	if err != nil {
		log.Warn().Err(err).Int64("household", householdID).Msg("could not tell the owners of a household")
		return
	}
	for id, m := range members {
		if m.Owner && id != except {
			s.notifyHousehold(ctx, id, householdID, kind, text)
		}
	}
}

func (s *Backend) internalHouseholdAnswer(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathID(w, r, "hid")
	if !ok {
		return
	}
	var in apiclient.HouseholdAnswer
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	m, err := s.store.GetHouseholdMember(ctx, id, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	h, err := s.store.GetHousehold(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	switch in.Action {
	case apiclient.HouseholdDecline:
		if err := s.store.DeclineHouseholdInvite(ctx, id, u.ID); err != nil {
			internalError(w, err)
			return
		}
		s.audit(r, 0, auditHouseholdDecline, householdDetail(id))
		deviceDone(w, "The invitation was declined.")
	case apiclient.HouseholdAccept:
		switch err := s.store.AcceptHouseholdInvite(ctx, id, u.ID); {
		case errors.Is(err, store.ErrHouseholdFull):
			deviceRefused(w, householdFullMsg)
			return
		case err != nil:
			internalError(w, err)
			return
		}
		s.joinSlots(ctx, id, u.ID)
		var by int64
		if m.InvitedBy != nil {
			by = *m.InvitedBy
		}
		s.audit(r, by, auditHouseholdAccept, householdDetail(id))
		s.tellOwners(ctx, id, u.ID, auditHouseholdAccept, userDisplayName(u)+" accepted the invitation to "+householdQuoted(h)+".")
		deviceDone(w, "You joined the household.")
	default:
		deviceRefused(w, "Unknown action.")
	}
}

func (s *Backend) internalHouseholdLeave(w http.ResponseWriter, r *http.Request, u models.User) {
	h, _, ok := s.memberHousehold(w, r, u)
	if !ok || !s.dropMember(w, r, u.ID, h.ID, u.ID) {
		return
	}
	s.audit(r, 0, auditHouseholdLeave, householdDetail(h.ID))
	s.tellOwners(r.Context(), h.ID, u.ID, auditHouseholdLeave, userDisplayName(u)+" left "+householdQuoted(h)+".")
	deviceDone(w, "You left the household.")
}

// ---- members ----

// householdActor is who changes the members: an owner, or an administrator on their own pages.
type householdActor struct {
	models.User
	admin bool
}

// called is how a notice names the actor.
func (a householdActor) called() string {
	if a.admin {
		return "An administrator"
	}
	return userDisplayName(a.User)
}

func (s *Backend) internalHouseholdMembers(w http.ResponseWriter, r *http.Request, u models.User) {
	if h, ok := s.ownerHousehold(w, r, u); ok {
		s.changeMembers(w, r, householdActor{User: u}, h)
	}
}

func (s *Backend) internalAdminHouseholdMembers(w http.ResponseWriter, r *http.Request, u models.User) {
	if h, ok := s.anyHousehold(w, r); ok {
		s.changeMembers(w, r, householdActor{User: u, admin: true}, h)
	}
}

func (s *Backend) changeMembers(w http.ResponseWriter, r *http.Request, by householdActor, h models.Household) {
	var in apiclient.HouseholdMembersForm
	if !internalDecode(w, r, &in) {
		return
	}
	n := 0
	for _, set := range []bool{in.Invite != "", in.Cancel != "", in.Add != "" && by.admin, in.Remove != 0, in.Owner != nil} {
		if set {
			n++
		}
	}
	switch {
	case n != 1 || (in.Add != "" && !by.admin):
		deviceRefused(w, "Choose one change.")
	case in.Invite != "":
		s.inviteMember(w, r, by.User, h, strings.TrimSpace(in.Invite))
	case in.Cancel != "":
		s.cancelInvite(w, r, h, strings.TrimSpace(in.Cancel))
	case in.Add != "":
		s.addMember(w, r, by.User, h, strings.TrimSpace(in.Add))
	case in.Remove != 0:
		s.removeMember(w, r, by, h, in.Remove, in.Current)
	default:
		s.setOwner(w, r, by, h, *in.Owner, in.Current)
	}
}

// userByLogin finds an account by username or e-mail address.
func (s *Backend) userByLogin(ctx context.Context, login string) (models.User, error) {
	if strings.Contains(login, "@") {
		return s.store.GetUserByEmail(ctx, login)
	}
	accounts, err := s.store.ListUsers(ctx) // never a profile
	if err != nil {
		return models.User{}, err
	}
	for _, x := range accounts {
		if strings.EqualFold(x.Username, login) {
			return x, nil
		}
	}
	return models.User{}, store.ErrNotFound
}

const (
	// inviteSent is the answer to every invitation that passed the limits, so that it says nothing
	// about whether the account exists.
	inviteSent = "If that user exists, they have been invited."
	// inviteWithdrawn is the same for every withdrawal.
	inviteWithdrawn = "If that user had an invitation waiting, it was withdrawn."
	enterLogin      = "Enter a username or an e-mail address."
)

func validLogin(login string) bool { return login != "" && len(login) <= maxInviteNameLength }

// consentText is what an invitation says the invited agrees to.
const consentText = ". It covers all its scales, now and later: owners see and can move readings taken on them, " +
	"and can add readings to your account by assigning a weigh-in or importing a YourOwnWeigh backup; " +
	"your name, height, age, sex and latest weight are sent to them; an owner who set up a scale could technically read that list."

func (s *Backend) inviteMember(w http.ResponseWriter, r *http.Request, u models.User, h models.Household, login string) {
	ctx := r.Context()
	if !validLogin(login) {
		deviceRefused(w, enterLogin)
		return
	}
	if !s.reserveInvite(w, r, u.ID, h.ID) {
		return
	}
	x, err := s.userByLogin(ctx, login)
	if err == nil {
		err = s.store.InviteHouseholdMember(ctx, u.ID, models.HouseholdMember{HouseholdID: h.ID, UserID: x.ID, State: models.HouseholdMemberPending, InvitedBy: &u.ID})
		if err == nil {
			s.auditAs(r, 0, x.ID, auditHouseholdInvited, householdDetail(h.ID))
			s.notifyHousehold(ctx, x.ID, h.ID, auditHouseholdInvite, invitationText(u, h))
		}
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrExists) && !errors.Is(err, store.ErrTooManyInvites) {
		internalError(w, err)
		return
	}
	deviceDone(w, inviteSent)
}

// invitationText names the inviter and the household, both clipped so that the consent is whole.
func invitationText(u models.User, h models.Household) string {
	return clipName(userDisplayName(u), maxNoticeInviter) + " invited you to the household " + clipName(strconv.Quote(h.Name), maxNoticeHousehold) + consentText
}

// reserveInvite counts an invitation against the daily limit of the person, across all households,
// and the limit of the household. Every attempt counts, whether the account exists or not, so that
// neither answer says anything about that.
func (s *Backend) reserveInvite(w http.ResponseWriter, r *http.Request, userID, householdID int64) bool {
	detail := householdDetail(householdID)
	allowed, err := s.auditCapped(r, userID, 0, auditHouseholdInvite, detail, store.AuditCap{Max: maxInvitesPerDay, Also: []store.AuditCap{
		{Since: time.Now().Add(-pendingInviteLife), Max: maxPendingInvites, SameDetail: true, AnyActor: true},
	}})
	if err == nil && allowed {
		return true
	}
	// Which limit it was: the person's own has room if a record passes that one alone.
	var own bool
	var event models.AuditEvent
	if err == nil {
		event = models.AuditEvent{ActorID: &userID, Action: auditHouseholdInvite, Detail: detail, IP: clientIP(r)}
		own, err = s.store.AddAuditEventCapped(r.Context(), &event, store.AuditCap{Since: time.Now().Add(-deviceDay), Max: maxInvitesPerDay})
	}
	switch {
	case err != nil:
		internalError(w, err)
	case own:
		s.unreserve(r.Context(), event.ID)
		deviceRefused(w, tooManyWaitingMsg)
	default:
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, "You can send at most "+strconv.Itoa(maxInvitesPerDay)+" invitations a day.")
	}
	return false
}

func (s *Backend) cancelInvite(w http.ResponseWriter, r *http.Request, h models.Household, login string) {
	ctx := r.Context()
	if !validLogin(login) {
		deviceRefused(w, enterLogin)
		return
	}
	x, err := s.userByLogin(ctx, login)
	if err == nil {
		if err = s.store.CancelHouseholdInvite(ctx, h.ID, x.ID); err == nil {
			// As for the invitation: the record names the invited, not the owner, who must not learn
			// from their own log that the account exists.
			s.auditAs(r, 0, x.ID, auditHouseholdCancel, householdDetail(h.ID))
		}
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		internalError(w, err)
		return
	}
	deviceDone(w, inviteWithdrawn)
}

// addMember lets an administrator make someone an active member without an invitation.
func (s *Backend) addMember(w http.ResponseWriter, r *http.Request, admin models.User, h models.Household, login string) {
	ctx := r.Context()
	if !validLogin(login) {
		deviceRefused(w, enterLogin)
		return
	}
	x, err := s.userByLogin(ctx, login)
	if errors.Is(err, store.ErrNotFound) {
		deviceRefused(w, noSuchUserMsg)
		return
	}
	if err == nil {
		err = s.store.InviteHouseholdMember(ctx, admin.ID, models.HouseholdMember{HouseholdID: h.ID, UserID: x.ID, State: models.HouseholdMemberActive, InvitedBy: &admin.ID})
	}
	switch {
	case errors.Is(err, store.ErrExists):
		deviceRefused(w, "That user is a member already, or has an invitation waiting.")
		return
	case errors.Is(err, store.ErrHouseholdFull):
		deviceRefused(w, householdFullMsg)
		return
	case err != nil:
		internalError(w, err)
		return
	}
	s.joinSlots(ctx, h.ID, x.ID)
	s.audit(r, x.ID, auditHouseholdAdd, householdDetail(h.ID))
	s.notifyHousehold(ctx, x.ID, h.ID, auditHouseholdAdd, "An administrator added you to "+householdQuoted(h)+
		". Its owners can see and move the readings taken on its scales.")
	deviceDone(w, "The member was added.")
}

const noSuchUserMsg = "There is no user with that username or e-mail address."

// removeMember takes a member out. Removing an owner takes the role away, which needs step-up.
func (s *Backend) removeMember(w http.ResponseWriter, r *http.Request, by householdActor, h models.Household, userID int64, current string) {
	ctx := r.Context()
	m, err := s.store.GetHouseholdMember(ctx, h.ID, userID)
	// An owner withdraws an invitation by name; only an administrator sees it by id.
	if err == nil && m.State != models.HouseholdMemberActive && !by.admin {
		err = store.ErrNotFound
	}
	if err != nil {
		internalError(w, err)
		return
	}
	if m.Owner && !s.stepUp(w, r, by.User, current) {
		return
	}
	if !s.dropMember(w, r, by.ID, h.ID, userID) {
		return
	}
	s.audit(r, userID, auditHouseholdRemove, householdDetail(h.ID))
	if userID != by.ID {
		s.notifyHousehold(ctx, userID, h.ID, auditHouseholdRemove, by.called()+" removed you from "+householdQuoted(h)+".")
	}
	deviceDone(w, "The member was removed.")
}

// setOwner gives or takes the owner role of an active member, and tells them.
func (s *Backend) setOwner(w http.ResponseWriter, r *http.Request, by householdActor, h models.Household, f apiclient.HouseholdOwnerForm, current string) {
	ctx := r.Context()
	if _, err := s.activeMembership(ctx, h.ID, f.UserID); err != nil {
		internalError(w, err)
		return
	}
	if !s.stepUp(w, r, by.User, current) {
		return
	}
	switch err := s.store.SetHouseholdMemberOwner(ctx, by.ID, h.ID, f.UserID, f.Owner); {
	case errors.Is(err, store.ErrLastOwner):
		deviceRefused(w, householdLastOwnerMsg)
		return
	case err != nil:
		internalError(w, err)
		return
	}
	if !f.Owner {
		s.yowDropBridge(ctx, f.UserID)
	}
	s.audit(r, f.UserID, auditHouseholdOwner, householdDetail(h.ID)+" owner="+strconv.FormatBool(f.Owner))
	if f.UserID != by.ID {
		verb := "You are no longer an owner of "
		if f.Owner {
			verb = "You are now an owner of "
		}
		s.notifyHousehold(ctx, f.UserID, h.ID, auditHouseholdOwner, verb+householdQuoted(h)+".")
	}
	deviceDone(w, "The owners were saved.")
}

// ---- the scales of a household ----

// ownedScale loads the household of the path and one of its scales, for an owner.
func (s *Backend) ownedScale(w http.ResponseWriter, r *http.Request, u models.User) (models.SharedDevice, bool) {
	var d models.SharedDevice
	h, ok := s.ownerHousehold(w, r, u)
	if !ok {
		return d, false
	}
	id, ok := pathID(w, r, "device")
	if !ok {
		return d, false
	}
	d, err := s.store.GetSharedDevice(r.Context(), id)
	if err == nil && (d.HouseholdID != h.ID || s.yow == nil) {
		err = store.ErrNotFound
	}
	if err != nil {
		internalError(w, err)
		return d, false
	}
	return d, true
}

func (s *Backend) internalHouseholdScaleSave(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedScale(w, r, u)
	if !ok {
		return
	}
	var in apiclient.YOWScaleForm
	if !internalDecode(w, r, &in) {
		return
	}
	refused, err := s.yowSaveScale(r, d.ID, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused != "":
		deviceRefused(w, refused)
	default:
		deviceDone(w, "The scale was saved.")
	}
}

func (s *Backend) internalHouseholdScaleDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedScale(w, r, u)
	if !ok {
		return
	}
	var in apiclient.PasswordForm
	if !internalDecode(w, r, &in) || !s.stepUp(w, r, u, in.Current) {
		return
	}
	dev, err := s.removeScale(r.Context(), d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditYowDeleted, deviceDetail(d.ID))
	s.tellScaleRemoved(r.Context(), u.ID, userDisplayName(u), dev)
	deviceDone(w, "The scale was removed. The readings it uploaded stay with their owners.")
}

func (s *Backend) internalHouseholdCapture(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedScale(w, r, u)
	if !ok {
		return
	}
	s.yowOwnerCapture(w, r, u, d)
}

// ---- the administrator ----

func (s *Backend) internalAdminHouseholds(w http.ResponseWriter, r *http.Request, _ models.User) {
	ctx := r.Context()
	all, err := s.store.ListHouseholds(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	names, err := s.userNames(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	page := apiclient.AdminHouseholdsPage{Creation: s.householdCreation(), Households: []apiclient.AdminHousehold{}}
	for _, h := range all {
		members, err := s.store.ListHouseholdMembers(ctx, h.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		x := apiclient.AdminHousehold{ID: h.ID, Name: h.Name, Members: []apiclient.AdminHouseholdPerson{}, NoOwner: true}
		for _, m := range members {
			x.NoOwner = x.NoOwner && !(m.Owner && m.State == models.HouseholdMemberActive)
			n := names[m.UserID]
			p := apiclient.AdminHouseholdPerson{UserID: m.UserID, Username: n.Username, Name: userDisplayName(n), Owner: m.Owner, State: m.State, Profile: n.IsProfile()}
			if p.Profile {
				p.Username = "" // it has none that means anything
			}
			x.Members = append(x.Members, p)
		}
		if x.Scales, err = s.householdScales(ctx, h.ID, true); err != nil {
			internalError(w, err)
			return
		}
		page.Households = append(page.Households, x)
	}
	internalJSON(w, http.StatusOK, page)
}

func (s *Backend) internalAdminHouseholdCreate(w http.ResponseWriter, r *http.Request, admin models.User) {
	in, ok := householdName(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	owner := admin
	if login := strings.TrimSpace(in.FirstOwner); login != "" {
		x, err := s.userByLogin(ctx, login)
		if errors.Is(err, store.ErrNotFound) {
			deviceRefused(w, noSuchUserMsg)
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
		owner = x
	}
	h, err := s.store.CreateHousehold(ctx, models.Household{Name: in.Name, CreatedBy: admin.ID}, owner.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditHouseholdCreate, householdDetail(h.ID))
	if owner.ID != admin.ID {
		s.audit(r, owner.ID, auditHouseholdAdd, householdDetail(h.ID))
		s.notifyHousehold(ctx, owner.ID, h.ID, auditHouseholdAdd, "An administrator made "+householdQuoted(h)+" with you as its owner.")
	}
	internalJSON(w, http.StatusOK, apiclient.HouseholdResult{ID: h.ID, Message: "The household was created."})
}

func (s *Backend) internalAdminHouseholdRename(w http.ResponseWriter, r *http.Request, _ models.User) {
	if h, ok := s.anyHousehold(w, r); ok {
		s.renameHousehold(w, r, h)
	}
}

func (s *Backend) internalAdminHouseholdDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	if h, ok := s.anyHousehold(w, r); ok {
		s.deleteHousehold(w, r, u, "An administrator", h)
	}
}

func (s *Backend) internalAdminHouseholdSettings(w http.ResponseWriter, r *http.Request, _ models.User) {
	var in apiclient.HouseholdSettingsForm
	if !internalDecode(w, r, &in) {
		return
	}
	if in.Creation != apiclient.HouseholdsByAdmins && in.Creation != apiclient.HouseholdsByUsers {
		adminMsg(w, "Choose who may create a household.")
		return
	}
	ctx := r.Context()
	if err := s.store.PutSetting(ctx, settingHouseholdCreation, in.Creation); err != nil {
		internalError(w, err)
		return
	}
	if err := s.reloadSettings(ctx); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditSettingChanged, "household_creation="+in.Creation)
	adminMsg(w, "The household settings were saved.")
}
