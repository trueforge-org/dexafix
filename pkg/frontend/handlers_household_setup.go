package frontend

import (
	"net/http"
	"net/url"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
)

// User -> Households -> Add a scale: the setup wizard for the owners of a household.

func (s *Frontend) householdSetupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/households/{hid}/setup", s.user(s.householdScaleSetup))
}

// ownerServer is the server an owner's scale is set to, which is the YOW public origin and nothing
// else: its host name. Never a port: a scale has its own (443 or 80), and YOW's bridge refuses one.
func ownerServer(origin string) (host, transport string) {
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" {
		return "", ""
	}
	return o.Hostname(), o.Scheme
}

// appChallenge is the challenge the DexaFix phone app opened a page with, "" without a valid one.
func appChallenge(r *http.Request) string {
	if c := r.URL.Query().Get("app"); bridgeapi.ValidChallenge(c) {
		return c
	}
	return ""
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
	if v.AppChallenge = appChallenge(r); v.AppChallenge != "" {
		v.Verify += "&app=" + v.AppChallenge // only base64url characters
	}
	st, err := s.api.BridgeStatus(r.Context(), h.ID)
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
