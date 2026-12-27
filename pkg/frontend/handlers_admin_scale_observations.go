package frontend

import (
	"net/http"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

type scaleObservationsView struct {
	Available bool
	Older     int64
	HasNewer  bool
	Rows      []scaleObservationRow
}

type scaleObservationRow struct {
	apiclient.YOWScaleObservation
	At, Support string
}

func (s *Frontend) adminScaleObservationsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	before := r.URL.Query().Get("before")
	page, err := s.api.AdminYOWScaleObservations(r.Context(), before)
	available := !apiclient.IsCode(err, apiclient.CodeNotFound)
	if available && err != nil {
		s.fail(w, err)
		return
	}
	v := &scaleObservationsView{Available: available, Older: page.Next, HasNewer: before != ""}
	for _, row := range page.Rows {
		view := scaleObservationRow{YOWScaleObservation: row, At: whenIn(time.Unix(row.ObservedAt, 0), u), Support: "—"}
		if row.Secret != "" {
			view.Secret = row.Secret
		}
		if row.Supported != nil {
			view.Support = "Not supported"
			if *row.Supported {
				view.Support = "Supported"
			}
		}
		v.Rows = append(v.Rows, view)
	}
	s.render(w, "admin_scale_observations.html", http.StatusOK, pageData{
		Title: "Scale observations · DexaFix", Tab: "admin", Section: "scale-observations", User: &u,
		Timezone: u.Location().String(), Observations: v,
	})
}
