package frontend

import (
	"net/http"
	"strconv"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

// The limits apiclient.ProfileHeightRefused names.
const (
	minProfileHeightCm = 50
	maxProfileHeightCm = 280
)

// The guest and child profiles of a household, for its owners. The backend decides who may see and
// change them.

type profileView struct {
	apiclient.HouseholdProfileView
	Height   heightInputs // the profile's height in the owner's units
	Readings []profileReadingRow
	Pager    pager
}

type profileReadingRow struct {
	ID                int64
	When, Weight, Fat string
}

func (s *Frontend) householdProfileRoutes(mux *http.ServeMux) {
	const p = "/u/{id}/households/{hid}/profiles"
	mux.HandleFunc("POST "+p, s.user(s.householdAction(s.profileCreate)))
	mux.HandleFunc("GET "+p+"/{pid}", s.user(s.profilePage))
	mux.HandleFunc("POST "+p+"/{pid}", s.user(s.profileAction(s.profileSave)))
	mux.HandleFunc("POST "+p+"/{pid}/delete", s.user(s.householdAction(s.profileDelete)))
	mux.HandleFunc("POST "+p+"/{pid}/readings/{rid}/delete", s.user(s.profileAction(s.profileReadingDelete)))
}

// parseProfile reads the form of a profile. The height may be typed in feet; stored is what an
// untouched height keeps (see typedHeight).
func parseProfile(r *http.Request, stored models.User) (apiclient.HouseholdProfileForm, error) {
	height, err := typedHeight(r, stored)
	return apiclient.HouseholdProfileForm{Name: r.PostFormValue("name"), HeightCm: height,
		BirthDate: r.PostFormValue("birth_date"), Sex: r.PostFormValue("sex")}, err
}

// sayProfileHeight words a refused height in the units it was typed in.
func sayProfileHeight(r *http.Request, res apiclient.DeviceResult) apiclient.DeviceResult {
	if res.Refused && res.Message == apiclient.ProfileHeightRefused && units.ParseHeight(r.PostFormValue("height_units")) == units.FootInch {
		res.Message = "Height must be between " + units.Feet(minProfileHeightCm) + " and " + units.Feet(maxProfileHeightCm) + "."
	}
	return res
}

func (s *Frontend) profilePage(w http.ResponseWriter, r *http.Request, u models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	pid, ok := pathNumber(w, r, "pid")
	if !ok {
		return
	}
	before := r.URL.Query().Get("before")
	p, err := s.api.Profile(r.Context(), u.ID, hid, pid, before)
	if err != nil {
		s.fail(w, err)
		return
	}
	v := &profileView{HouseholdProfileView: p, Height: heightForm(models.User{HeightCm: p.HeightCm, HeightUnit: u.HeightUnit}),
		Pager: pager{Paged: before != "", Next: p.Next}}
	for _, x := range p.Readings {
		v.Readings = append(v.Readings, profileReadingRow{ID: x.ID, When: whenIn(x.MeasuredAt, u), Weight: weighInWeight(x.WeightKg, u), Fat: optionalNumber(x.FatRatioPct)})
	}
	s.render(w, "household_profile.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · " + p.Name, Tab: "households", User: &u, Msg: flashParam(r), Timezone: u.Location().String(), Profile: v,
	})
}

func (s *Frontend) profileCreate(_ http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	in, err := parseProfile(r, models.User{})
	if err != nil {
		return apiclient.DeviceResult{Message: err.Error(), Refused: true}, false, nil
	}
	res, err := s.api.CreateProfile(r.Context(), u.ID, hid, in)
	return sayProfileHeight(r, res), false, err
}

func (s *Frontend) profileDelete(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	pid, ok := pathNumber(w, r, "pid")
	if !ok {
		return apiclient.DeviceResult{}, false, errAnswered
	}
	res, err := s.api.DeleteProfile(r.Context(), u.ID, hid, pid, r.PostFormValue("current"))
	return res, false, err
}

// profileAction answers a change of a profile on its own page.
func (s *Frontend) profileAction(change func(w http.ResponseWriter, r *http.Request, u models.User, hid, pid int64) (apiclient.DeviceResult, error)) func(http.ResponseWriter, *http.Request, models.User) {
	return func(w http.ResponseWriter, r *http.Request, u models.User) {
		hid, ok := pathNumber(w, r, "hid")
		if !ok {
			return
		}
		pid, ok := pathNumber(w, r, "pid")
		if !ok {
			return
		}
		res, err := change(w, r, u, hid, pid)
		if err == errAnswered {
			return
		}
		s.devicesDone(w, r, householdPath(u.ID, hid)+"/profiles/"+strconv.FormatInt(pid, 10), res, err)
	}
}

func (s *Frontend) profileSave(_ http.ResponseWriter, r *http.Request, u models.User, hid, pid int64) (apiclient.DeviceResult, error) {
	var stored models.User
	if r.PostFormValue("height_shown") != "" { // the height as it was, for a field nobody touched
		p, err := s.api.Profile(r.Context(), u.ID, hid, pid, "")
		if err != nil {
			return apiclient.DeviceResult{}, err
		}
		stored.HeightCm = p.HeightCm
	}
	in, err := parseProfile(r, stored)
	if err != nil {
		return apiclient.DeviceResult{Message: err.Error(), Refused: true}, nil
	}
	res, err := s.api.UpdateProfile(r.Context(), u.ID, hid, pid, in)
	return sayProfileHeight(r, res), err
}

func (s *Frontend) profileReadingDelete(w http.ResponseWriter, r *http.Request, u models.User, hid, pid int64) (apiclient.DeviceResult, error) {
	rid, ok := pathNumber(w, r, "rid")
	if !ok {
		return apiclient.DeviceResult{}, errAnswered
	}
	return s.api.DeleteProfileReading(r.Context(), u.ID, hid, pid, rid)
}
