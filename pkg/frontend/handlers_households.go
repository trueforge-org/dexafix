package frontend

import (
	"net/http"
	"strconv"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// User -> Households: the households a person is in, the invitations that wait for an answer, and for
// an owner the members and scales of a household. The backend decides who may see and change what.

type householdsView struct{}

type householdView struct{}

const householdAsksCode = "Changing a household or one of its scales asks for your two-step code."

func (s *Frontend) householdRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/households", s.user(s.householdsPage))
	mux.HandleFunc("GET /u/{id}/households/{hid}", s.user(s.householdPage))
	mux.HandleFunc("GET /u/{id}/households/{hid}/verify", s.user(s.householdVerifyPage))
	mux.HandleFunc("POST /u/{id}/households/{hid}/verify", s.user(s.householdVerify))
}

func householdPath(userID, householdID int64) string {
	return userPath(userID, "households") + "/" + strconv.FormatInt(householdID, 10)
}

// householdVerifyPath is where a change of a household that the backend answers with CodeStepUp goes.
// With setup, a good code leads back to the scale setup wizard instead of the household's page.
func householdVerifyPath(userID, householdID int64, setup bool) string {
	p := householdPath(userID, householdID) + "/verify"
	if setup {
		p += "?back=setup"
	}
	return p
}

func (s *Frontend) householdsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	s.render(w, "households.html", http.StatusOK, pageData{Title: u.DisplayName() + " · Households", Tab: "households", User: &u, Households: &householdsView{}})
}

func (s *Frontend) householdPage(w http.ResponseWriter, r *http.Request, u models.User) {
	s.render(w, "household.html", http.StatusOK, pageData{Title: u.DisplayName() + " · Household", Tab: "households", User: &u, Household: &householdView{}})
}

// householdBack is the household of the path, where the code page leads back to, and the path of the
// code page itself.
func householdBack(w http.ResponseWriter, r *http.Request, u models.User) (back, verify string, ok bool) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return "", "", false
	}
	setup := r.URL.Query().Get("back") == "setup" // only these two places: never an address from the request
	back = householdPath(u.ID, hid)
	if setup {
		back += "/setup"
	}
	return back, householdVerifyPath(u.ID, hid, setup), true
}

// householdVerifyPage asks for the two-step code that a risky change of a household needs.
func (s *Frontend) householdVerifyPage(w http.ResponseWriter, r *http.Request, u models.User) {
	back, verify, ok := householdBack(w, r, u)
	if !ok {
		return
	}
	need, err := s.api.StepUp(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !need {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	s.renderSecondStep(w, twoFactorView{Mode: "admin", Action: verify, Why: householdAsksCode}, http.StatusOK)
}

// householdVerify checks the code and goes back, where the change is made again.
func (s *Frontend) householdVerify(w http.ResponseWriter, r *http.Request, u models.User) {
	back, verify, ok := householdBack(w, r, u)
	if !ok {
		return
	}
	o, err := s.api.StepUpVerify(r.Context(), u.ID, r.PostFormValue("code"))
	switch {
	case err != nil:
		s.fail(w, err)
	case o.Redirect != "": // the backend's own way back is the list of households
		s.devicesDone(w, r, back, apiclient.DeviceResult{Message: "Code accepted. Make the change again."}, nil)
	default:
		s.renderSecondStep(w, twoFactorView{Mode: o.Mode, Error: o.Error, Action: verify, Why: householdAsksCode}, o.Status)
	}
}
