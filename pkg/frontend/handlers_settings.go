package frontend

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

// rankRow is one method on the settings page with its 1-based rank.
type rankRow struct {
	Key   string
	Label string
	Rank  int
}

// The Settings pages (pageData.Section); the default page, Profile, is "".
const (
	sectionProfile  = ""
	sectionBody     = "body"
	sectionSecurity = "security"
	sectionShares   = "shares"
)

func (s *Frontend) settingsPage(w http.ResponseWriter, r *http.Request, u models.User, section, errMsg, saved string, status int) {
	pg, err := s.api.SettingsPage(r.Context(), u.ID, flashParam(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.renderSettingsPage(w, u, pg, section, errMsg, saved, status)
}

// securityPage is the Security page with a chance to add to what it shows, for values that are
// shown once (a new token, a QR code, recovery codes).
func (s *Frontend) securityPage(w http.ResponseWriter, r *http.Request, u models.User, errMsg, saved string, status int, extra func(*securityView)) {
	pg, err := s.api.SettingsPage(r.Context(), u.ID, flashParam(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	extra(pg.Security)
	s.renderSettingsPage(w, u, pg, sectionSecurity, errMsg, saved, status)
}

// renderSettingsPage shows a settings page from data the caller already has.
func (s *Frontend) renderSettingsPage(w http.ResponseWriter, u models.User, pg apiclient.SettingsPage, section, errMsg, saved string, status int) {
	rows := make([]rankRow, len(u.MethodRanking))
	for i, k := range u.MethodRanking {
		rows[i] = rankRow{Key: k, Label: methodLabel(k), Rank: i + 1}
	}
	s.render(w, "settings.html", status, pageData{
		Title: u.DisplayName() + " · settings", Tab: "settings", Section: section, User: &u, Error: errMsg,
		AthleteDefault: u.AthleteDefault, Ranking: rows, Saved: saved,
		Withings:      pg.Withings,
		StrengthLevel: pg.StrengthLevel,
		Security:      pg.Security,
	})
}

// unitsSave stores the units the user reads and types in. The preset buttons set both at once.
func (s *Frontend) unitsSave(w http.ResponseWriter, r *http.Request, u models.User) {
	in := apiclient.Units{Weight: r.PostFormValue("weight_unit"), Height: r.PostFormValue("height_unit")}
	switch r.PostFormValue("preset") {
	case "metric":
		in = apiclient.Units{Weight: string(units.Kilogram), Height: string(units.Centimetre)}
	case "us":
		in = apiclient.Units{Weight: string(units.Pound), Height: string(units.FootInch)}
	}
	if err := s.api.SaveUnits(r.Context(), u.ID, in); err != nil {
		s.settingsError(w, r, u, sectionProfile, err)
		return
	}
	settingsRedirect(w, r, u.ID, "Units saved.")
}

func (s *Frontend) settingsSave(w http.ResponseWriter, r *http.Request, u models.User) {
	type ranked struct {
		key  string
		rank int
		pos  int
	}
	rs := make([]ranked, 0, len(models.Methods))
	for i, m := range models.Methods {
		rank := i + 1
		if raw := strings.TrimSpace(r.PostFormValue("rank_" + m.Key)); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 100 {
				u.AthleteDefault = r.PostFormValue("athlete_default") != ""
				u.WeightSmoothingOff, u.DexaCalibrationOff = estimateSwitchesOff(r)
				s.settingsPage(w, r, u, sectionBody, "Ranks must be whole numbers from 1 to 100.", "", http.StatusUnprocessableEntity)
				return
			}
			rank = n
		}
		rs = append(rs, ranked{m.Key, rank, i})
	}
	// Lowest rank first; equal ranks keep the default order.
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].rank < rs[j].rank })
	keys := make([]string, len(rs))
	for i, x := range rs {
		keys[i] = x.key
	}
	athlete := r.PostFormValue("athlete_default") != ""
	smoothingOff, calibrationOff := estimateSwitchesOff(r)
	if err := s.api.SaveSettings(r.Context(), u.ID, apiclient.Settings{AthleteDefault: athlete, MethodRanking: keys,
		WeightSmoothingOff: smoothingOff, DexaCalibrationOff: calibrationOff}); err != nil {
		s.fail(w, err)
		return
	}
	u.AthleteDefault, u.MethodRanking = athlete, models.NormalizeRanking(keys)
	u.WeightSmoothingOff, u.DexaCalibrationOff = smoothingOff, calibrationOff
	s.settingsPage(w, r, u, sectionBody, "", "Settings saved.", http.StatusOK)
}

// estimateSwitchesOff reads the two checkboxes of the estimate settings: an unchecked one is left
// out of the form, and that part of the estimates is off.
func estimateSwitchesOff(r *http.Request) (smoothing, calibration bool) {
	return r.PostFormValue("weight_smoothing") == "", r.PostFormValue("dexa_calibration") == ""
}
