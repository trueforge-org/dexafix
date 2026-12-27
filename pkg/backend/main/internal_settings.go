package mainbackend

import (
	"net/http"
	"strconv"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Internal endpoints for the estimates and settings pages and the HTML exports.

func (s *Backend) internalSettingsRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}"
	mux.HandleFunc("GET "+p+"/pages/estimates", s.internalUser(s.internalEstimatesPage))
	mux.HandleFunc("POST "+p+"/estimates/columns", s.internalUser(s.internalColumnsSave))
	mux.HandleFunc("POST "+p+"/estimates/charts", s.internalUser(s.internalChartsSave))
	mux.HandleFunc("POST "+p+"/estimates/uncertainty", s.internalUser(s.internalUncertaintySave))
	mux.HandleFunc("POST "+p+"/units", s.internalUser(s.internalUnitsSave))
	mux.HandleFunc("GET "+p+"/pages/settings", s.internalUser(s.internalSettingsPage))
	mux.HandleFunc("POST "+p+"/settings", s.internalUser(s.internalSettingsSave))
	mux.HandleFunc("GET "+p+"/export/profile", s.internalUser(s.internalExportProfile))
	mux.HandleFunc("GET "+p+"/export/data", s.internalUser(s.internalExportData))
}

// maxEstimatesPageDays bounds ?days= on the estimates page; the body service has the same bound.
const maxEstimatesPageDays = 100000

func (s *Backend) internalEstimatesPage(w http.ResponseWriter, r *http.Request, u models.User) {
	days := 0
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxEstimatesPageDays {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "days must be a whole number of days of at least 1")
			return
		}
		days = n
	}
	res, err := s.computeEstimatesWindow(r.Context(), u, days)
	if err != nil {
		internalError(w, err)
		return
	}
	res.Days, res.Calibrations = orEmpty(res.Days), orEmpty(res.Calibrations)
	internalJSON(w, http.StatusOK, apiclient.EstimatesPage{
		Result: res, Withings: s.withingsView(r, u), SLReady: s.strengthLevelReady(r, u),
	})
}

func (s *Backend) internalColumnsSave(w http.ResponseWriter, r *http.Request, u models.User) {
	var in struct {
		Hidden []string `json:"hidden"`
	}
	if !internalDecode(w, r, &in) {
		return
	}
	known := make(map[string]bool, len(estimate.Fields))
	for _, f := range estimate.Fields {
		known[f.Key] = true
	}
	var hidden []string
	for _, k := range in.Hidden {
		if known[k] {
			hidden = append(hidden, k)
		}
	}
	if err := s.store.UpdateUserHiddenColumns(r.Context(), u.ID, hidden); err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusNoContent, nil)
}

// internalChartsSave remembers which graphs the estimates chart shows. Unknown keys are dropped
// and the rest kept once each, in the order of estimate.Fields, up to estimate.MaxChartFields. An
// empty list means show none.
func (s *Backend) internalChartsSave(w http.ResponseWriter, r *http.Request, u models.User) {
	var in struct {
		Fields []string `json:"fields"`
	}
	if !internalDecode(w, r, &in) {
		return
	}
	asked := make(map[string]bool, len(in.Fields))
	for _, k := range in.Fields {
		asked[k] = true
	}
	fields := []string{}
	for _, f := range estimate.Fields {
		if asked[f.Key] && len(fields) < estimate.MaxChartFields {
			fields = append(fields, f.Key)
		}
	}
	if err := s.store.UpdateUserChartFields(r.Context(), u.ID, fields); err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusNoContent, nil)
}

// internalUncertaintySave remembers whether the user sees the band around the graphs of the
// estimates chart and the ± on its tiles.
func (s *Backend) internalUncertaintySave(w http.ResponseWriter, r *http.Request, u models.User) {
	var in struct {
		Chart bool `json:"chart"`
		Tiles bool `json:"tiles"`
	}
	if !internalDecode(w, r, &in) {
		return
	}
	if err := s.store.UpdateUserUncertaintyDisplay(r.Context(), u.ID, in.Chart, in.Tiles); err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusNoContent, nil)
}

// internalUnitsSave remembers the units the user reads and types weights and heights in.
func (s *Backend) internalUnitsSave(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.Units
	if !internalDecode(w, r, &in) {
		return
	}
	if !units.ValidWeight(in.Weight) || !units.ValidHeight(in.Height) {
		internalFail(w, http.StatusUnprocessableEntity, apiclient.CodeInvalid, "Choose units from the list.")
		return
	}
	if err := s.store.UpdateUserUnits(r.Context(), u.ID, in.Weight, in.Height); err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusNoContent, nil)
}

func (s *Backend) internalSettingsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	pg, err := s.settingsPageData(r, u)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, pg)
}

// settingsPageData collects what the settings page shows besides the user.
func (s *Backend) settingsPageData(r *http.Request, u models.User) (apiclient.SettingsPage, error) {
	sec, err := s.securityView(r, u, "")
	if err != nil {
		return apiclient.SettingsPage{}, err
	}
	if sec.Activity, err = s.activityFor(r.Context(), u); err != nil {
		return apiclient.SettingsPage{}, err
	}
	withings := s.withingsView(r, u)
	if withings != nil {
		withings.Msg = flashParam(r)
	}
	return apiclient.SettingsPage{
		Withings:      withings,
		StrengthLevel: s.strengthLevelView(r, u),
		Security:      sec,
	}, nil
}

func (s *Backend) internalSettingsSave(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.Settings
	if !internalDecode(w, r, &in) {
		return
	}
	if err := s.store.UpdateUserSettings(r.Context(), u.ID, store.UserSettings{
		AthleteDefault: in.AthleteDefault, MethodRanking: models.NormalizeRanking(in.MethodRanking),
		WeightSmoothingOff: in.WeightSmoothingOff, DexaCalibrationOff: in.DexaCalibrationOff,
	}); err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusNoContent, nil)
}

func (s *Backend) internalExportProfile(w http.ResponseWriter, r *http.Request, u models.User) {
	e, err := s.buildProfileExport(r, u)
	if err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditExportProfile, "")
	sendExport(w, "profile", u.ID, e)
}

func (s *Backend) internalExportData(w http.ResponseWriter, r *http.Request, u models.User) {
	e, err := s.buildDataExport(r.Context(), u)
	if err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditExportData, "")
	sendExport(w, "data", u.ID, e)
}
