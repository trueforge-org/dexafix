package frontend

import (
	"net/http"
	"strconv"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

type scaleUnsupportedCallsView struct {
	Available         bool
	ObserveCalls      bool
	ObserveUnverified bool
	Rows              []scaleUnsupportedCallRow
}

type scaleUnsupportedCallRow struct {
	apiclient.YOWScaleUnsupportedCall
	FirstSeen, LastSeen string
	Trust               string
	DisplayModel        string
	DisplayFirmware     string
}

func (s *Frontend) adminScaleUnsupportedCallsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	page, err := s.api.AdminYOWScaleUnsupportedCalls(r.Context())
	available := !apiclient.IsCode(err, apiclient.CodeNotFound)
	if available && err != nil {
		s.fail(w, err)
		return
	}
	v := &scaleUnsupportedCallsView{Available: available, ObserveCalls: page.ObserveCalls, ObserveUnverified: page.ObserveUnverified}
	for _, row := range page.Rows {
		view := scaleUnsupportedCallRow{YOWScaleUnsupportedCall: row,
			FirstSeen: whenIn(time.Unix(row.FirstSeen, 0), u),
			LastSeen:  whenIn(time.Unix(row.LastSeen, 0), u), Trust: "Unverified",
		}
		if row.Verified {
			view.Trust, view.DisplayModel, view.DisplayFirmware = "Verified", row.Model, firmwareText(row.Firmware)
		} else {
			view.DisplayModel, view.DisplayFirmware = row.ClaimedModel+" (claimed)", firmwareText(row.ClaimedFirmware)
			if row.ClaimedModel == "" {
				view.DisplayModel = ""
			}
			if view.DisplayFirmware != "" {
				view.DisplayFirmware += " (claimed)"
			}
		}
		v.Rows = append(v.Rows, view)
	}
	s.render(w, "admin_scale_unsupported_calls.html", http.StatusOK, pageData{
		Title: "Unsupported scale calls · DexaFix", Tab: "admin", Section: "scale-unsupported-calls", User: &u,
		Msg: flashParam(r), Timezone: u.Location().String(), UnsupportedCalls: v,
	})
}

func (s *Frontend) adminSaveScaleUnsupportedCalls(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminSaveYOWScaleUnsupportedCalls(r.Context(), apiclient.YOWScaleUnsupportedCallsForm{
		ObserveCalls: r.PostFormValue("observe_calls") != "", ObserveUnverified: r.PostFormValue("observe_unverified") != "",
	})
	s.adminDone(w, r, "/admin/scale-unsupported-calls", res, err)
}

func (s *Frontend) adminClearScaleUnsupportedCalls(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminClearYOWScaleUnsupportedCalls(r.Context())
	s.adminDone(w, r, "/admin/scale-unsupported-calls", res, err)
}

func firmwareText(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}
