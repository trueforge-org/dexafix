package frontend

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// User -> Households -> Add a scale: the setup wizard for the owners of a household.

func (s *Frontend) householdSetupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/households/{hid}/setup", s.user(s.householdScaleSetup))
}

// ownerServer is the server an owner's scale is set to, which is the YOW public origin and nothing
// else: its host, with the port only when that is not the one of the scheme.
func ownerServer(origin string) (host, transport string) {
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" {
		return "", ""
	}
	usual := map[string]string{"http": ":80", "https": ":443"}[o.Scheme]
	return strings.TrimSuffix(o.Host, usual), o.Scheme
}

func (s *Frontend) householdScaleSetup(w http.ResponseWriter, r *http.Request, u models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	h, err := s.api.Household(r.Context(), u.ID, hid)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !h.Owner {
		s.fail(w, &apiclient.Error{Status: http.StatusForbidden, Code: apiclient.CodeForbidden, Message: "Only an owner of this household can add a scale."})
		return
	}
	v := &scaleSetupView{TimeZone: u.Timezone, HouseholdID: h.ID, HouseholdName: h.Name,
		Back: householdPath(u.ID, hid), Verify: householdVerifyPath(u.ID, hid, true)}
	st, err := s.api.BridgeStatus(r.Context())
	switch {
	case apiclient.IsCode(err, apiclient.CodeNotFound): // no YOW support: the api has no such route
	case err != nil:
		s.fail(w, err)
		return
	default:
		v.Available, v.Enabled, v.Origin = true, st.Enabled, st.Origin
		v.Host, v.Transport = ownerServer(st.Origin)
	}
	s.render(w, "device_setup.html", http.StatusOK, pageData{Title: "Scale setup · DexaFix", Tab: "households", User: &u, ScaleSetup: v})
}
