package frontend

import (
	"net/http"
	"strconv"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The pages of the measurements that are not the scale's: what a blood pressure monitor and a
// thermometer measured. They come from imports (Withings), so a page lists and deletes only.

// measurementsPage describes one of them. tab is the part of the address after /u/{id}/, the name
// of the tab and of its template; kind is the kind of measurement the page lists.
type measurementsPage struct {
	tab, kind, title, template string
	columns                    []field // Key is the key of the value in a measurement
}

var measurementPages = []measurementsPage{
	{tab: "blood-pressure", kind: models.KindBloodPressure, title: "blood pressure", template: "blood_pressure.html", columns: []field{
		{"systolic_bp_mmhg", "Systolic", "mmHg"}, {"diastolic_bp_mmhg", "Diastolic", "mmHg"}, {"heart_pulse_bpm", "Pulse", "bpm"},
	}},
	{tab: "temperature", kind: models.KindTemperature, title: "temperature", template: "temperature.html", columns: []field{
		{"body_temperature_c", "Body", "°C"}, {"skin_temperature_c", "Skin", "°C"}, {"temperature_c", "Other", "°C"},
	}},
}

// otherPage is the page of everything else Withings sent (SpO2, glucose, urine, ECG intervals, ...).
// It exists only for a user who has the Withings details allowed and switched on.
var otherPage = measurementsPage{tab: "other", kind: models.KindOther, title: "other measurements", template: "other.html"}

func (s *Frontend) measurementsRoutes(mux *http.ServeMux) {
	for _, p := range measurementPages {
		mux.HandleFunc("GET /u/{id}/"+p.tab, s.user(s.measurementsList(p)))
		mux.HandleFunc("POST /u/{id}/"+p.tab+"/{item}/delete", s.user(s.measurementsDelete(p)))
	}
	mux.HandleFunc("GET /u/{id}/"+otherPage.tab, s.user(s.otherList))
	mux.HandleFunc("POST /u/{id}/"+otherPage.tab+"/{item}/delete", s.user(s.measurementsDelete(otherPage)))
}

func (s *Frontend) otherList(w http.ResponseWriter, r *http.Request, u models.User) {
	if !u.WithingsVerboseAllowed || !u.WithingsVerbose {
		http.NotFound(w, r)
		return
	}
	before := r.URL.Query().Get("before")
	page, err := s.api.MeasurementPage(r.Context(), u.ID, otherPage.kind, before)
	if err != nil {
		s.fail(w, err)
		return
	}
	rows := make([]detailRow, 0, len(page.Measurements))
	for _, m := range page.Measurements {
		rows = append(rows, detailRow{ID: m.ID, When: m.MeasuredAt.In(u.Location()).Format("2006-01-02 15:04"), Source: m.Source,
			Method: measurementMethod(m.Method), Device: deviceName(m.Device), Values: sortedValues(m.Values, m.Meta)})
	}
	s.render(w, otherPage.template, http.StatusOK, pageData{
		Title: u.DisplayName() + " · " + otherPage.title, Tab: otherPage.tab, User: &u, Details: rows,
		Timezone: u.Location().String(), Pager: &pager{Paged: before != "", Next: page.Next},
	})
}

func (s *Frontend) measurementsList(p measurementsPage) func(http.ResponseWriter, *http.Request, models.User) {
	return func(w http.ResponseWriter, r *http.Request, u models.User) {
		before := r.URL.Query().Get("before")
		page, err := s.api.MeasurementPage(r.Context(), u.ID, p.kind, before)
		if err != nil {
			s.fail(w, err)
			return
		}
		rows := make([]row, 0, len(page.Measurements))
		for _, m := range page.Measurements {
			cells := make([]string, len(p.columns))
			for i, c := range p.columns {
				cells[i] = "–"
				if v, ok := m.Values[c.Key]; ok {
					cells[i] = strconv.FormatFloat(v, 'f', -1, 64)
				}
			}
			rows = append(rows, row{ID: m.ID, When: m.MeasuredAt.In(u.Location()).Format("2006-01-02 15:04"), Cells: cells, Source: m.Source, Method: measurementMethod(m.Method)})
		}
		s.render(w, p.template, http.StatusOK, pageData{
			Title: u.DisplayName() + " · " + p.title, Tab: p.tab, User: &u, Fields: p.columns, Rows: rows,
			Timezone: u.Location().String(), Pager: &pager{Paged: before != "", Next: page.Next},
		})
	}
}

func (s *Frontend) measurementsDelete(p measurementsPage) func(http.ResponseWriter, *http.Request, models.User) {
	return func(w http.ResponseWriter, r *http.Request, u models.User) {
		id, ok := itemID(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if err := s.api.DeleteMeasurement(r.Context(), u.ID, id); err != nil {
			s.fail(w, err)
			return
		}
		http.Redirect(w, r, userPath(u.ID, p.tab), http.StatusSeeOther)
	}
}

// measurementMethod is the label of how a measurement was made: by a device, or typed into an app.
func measurementMethod(method string) string {
	if method == models.MethodDevice {
		return "Device"
	}
	return methodLabel(method)
}
