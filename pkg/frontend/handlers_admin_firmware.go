package frontend

import (
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// Admin -> Firmware. Not built yet: the page holds its place.

type firmwareView struct{}

func (s *Frontend) adminFirmwareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/firmware", s.admin(s.adminFirmwarePage))
}

func (s *Frontend) adminFirmwarePage(w http.ResponseWriter, r *http.Request, u models.User) {
	s.render(w, "admin_firmware.html", http.StatusOK, pageData{Title: "Firmware · DexaFix", Tab: "admin", User: &u, Firmware: &firmwareView{}})
}
