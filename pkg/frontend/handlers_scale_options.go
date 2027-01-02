package frontend

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

type screenPickerView struct {
	Name, Form string
	Choice     *apiclient.ScreenChoiceView
}

func screenPickerOf(name, form string, choice *apiclient.ScreenChoiceView) screenPickerView {
	return screenPickerView{name, form, choice}
}

type scaleSetupSettingsView struct {
	Action      string
	HouseholdID int64
	Settings    *apiclient.ScaleSetupSettings
}

func scaleSetupOf(action string, settings *apiclient.ScaleSetupSettings, householdID int64) scaleSetupSettingsView {
	return scaleSetupSettingsView{action, householdID, settings}
}

func parseScaleSetup(r *http.Request) (apiclient.ScaleSetupForm, bool) {
	if r.PostFormValue("reset") == "1" {
		return apiclient.ScaleSetupForm{Reset: true}, true
	}
	imt, errIMT := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("imt")), 10, 64)
	f, errF := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("f")), 10, 64)
	g, errG := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("g")), 10, 64)
	return apiclient.ScaleSetupForm{Values: &apiclient.ScaleSetupInput{IMT: &imt, F: &f, G: &g}}, errIMT == nil && errF == nil && errG == nil
}

const setupWholeNumbers = "Enter a whole number for each setup setting."

func (s *Frontend) adminScaleSetupSettings(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	f, ok := parseScaleSetup(r)
	if !ok {
		s.scalesDone(w, r, adminScalePath(id), setupWholeNumbers, nil)
		return
	}
	res, err := s.api.AdminYOWSetup(r.Context(), id, f)
	s.scalesDone(w, r, adminScalePath(id), res.Message, err)
}

func (s *Frontend) ownerScaleSetup(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathNumber(w, r, "scale")
	if !ok {
		return
	}
	hid, err := strconv.ParseInt(r.PostFormValue("household"), 10, 64)
	if err != nil || hid <= 0 {
		http.NotFound(w, r)
		return
	}
	to := ownerScalePath(u.ID, id)
	f, ok := parseScaleSetup(r)
	if !ok {
		s.devicesDone(w, r, to, apiclient.DeviceResult{Message: setupWholeNumbers}, nil)
		return
	}
	res, err := s.api.DeviceSetup(r.Context(), u.ID, hid, id, f)
	s.devicesDone(w, r, to, res, err)
}
