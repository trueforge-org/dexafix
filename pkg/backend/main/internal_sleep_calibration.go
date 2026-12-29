package mainbackend

import (
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The Sleep mat calibration endpoints. A household owner manages the mat in their household; an
// administrator manages any mat. Both reach the same backend state, and a device outside the
// owner's household answers 404.

func (s *Backend) internalSleepCalibrationRoutes(mux *http.ServeMux) {
	h := apiclient.Prefix + "/users/{id}/households/{hid}/sleep/{device}/calibration"
	mux.HandleFunc("GET "+h, s.internalUser(s.internalHouseholdSleepCalibration))
	mux.HandleFunc("POST "+h, s.internalUser(s.internalHouseholdSleepCalibrationAction))
	a := apiclient.Prefix + "/admin/sleep/{id}/calibration"
	mux.HandleFunc("GET "+a, s.internalAdmin(s.internalAdminSleepCalibration))
	mux.HandleFunc("POST "+a, s.internalAdmin(s.internalAdminSleepCalibrationAction))
}

func (s *Backend) internalHouseholdSleepCalibration(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedSleepDevice(w, r, u)
	if !ok {
		return
	}
	state, err := s.sleepCalibrationState(r.Context(), d)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, state)
}

func (s *Backend) internalHouseholdSleepCalibrationAction(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedSleepDevice(w, r, u)
	if !ok {
		return
	}
	var in apiclient.SleepCalibrationAction
	if !internalDecode(w, r, &in) {
		return
	}
	msg, refused, err := s.sleepCalibrationAction(r.Context(), d, in.Action)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		deviceRefused(w, msg)
	default:
		s.audit(r, 0, auditSleepCalibration, sleepDeviceDetail(d.ID)+" action="+in.Action)
		deviceDone(w, msg)
	}
}

func (s *Backend) internalAdminSleepCalibration(w http.ResponseWriter, r *http.Request, _ models.User) {
	d, ok := s.adminSleepDevice(w, r)
	if !ok {
		return
	}
	state, err := s.sleepCalibrationState(r.Context(), d)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, state)
}

func (s *Backend) internalAdminSleepCalibrationAction(w http.ResponseWriter, r *http.Request, _ models.User) {
	d, ok := s.adminSleepDevice(w, r)
	if !ok {
		return
	}
	var in apiclient.SleepCalibrationAction
	if !internalDecode(w, r, &in) {
		return
	}
	msg, refused, err := s.sleepCalibrationAction(r.Context(), d, in.Action)
	switch {
	case err != nil:
		internalError(w, err)
	case refused:
		adminMsg(w, msg)
	default:
		s.audit(r, 0, auditSleepCalibration, sleepDeviceDetail(d.ID)+" action="+in.Action)
		adminMsg(w, msg)
	}
}
