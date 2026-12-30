package frontend

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Admin -> Households: every household, its people and scales, and who may create one. The backend
// (internal_households.go) does every check and change.

type adminHouseholdsView struct {
	apiclient.AdminHouseholdsPage
	Ownerless []apiclient.AdminHousehold
	One       *apiclient.AdminHousehold // the household of /admin/households/{hid}
}

func (s *Frontend) adminHouseholdRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/households", s.admin(s.adminHouseholdsPage))
	mux.HandleFunc("POST /admin/households", s.admin(s.adminHouseholdCreate))
	mux.HandleFunc("GET /admin/households/{hid}", s.admin(s.adminHouseholdPage))
	mux.HandleFunc("POST /admin/households/settings", s.admin(s.adminHouseholdSettings))
	mux.HandleFunc("POST /admin/households/{hid}", s.admin(s.adminHouseholdRename))
	mux.HandleFunc("POST /admin/households/{hid}/delete", s.admin(s.adminHouseholdDelete))
	mux.HandleFunc("POST /admin/households/{hid}/members", s.admin(s.adminHouseholdMembers))
}

// adminSaid goes back to the Admin page to with the backend's message. A code that ran out since
// the guard asked leads to the code page.
func (s *Frontend) adminSaid(w http.ResponseWriter, r *http.Request, to, msg string, err error) {
	if apiclient.IsCode(err, apiclient.CodeStepUp) {
		http.Redirect(w, r, "/admin/verify", http.StatusSeeOther)
		return
	}
	s.devicesDone(w, r, to, apiclient.DeviceResult{Message: msg}, err)
}

func (s *Frontend) adminHouseholdsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	p, err := s.api.AdminHouseholds(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	v := &adminHouseholdsView{AdminHouseholdsPage: p}
	for _, h := range p.Households {
		if h.NoOwner {
			v.Ownerless = append(v.Ownerless, h)
		}
	}
	s.renderAdminHouseholds(w, r, u, v)
}

func (s *Frontend) renderAdminHouseholds(w http.ResponseWriter, r *http.Request, u models.User, v *adminHouseholdsView) {
	s.render(w, "admin_households.html", http.StatusOK, pageData{Title: "Households · DexaFix", Tab: "admin", Section: "households", User: &u, Msg: flashParam(r), AllHouseholds: v})
}

func (s *Frontend) adminHouseholdPage(w http.ResponseWriter, r *http.Request, u models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	p, err := s.api.AdminHouseholds(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	i := slices.IndexFunc(p.Households, func(h apiclient.AdminHousehold) bool { return h.ID == hid })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	s.renderAdminHouseholds(w, r, u, &adminHouseholdsView{AdminHouseholdsPage: p, One: &p.Households[i]})
}

const adminHouseholdsPath = "/admin/households"

// adminHouseholdPath is the page of one household.
func adminHouseholdPath(hid int64) string {
	return adminHouseholdsPath + "/" + strconv.FormatInt(hid, 10)
}

func (s *Frontend) adminHouseholdCreate(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminCreateHousehold(r.Context(), apiclient.HouseholdForm{
		Name: r.PostFormValue("name"), FirstOwner: strings.TrimSpace(r.PostFormValue("first_owner")),
	})
	s.adminSaid(w, r, adminHouseholdsPath, res.Message, err)
}

func (s *Frontend) adminHouseholdSettings(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminHouseholdSettings(r.Context(), apiclient.HouseholdSettingsForm{Creation: r.PostFormValue("creation")})
	s.adminSaid(w, r, adminHouseholdsPath, res.Message, err)
}

func (s *Frontend) adminHouseholdRename(w http.ResponseWriter, r *http.Request, _ models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	res, err := s.api.AdminRenameHousehold(r.Context(), hid, r.PostFormValue("name"))
	s.adminSaid(w, r, adminHouseholdPath(hid), res.Message, err)
}

func (s *Frontend) adminHouseholdDelete(w http.ResponseWriter, r *http.Request, _ models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	res, err := s.api.AdminDeleteHousehold(r.Context(), hid)
	s.adminSaid(w, r, adminHouseholdsPath, res.Message, err)
}

func (s *Frontend) adminHouseholdMembers(w http.ResponseWriter, r *http.Request, _ models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	f := parseMembers(r)
	if r.PostFormValue("do") == "add" { // only an administrator adds without an invitation
		f.Add = strings.TrimSpace(r.PostFormValue("login"))
	}
	res, err := s.api.AdminHouseholdMembers(r.Context(), hid, f)
	if apiclient.IsCode(err, apiclient.CodeNotFound) {
		// The owner role is for active members only; a member can also have left meanwhile.
		res.Message, err = "That did not apply to household "+strconv.FormatInt(hid, 10)+": the person is not an active member, or it is gone.", nil
	}
	s.adminSaid(w, r, adminHouseholdPath(hid), res.Message, err)
}
