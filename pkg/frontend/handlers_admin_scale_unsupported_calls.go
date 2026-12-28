package frontend

import (
	"net/http"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

type scaleUnsupportedCallsView struct {
	Available bool
	Rows      []scaleUnsupportedCallRow
}

type scaleUnsupportedCallRow struct {
	apiclient.YOWScaleUnsupportedCall
	FirstSeen, LastSeen string
}

func (s *Frontend) adminScaleUnsupportedCallsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	page, err := s.api.AdminYOWScaleUnsupportedCalls(r.Context())
	available := !apiclient.IsCode(err, apiclient.CodeNotFound)
	if available && err != nil {
		s.fail(w, err)
		return
	}
	v := &scaleUnsupportedCallsView{Available: available}
	for _, row := range page.Rows {
		view := scaleUnsupportedCallRow{YOWScaleUnsupportedCall: row,
			FirstSeen: whenIn(time.Unix(row.FirstSeen, 0), u),
			LastSeen:  whenIn(time.Unix(row.LastSeen, 0), u)}
		v.Rows = append(v.Rows, view)
	}
	s.render(w, "admin_scale_unsupported_calls.html", http.StatusOK, pageData{
		Title:           "Scale unsupported calls · DexaFix", Tab: "admin", Section: "scale-unsupported-calls", User: &u,
		Timezone: u.Location().String(), UnsupportedCalls: v,
	})
}
