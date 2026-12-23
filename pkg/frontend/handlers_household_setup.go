package frontend

import (
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// User -> Households -> Add a scale: the setup wizard for the owners of a household. Not built yet:
// the page holds its place.

func (s *Frontend) householdSetupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/households/{hid}/setup", s.user(s.householdScaleSetup))
}

func (s *Frontend) householdScaleSetup(w http.ResponseWriter, r *http.Request, u models.User) {
	if _, ok := pathNumber(w, r, "hid"); !ok {
		return
	}
	s.render(w, "device_setup.html", http.StatusOK, pageData{Title: "Scale setup · DexaFix", Tab: "households", User: &u})
}
