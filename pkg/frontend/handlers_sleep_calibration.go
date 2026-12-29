package frontend

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The Sleep mat calibration pages: the owner's page of a household's mat and the administrator's
// page of any mat. The backend authorises every call and decides the session state; the frontend
// parses the forms and renders the progress and failures.

type sleepCalibrationView struct {
	apiclient.SleepCalibrationState
	Back       string
	ActionPath string
	Active     bool
}

func (s *Frontend) sleepCalibrationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/households/{hid}/sleep/{device}/calibration", s.user(s.sleepCalibrationPage))
	mux.HandleFunc("POST /u/{id}/households/{hid}/sleep/{device}/calibration", s.user(s.sleepCalibrationAction))
	mux.HandleFunc("GET /admin/sleep/{id}/calibration", s.admin(s.adminSleepCalibrationPage))
	mux.HandleFunc("POST /admin/sleep/{id}/calibration", s.admin(s.adminSleepCalibrationAction))
}

func sleepCalibrationActive(session *apiclient.SleepCalibrationSession) bool {
	if session == nil {
		return false
	}
	switch session.State {
	case apiclient.SleepCalibrationEmpty, apiclient.SleepCalibrationOccupied, apiclient.SleepCalibrationApplying:
		return true
	}
	return false
}

func sleepCalibrationHouseholdPagePath(userID, householdID, deviceID int64) string {
	return householdSleepBase(userID, householdID) + "/" + strconv.FormatInt(deviceID, 10) + "/calibration"
}

func sleepCalibrationAdminPagePath(deviceID int64) string {
	return "/admin/sleep/" + strconv.FormatInt(deviceID, 10) + "/calibration"
}

func calibrationView(state apiclient.SleepCalibrationState, back, actionPath string) *sleepCalibrationView {
	return &sleepCalibrationView{
		SleepCalibrationState: state, Back: back, ActionPath: actionPath,
		Active: sleepCalibrationActive(state.Session),
	}
}

func validCalibrationAction(action string) bool {
	switch action {
	case apiclient.SleepCalibrationStart, apiclient.SleepCalibrationStop,
		apiclient.SleepCalibrationNext, apiclient.SleepCalibrationApply:
		return true
	}
	return false
}

func (s *Frontend) sleepCalibrationPage(w http.ResponseWriter, r *http.Request, u models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	device, ok := pathNumber(w, r, "device")
	if !ok {
		return
	}
	state, err := s.api.HouseholdSleepCalibration(r.Context(), u.ID, hid, device)
	if err != nil {
		s.fail(w, err)
		return
	}
	back := householdPath(u.ID, hid) + fmt.Sprintf("#sleep-%d", device)
	v := calibrationView(state, back, sleepCalibrationHouseholdPagePath(u.ID, hid, device))
	s.render(w, "sleep_calibration.html", http.StatusOK, pageData{
		Title: "Sleep mat calibration", Tab: "households", Section: "", User: &u, Msg: flashParam(r),
		Timezone: u.Location().String(), SleepCalibration: v,
	})
}

func (s *Frontend) sleepCalibrationAction(w http.ResponseWriter, r *http.Request, u models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	device, ok := pathNumber(w, r, "device")
	if !ok {
		return
	}
	to := sleepCalibrationHouseholdPagePath(u.ID, hid, device)
	action := strings.TrimSpace(r.PostFormValue("action"))
	if !validCalibrationAction(action) {
		s.devicesDone(w, r, to, apiclient.DeviceResult{Message: "Unknown calibration action.", Refused: true}, nil)
		return
	}
	res, err := s.api.HouseholdSleepCalibrationAction(r.Context(), u.ID, hid, device, action)
	s.devicesDone(w, r, to, res, err)
}

func (s *Frontend) adminSleepCalibrationPage(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	state, err := s.api.AdminSleepCalibration(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	v := calibrationView(state, "/admin/sleep#sleep-"+strconv.FormatInt(id, 10), sleepCalibrationAdminPagePath(id))
	s.render(w, "sleep_calibration.html", http.StatusOK, pageData{
		Title: "Sleep mat calibration · DexaFix", Tab: "admin", Section: "sleep", User: &u, Msg: flashParam(r),
		Timezone: u.Location().String(), SleepCalibration: v,
	})
}

func (s *Frontend) adminSleepCalibrationAction(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	to := sleepCalibrationAdminPagePath(id)
	action := strings.TrimSpace(r.PostFormValue("action"))
	if !validCalibrationAction(action) {
		s.adminSaid(w, r, to, "Unknown calibration action.", nil)
		return
	}
	res, err := s.api.AdminSleepCalibrationAction(r.Context(), id, action)
	s.adminSaid(w, r, to, res.Message, err)
}
