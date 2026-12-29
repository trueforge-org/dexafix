package mainbackend

import (
	"bytes"
	"net/http"
	"strconv"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The routes of the Sleep mat pages: the person's nights and night detail, the owner's mats,
// sleepers and unassigned nights, and the administrator's Sleep devices page. Every route is
// authorised here again; the frontend only shows what these routes answer.

func (s *Backend) internalSleepRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}/sleep"
	mux.HandleFunc("GET "+p, s.internalUser(s.internalSleepOverview))
	mux.HandleFunc("GET "+p+"/nights/{at}", s.internalUser(s.internalSleepNight))
	mux.HandleFunc("GET "+p+"/clips", s.internalUser(s.internalSleepClips))
	mux.HandleFunc("GET "+p+"/clips/{item}", s.internalUser(s.internalSleepClipAudio))

	h := apiclient.Prefix + "/users/{id}/households/{hid}/sleep"
	mux.HandleFunc("GET "+h, s.internalUser(s.internalHouseholdSleep))
	mux.HandleFunc("POST "+h+"/{device}", s.internalUser(s.internalHouseholdSleepSave))
	mux.HandleFunc("POST "+h+"/{device}/settings", s.internalUser(s.internalHouseholdSleepSettings))
	mux.HandleFunc("DELETE "+h+"/{device}", s.internalUser(s.internalHouseholdSleepDelete))
	mux.HandleFunc("POST "+h+"/{device}/sleeper", s.internalUser(s.internalHouseholdSleepSleeper))
	mux.HandleFunc("POST "+h+"/{device}/unassigned/claim", s.internalUser(s.internalHouseholdSleepClaim))
	mux.HandleFunc("POST "+h+"/{device}/unassigned/delete", s.internalUser(s.internalHouseholdSleepDeleteUnassigned))
	mux.HandleFunc("POST "+h+"/{device}/maintenance", s.internalUser(s.internalHouseholdSleepMaintenance))
	s.internalSleepCalibrationRoutes(mux)

	a := apiclient.Prefix + "/admin/sleep"
	mux.HandleFunc("POST "+a+"/{id}/maintenance", s.internalAdmin(s.internalAdminSleepMaintenance))
	mux.HandleFunc("GET "+a, s.internalAdmin(s.internalAdminSleep))
	mux.HandleFunc("POST "+a+"/{id}", s.internalAdmin(s.internalAdminSleepSave))
	mux.HandleFunc("POST "+a+"/{id}/settings", s.internalAdmin(s.internalAdminSleepSettings))
	mux.HandleFunc("DELETE "+a+"/{id}", s.internalAdmin(s.internalAdminSleepDelete))
	mux.HandleFunc("POST "+a+"/{id}/sleeper", s.internalAdmin(s.internalAdminSleepSleeper))
	mux.HandleFunc("POST "+a+"/{id}/unassigned/claim", s.internalAdmin(s.internalAdminSleepClaim))
	mux.HandleFunc("POST "+a+"/{id}/unassigned/delete", s.internalAdmin(s.internalAdminSleepDeleteUnassigned))
}

// ---- the person's nights ----

func (s *Backend) internalSleepOverview(w http.ResponseWriter, r *http.Request, u models.User) {
	days := 30
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			n = 0
		}
		days = n
	}
	ov, err := s.sleepOverview(r.Context(), u, days)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, ov)
}

func (s *Backend) internalSleepNight(w http.ResponseWriter, r *http.Request, u models.User) {
	at, err := strconv.ParseInt(r.PathValue("at"), 10, 64)
	if err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "The night time is not valid.")
		return
	}
	d, err := s.sleepNight(r.Context(), u, at, r.URL.Query().Get("mat"))
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, d)
}

// internalSleepClips lists the signed-in person's own snoring clips in a window, without audio.
func (s *Backend) internalSleepClips(w http.ResponseWriter, r *http.Request, u models.User) {
	from, to, err := sleepQueryRange(r)
	if err != nil {
		internalError(w, err)
		return
	}
	clips, err := s.body.SleepClips(r.Context(), u, from, to)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, struct {
		Items []models.SleepClip `json:"items"`
	}{Items: orEmpty(clips)})
}

// internalSleepClipAudio serves the playback WAV of one of the signed-in person's clips. Another
// person's clip is not found. Range requests are answered by http.ServeContent (206 and 416).
func (s *Backend) internalSleepClipAudio(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathID(w, r, "item")
	if !ok {
		return
	}
	audio, err := s.body.SleepClipData(r.Context(), u, id)
	if err != nil {
		internalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(audio))
}

// ---- owners and administrators ----

func sleepQueryRange(r *http.Request) (time.Time, time.Time, error) {
	q := r.URL.Query()
	fs, ts := q.Get("from"), q.Get("to")
	if fs == "" && ts == "" {
		from, to := sleepDefaultWindow()
		return from, to, nil
	}
	if fs == "" || ts == "" {
		return time.Time{}, time.Time{}, sleepInvalid{"Both the start and the end of the range are required."}
	}
	from, err := time.Parse(time.RFC3339Nano, fs)
	if err != nil {
		return time.Time{}, time.Time{}, sleepInvalid{"The start of the range is not a valid time."}
	}
	to, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Time{}, time.Time{}, sleepInvalid{"The end of the range is not a valid time."}
	}
	if err := validSleepRange(from, to); err != nil {
		return time.Time{}, time.Time{}, err
	}
	return from, to, nil
}

// ownedSleepDevice checks the household owner and loads the Sleep mat of the path in it.
func (s *Backend) ownedSleepDevice(w http.ResponseWriter, r *http.Request, u models.User) (models.SharedDevice, bool) {
	h, ok := s.ownerHousehold(w, r, u)
	if !ok {
		return models.SharedDevice{}, false
	}
	id, ok := pathID(w, r, "device")
	if !ok {
		return models.SharedDevice{}, false
	}
	d, err := s.sleepMat(r.Context(), id)
	if err == nil && d.HouseholdID != h.ID {
		err = store.ErrNotFound
	}
	if err != nil {
		internalError(w, err)
		return d, false
	}
	return d, true
}

// adminSleepDevice loads the Sleep mat of the path named by id.
func (s *Backend) adminSleepDevice(w http.ResponseWriter, r *http.Request) (models.SharedDevice, bool) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return models.SharedDevice{}, false
	}
	d, err := s.sleepMat(r.Context(), id)
	if err != nil {
		internalError(w, err)
		return d, false
	}
	return d, true
}

func (s *Backend) internalHouseholdSleep(w http.ResponseWriter, r *http.Request, u models.User) {
	h, ok := s.ownerHousehold(w, r, u)
	if !ok {
		return
	}
	from, to, err := sleepQueryRange(r)
	if err != nil {
		internalError(w, err)
		return
	}
	page, err := s.sleepDevicesPage(r.Context(), h.ID, from, to)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, page)
}

func (s *Backend) internalHouseholdSleepSave(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedSleepDevice(w, r, u)
	if !ok {
		return
	}
	var in apiclient.SleepDeviceForm
	if !internalDecode(w, r, &in) {
		return
	}
	msg, refused, err := s.sleepSaveDevice(r.Context(), d, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		deviceRefused(w, msg)
	default:
		s.audit(r, 0, auditSleepDevice, sleepDeviceDetail(d.ID)+" enabled="+strconv.FormatBool(in.Enabled))
		deviceDone(w, msg)
	}
}

func (s *Backend) internalHouseholdSleepSettings(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedSleepDevice(w, r, u)
	if !ok {
		return
	}
	var in apiclient.SleepIndSettings
	if !internalDecode(w, r, &in) {
		return
	}
	msg, err := s.sleepSaveSettings(r.Context(), d, in)
	if err != nil {
		internalError(w, err)
		return
	}
	if msg != "" {
		deviceRefused(w, msg)
		return
	}
	s.audit(r, 0, auditSleepDevice, sleepDeviceDetail(d.ID)+" settings changed")
	deviceDone(w, "The Sleep mat settings were saved for its next check-in.")
}

func (s *Backend) internalHouseholdSleepDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedSleepDevice(w, r, u)
	if !ok || !s.recentCode(w, r, u) {
		return
	}
	if err := s.removeSleepMat(r.Context(), d); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditSleepDeleted, sleepDeviceDetail(d.ID))
	deviceDone(w, "The Sleep mat was removed. Uploaded nights stay with their owners.")
}

func (s *Backend) internalHouseholdSleepSleeper(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedSleepDevice(w, r, u)
	if !ok {
		return
	}
	var in apiclient.SleepSleeperForm
	if !internalDecode(w, r, &in) {
		return
	}
	if !s.recentCode(w, r, u) {
		return
	}
	msg, refused, err := s.sleepSleeperSet(r.Context(), d, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		deviceRefused(w, msg)
	default:
		s.audit(r, in.UserID, auditSleepSleeper, sleepDeviceDetail(d.ID)+" sleeper="+strconv.FormatInt(in.UserID, 10))
		deviceDone(w, msg)
	}
}

func (s *Backend) internalHouseholdSleepClaim(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedSleepDevice(w, r, u)
	if !ok {
		return
	}
	var in apiclient.SleepUnassignedForm
	if !internalDecode(w, r, &in) {
		return
	}
	if !s.recentCode(w, r, u) {
		return
	}
	msg, refused, err := s.sleepClaim(r.Context(), d, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		deviceRefused(w, msg)
	default:
		s.audit(r, in.ToUserID, auditSleepAssign, sleepDeviceDetail(d.ID))
		deviceDone(w, msg)
	}
}

func (s *Backend) internalHouseholdSleepDeleteUnassigned(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedSleepDevice(w, r, u)
	if !ok {
		return
	}
	var in apiclient.SleepUnassignedForm
	if !internalDecode(w, r, &in) {
		return
	}
	if !s.recentCode(w, r, u) {
		return
	}
	msg, refused, err := s.sleepDeleteUnassigned(r.Context(), d, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		deviceRefused(w, msg)
	default:
		s.audit(r, 0, auditSleepReject, sleepDeviceDetail(d.ID))
		deviceDone(w, msg)
	}
}

func (s *Backend) internalAdminSleep(w http.ResponseWriter, r *http.Request, _ models.User) {
	if s.yow == nil || s.yow.mats == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	from, to := sleepDefaultWindow()
	page, err := s.sleepDevicesPage(r.Context(), 0, from, to)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, page)
}

func (s *Backend) internalAdminSleepSave(w http.ResponseWriter, r *http.Request, _ models.User) {
	d, ok := s.adminSleepDevice(w, r)
	if !ok {
		return
	}
	var in apiclient.SleepDeviceForm
	if !internalDecode(w, r, &in) {
		return
	}
	msg, refused, err := s.sleepSaveDevice(r.Context(), d, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		adminMsg(w, msg)
	default:
		s.audit(r, 0, auditSleepDevice, sleepDeviceDetail(d.ID)+" enabled="+strconv.FormatBool(in.Enabled))
		adminMsg(w, msg)
	}
}

func (s *Backend) internalAdminSleepDelete(w http.ResponseWriter, r *http.Request, _ models.User) {
	d, ok := s.adminSleepDevice(w, r)
	if !ok {
		return
	}
	if err := s.removeSleepMat(r.Context(), d); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditSleepDeleted, sleepDeviceDetail(d.ID))
	adminMsg(w, "The Sleep mat was removed. Uploaded nights stay with their owners.")
}

func (s *Backend) internalAdminSleepSleeper(w http.ResponseWriter, r *http.Request, _ models.User) {
	d, ok := s.adminSleepDevice(w, r)
	if !ok {
		return
	}
	var in apiclient.SleepSleeperForm
	if !internalDecode(w, r, &in) {
		return
	}
	msg, refused, err := s.sleepSleeperSet(r.Context(), d, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		adminMsg(w, msg)
	default:
		s.audit(r, in.UserID, auditSleepSleeper, sleepDeviceDetail(d.ID)+" sleeper="+strconv.FormatInt(in.UserID, 10))
		adminMsg(w, msg)
	}
}

func (s *Backend) internalAdminSleepClaim(w http.ResponseWriter, r *http.Request, _ models.User) {
	d, ok := s.adminSleepDevice(w, r)
	if !ok {
		return
	}
	var in apiclient.SleepUnassignedForm
	if !internalDecode(w, r, &in) {
		return
	}
	msg, refused, err := s.sleepClaim(r.Context(), d, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		adminMsg(w, msg)
	default:
		s.audit(r, in.ToUserID, auditSleepAssign, sleepDeviceDetail(d.ID))
		adminMsg(w, msg)
	}
}

func (s *Backend) internalAdminSleepDeleteUnassigned(w http.ResponseWriter, r *http.Request, _ models.User) {
	d, ok := s.adminSleepDevice(w, r)
	if !ok {
		return
	}
	var in apiclient.SleepUnassignedForm
	if !internalDecode(w, r, &in) {
		return
	}
	msg, refused, err := s.sleepDeleteUnassigned(r.Context(), d, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		adminMsg(w, msg)
	default:
		s.audit(r, 0, auditSleepReject, sleepDeviceDetail(d.ID))
		adminMsg(w, msg)
	}
}
