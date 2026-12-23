package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Guest and child profiles (design section 24.13): people of one household who cannot sign in. The
// household's owners, and nobody else (not an administrator either), make, change and remove them and
// see and remove their readings.

const (
	auditProfileCreate        = "household.profile_create"
	auditProfileUpdate        = "household.profile_update"
	auditProfileDelete        = "household.profile_delete"
	auditProfileReadingDelete = "household.profile_reading_delete"

	profileNameMsg   = "The name is required, with at most 64 characters and no control characters."
	profileHeightMsg = "Height must be between 50 and 280 cm."
)

// profileReadingsPageSize is how many readings the page of a profile shows at once.
const profileReadingsPageSize = 50

func init() {
	auditLabels[auditProfileCreate] = "Profile added to a household"
	auditLabels[auditProfileUpdate] = "Profile of a household changed"
	auditLabels[auditProfileDelete] = "Profile and its readings removed"
	auditLabels[auditProfileReadingDelete] = "Reading of a profile deleted"
}

func (s *Backend) internalProfileRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}/households/{hid}/profiles"
	mux.HandleFunc("POST "+p, s.internalUser(s.internalProfileCreate))
	mux.HandleFunc("GET "+p+"/{pid}", s.internalUser(s.internalProfile))
	mux.HandleFunc("POST "+p+"/{pid}", s.internalUser(s.internalProfileUpdate))
	mux.HandleFunc("DELETE "+p+"/{pid}", s.internalUser(s.internalProfileDelete))
	mux.HandleFunc("DELETE "+p+"/{pid}/readings/{rid}", s.internalUser(s.internalProfileReadingDelete))
}

// everyone is the accounts and the profiles. Only naming people and finding what belongs to nobody
// use it; a list of accounts is ListUsers.
func (s *Backend) everyone(ctx context.Context) ([]models.User, error) {
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	profiles, err := s.store.ListProfiles(ctx, 0)
	if err != nil {
		return nil, err
	}
	return append(users, profiles...), nil
}

// forgetGoneProfiles deletes the readings and slots of those of the profiles that no longer exist,
// after a removal that may have taken their household with it. A failure to read the store leaves the
// data to the maintenance sweep.
func (s *Backend) forgetGoneProfiles(ctx context.Context, profiles []models.User) {
	ctx = context.WithoutCancel(ctx)
	for _, p := range profiles {
		if _, err := s.store.GetUser(ctx, p.ID); errors.Is(err, store.ErrNotFound) {
			s.forgetProfile(ctx, p.ID)
		}
	}
}

// forgetProfile removes what a deleted profile leaves outside the store: its readings and
// measurements in the body service, and its places on scales.
func (s *Backend) forgetProfile(ctx context.Context, id int64) {
	s.deleteBodyData(ctx, id)
	s.yowRemoveUser(ctx, id)
}

// ownedProfile loads the profile {pid} of the household of the path for one of its owners.
func (s *Backend) ownedProfile(w http.ResponseWriter, r *http.Request, u models.User) (models.Household, models.User, bool) {
	var p models.User
	h, ok := s.ownerHousehold(w, r, u)
	if !ok {
		return h, p, false
	}
	id, ok := pathID(w, r, "pid")
	if !ok {
		return h, p, false
	}
	p, err := s.store.GetUser(r.Context(), id)
	if err == nil && p.ProfileHousehold != h.ID {
		err = store.ErrNotFound
	}
	if err != nil {
		internalError(w, err)
		return h, p, false
	}
	return h, p, true
}

// profileForm reads and checks what was entered about a profile, by the rules of an account's own
// height, birth date and sex, except that a profile may be as young as minProfileAge.
func profileForm(w http.ResponseWriter, r *http.Request) (store.Profile, bool) {
	var p store.Profile
	var in apiclient.HouseholdProfileForm
	if !internalDecode(w, r, &in) {
		return p, false
	}
	refuse := func(msg string) (store.Profile, bool) {
		deviceRefused(w, msg)
		return p, false
	}
	name, ok := models.CleanPersonName(in.Name)
	if !ok || name == "" {
		return refuse(profileNameMsg)
	}
	p.Name, p.Sex = name, in.Sex
	if raw := strings.TrimSpace(in.HeightCm); raw != "" {
		v, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", "."), 64)
		if err != nil || !(v >= minHeightCm && v <= maxHeightCm) { // written so that NaN fails too
			return refuse(profileHeightMsg)
		}
		p.HeightCm = &v
	}
	if p.BirthDate, ok = parseBirthDate(in.BirthDate, minProfileAge, time.Now().UTC()); !ok {
		return refuse(birthDateInvalid)
	}
	if !models.ValidSex(p.Sex) {
		return refuse(sexInvalid)
	}
	return p, true
}

// profileRefused answers a change the store refused: an owner who was demoted a moment ago, or a
// full household.
func profileRefused(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotOwner):
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, householdNotOwnerMsg)
	case errors.Is(err, store.ErrHouseholdFull):
		deviceRefused(w, householdFullMsg)
	default:
		internalError(w, err)
	}
}

func (s *Backend) internalProfileCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	h, ok := s.ownerHousehold(w, r, u)
	if !ok {
		return
	}
	p, ok := profileForm(w, r)
	if !ok {
		return
	}
	p.HouseholdID, p.Timezone = h.ID, u.Location().String()
	ctx := r.Context()
	made, err := s.store.CreateProfile(ctx, u.ID, p)
	if err != nil {
		profileRefused(w, err)
		return
	}
	s.joinSlots(ctx, h.ID, made.ID)
	s.audit(r, made.ID, auditProfileCreate, householdDetail(h.ID))
	deviceDone(w, "The profile was added.")
}

func (s *Backend) internalProfile(w http.ResponseWriter, r *http.Request, u models.User) {
	h, p, ok := s.ownedProfile(w, r, u)
	if !ok {
		return
	}
	before := r.URL.Query().Get("before")
	if _, err := store.ParseCursor(before); before != "" && err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid page")
		return
	}
	view := apiclient.HouseholdProfileView{HouseholdID: h.ID, Household: h.Name, UserID: p.ID, Name: p.FirstName, HeightCm: p.HeightCm, Sex: p.Sex,
		Readings: []apiclient.HouseholdProfileReading{}}
	if p.BirthDate != nil {
		view.BirthDate = p.BirthDate.UTC().Format("2006-01-02")
	}
	readings, next, err := s.body.Readings(r.Context(), p, bodyapi.Page{Before: before, Limit: profileReadingsPageSize})
	if err != nil {
		internalError(w, err)
		return
	}
	for _, x := range readings {
		view.Readings = append(view.Readings, apiclient.HouseholdProfileReading{ID: x.ID, MeasuredAt: x.MeasuredAt, WeightKg: x.WeightKg, FatRatioPct: x.FatRatioPct})
	}
	view.Next = next
	internalJSON(w, http.StatusOK, view)
}

func (s *Backend) internalProfileUpdate(w http.ResponseWriter, r *http.Request, u models.User) {
	h, p, ok := s.ownedProfile(w, r, u)
	if !ok {
		return
	}
	in, ok := profileForm(w, r)
	if !ok {
		return
	}
	in.HouseholdID = h.ID
	ctx := r.Context()
	if err := s.store.UpdateProfile(ctx, u.ID, p.ID, in); err != nil {
		profileRefused(w, err)
		return
	}
	s.audit(r, p.ID, auditProfileUpdate, householdDetail(h.ID))
	// What the scales are told about the person may have changed.
	s.devices.ReadingsChanged(context.WithoutCancel(ctx), p.ID)
	deviceDone(w, "The profile was saved.")
}

// internalProfileDelete removes a profile and everything measured of it: a step-up, since that
// cannot be brought back.
func (s *Backend) internalProfileDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	h, p, ok := s.ownedProfile(w, r, u)
	if !ok {
		return
	}
	var in apiclient.PasswordForm
	if !internalDecode(w, r, &in) || !s.stepUp(w, r, u, in.Current) {
		return
	}
	ctx := r.Context()
	if err := s.store.DeleteProfile(ctx, u.ID, h.ID, p.ID); err != nil {
		profileRefused(w, err)
		return
	}
	s.audit(r, 0, auditProfileDelete, householdDetail(h.ID)+" profile="+strconv.FormatInt(p.ID, 10))
	s.forgetProfile(context.WithoutCancel(ctx), p.ID)
	deviceDone(w, "The profile and its readings were removed.")
}

func (s *Backend) internalProfileReadingDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	h, p, ok := s.ownedProfile(w, r, u)
	if !ok {
		return
	}
	rid, ok := pathID(w, r, "rid")
	if !ok {
		return
	}
	ctx := r.Context()
	if err := s.body.DeleteReading(ctx, p, rid); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, p.ID, auditProfileReadingDelete, householdDetail(h.ID))
	s.devices.ReadingsChanged(context.WithoutCancel(ctx), p.ID)
	deviceDone(w, "The reading was deleted.")
}
