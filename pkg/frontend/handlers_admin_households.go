package frontend

import (
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// Admin -> Households. Not built yet: the page holds its place.

type adminHouseholdsView struct{}

func (s *Frontend) adminHouseholdRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/households", s.admin(s.adminHouseholdsPage))
}

func (s *Frontend) adminHouseholdsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	s.render(w, "admin_households.html", http.StatusOK, pageData{Title: "Households · DexaFix", Tab: "admin", User: &u, AllHouseholds: &adminHouseholdsView{}})
}
