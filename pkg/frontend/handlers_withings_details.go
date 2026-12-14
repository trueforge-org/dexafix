package frontend

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The verbose Withings details: every value and the raw group of each Withings measurement, for a
// user an administrator allowed them for and who switched them on.

// detailRow is one Withings measurement on the details page.
type detailRow struct {
	ID                 int64
	When, Kind, Method string
	Source             string
	Values             []detailValue
	Raw                string // the group as Withings sent it, indented; empty when it was not kept
}

type detailValue struct{ Key, Value, Unit string }

// sortedValues lists the values of a measurement by key, with the unit of each key when it has one.
func sortedValues(values map[string]float64) []detailValue {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]detailValue, 0, len(keys))
	for _, k := range keys {
		out = append(out, detailValue{Key: k, Value: strconv.FormatFloat(values[k], 'f', -1, 64), Unit: models.MeasureUnit(k)})
	}
	return out
}

func (s *Frontend) withingsVerbose(w http.ResponseWriter, r *http.Request, u models.User) {
	f, err := s.api.SetWithingsVerbose(r.Context(), u.ID, r.PostFormValue("enabled") == "1")
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, userPath(u.ID, "settings")+"?"+apiclient.FlashQuery(f.Message)+"#withings", http.StatusSeeOther)
}

func (s *Frontend) withingsDetailsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	before := r.URL.Query().Get("before")
	page, err := s.api.WithingsDetails(r.Context(), u.ID, before)
	if err != nil {
		s.fail(w, err)
		return
	}
	rows := make([]detailRow, 0, len(page.Measurements))
	for _, m := range page.Measurements {
		d := detailRow{When: m.MeasuredAt.In(u.Location()).Format("2006-01-02 15:04:05"), Kind: m.Kind, Method: measurementMethod(m.Method)}
		d.Values = sortedValues(m.Values)
		var buf bytes.Buffer
		if json.Indent(&buf, m.Raw, "", "  ") == nil {
			d.Raw = buf.String()
		}
		rows = append(rows, d)
	}
	s.render(w, "withings_details.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · Withings details", Tab: "withings-details", User: &u,
		Details: rows, Timezone: u.Location().String(), Pager: &pager{Paged: before != "", Next: page.Next},
	})
}

func (s *Frontend) adminSetWithingsVerbose(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminSetWithingsVerbose(r.Context(), id, r.PostFormValue("enabled") == "1")
	s.adminDone(w, r, res, err)
}
