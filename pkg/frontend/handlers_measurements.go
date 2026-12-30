package frontend

import (
	"net/http"
	"slices"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The pages of the measurements that are not the scale's: the Heart, Sleep and Wellbeing pages,
// made of sections, and the page of everything else. They come from imports (Withings), so a page lists
// and deletes only.

// section is one list on a sections page: the measurements that have a value of the
// section (models.MeasurementSections), whatever their kind. Key of a column is the key of the value.
type section struct {
	name, title string
	columns     []field
}

// sectionsPage is a page made of sections. tab is the part of the address after /u/{id}/.
type sectionsPage struct {
	tab, title, template string
	sections             []section
}

var sectionsPages = []sectionsPage{
	{tab: "heart", title: "heart", template: "heart.html", sections: []section{
		{"blood-pressure", "Blood pressure", []field{{"systolic_bp_mmhg", "Systolic", "mmHg"}, {"diastolic_bp_mmhg", "Diastolic", "mmHg"}, {"heart_pulse_bpm", "Pulse", "bpm"}}},
		{"heart-rate", "Heart rate", []field{{"heart_pulse_bpm", "Pulse", "bpm"}}},
		{"daily-heart-rate", "Heart rate through the day", []field{{"activity_hr_average_bpm", "Average", "bpm"}, {"activity_hr_min_bpm", "Min", "bpm"}, {"activity_hr_max_bpm", "Max", "bpm"}, {"activity_hr_zone_0_s", "Zone 0 (light)", "s"}, {"activity_hr_zone_1_s", "Zone 1 (moderate)", "s"}, {"activity_hr_zone_2_s", "Zone 2 (intense)", "s"}, {"activity_hr_zone_3_s", "Zone 3 (maximal)", "s"}}},
		{"pulse-wave", "Pulse wave velocity", []field{{"pulse_wave_velocity_m_s", "Pulse wave velocity", "m/s"}, {"vascular_age", "Vascular age", ""}}},
		{"ecg", "ECG and atrial fibrillation", []field{{"afib_result", "AFib", ""}, {"afib_ppg_result", "AFib (PPG)", ""}, {"ecg_afib_class", "ECG result", ""}, {"ecg_heart_rate_bpm", "Heart rate", "bpm"}, {"qrs_interval", "QRS", ""}, {"pr_interval", "PR", ""}, {"qt_interval", "QT", ""}, {"qtc_interval", "QTc", ""}}},
		{"blood-oxygen", "Blood oxygen", []field{{"spo2_pct", "SpO2", "%"}, {"spo2_meter_pct", "SpO2 (oximeter)", "%"}, {"heart_pulse_meter_bpm", "Pulse (oximeter)", "bpm"}}},
		{"fitness", "Fitness", []field{{"vo2_max_ml_min_kg", "VO2 max", "ml/min/kg"}}},
	}},
	{tab: "sleep", title: "sleep", template: "sleep.html", sections: []section{
		{"sleep-heart-rate", "Heart rate in sleep", []field{{"sleep_hr_average_bpm", "Average", "bpm"}, {"sleep_hr_min_bpm", "Min", "bpm"}, {"sleep_hr_max_bpm", "Max", "bpm"}}},
		{"breathing", "Breathing rate in sleep", []field{{"sleep_rr_average", "Average", "br/min"}, {"sleep_rr_min", "Min", "br/min"}, {"sleep_rr_max", "Max", "br/min"}}},
	}},
	{tab: "wellbeing", title: "wellbeing", template: "wellbeing.html", sections: []section{
		{"temperature", "Temperature", []field{{"body_temperature_c", "Body", "°C"}, {"skin_temperature_c", "Skin", "°C"}, {"temperature_c", "Other", "°C"}}},
		{"nerve-health", "Nerve health", []field{{"nerve_health_score_left_foot", "Left foot", ""}, {"nerve_health_score_right_foot", "Right foot", ""}, {"nerve_health_score_feet", "Feet", ""}, {"nerve_response_score", "Nerve response", ""}, {"nerve_response_score_left_foot", "Nerve response, left foot", ""}, {"nerve_response_score_right_foot", "Nerve response, right foot", ""}, {"electrochemical_skin_conductance", "Skin conductance", ""}}},
		{"impedance", "Impedance", nil},
		{"phase", "Phase", nil},
	}},
}

// sectionView is a section as the template shows it. Param is the query parameter of its pager.
type sectionView struct {
	Name, Title, Param, DeletePath string
	// RangeKey is the range of the charts, kept by the pager links.
	RangeKey string
	Charts   []chartCard
	Fields   []field
	Rows     []row
	Pager    *pager
}

// movedPages are the addresses of the pages that were replaced by a sections page.
var movedPages = map[string]string{"blood-pressure": "heart", "general": "wellbeing", "temperature": "wellbeing"}

// otherPage is the page of everything else Withings sent (SpO2, glucose, urine, ECG intervals, ...).
// It leaves out what a section of the Heart, Sleep or Wellbeing page shows. It exists only for a user who has the Withings details allowed and switched on.
var otherPage = measurementsPage{tab: "other", kind: models.KindOther, title: "other measurements", template: "other.html"}

// measurementsPage describes the page of one kind of measurement.
type measurementsPage struct {
	tab, kind, title, template string
}

func (s *Frontend) measurementsRoutes(mux *http.ServeMux) {
	for _, p := range sectionsPages {
		mux.HandleFunc("GET /u/{id}/"+p.tab, s.user(s.sectionsList(p)))
		mux.HandleFunc("POST /u/{id}/"+p.tab+"/{item}/delete", s.user(s.measurementsDelete(p.tab)))
	}
	for old, tab := range movedPages {
		mux.HandleFunc("GET /u/{id}/"+old, s.user(func(w http.ResponseWriter, r *http.Request, u models.User) {
			to := userPath(u.ID, tab)
			if r.URL.RawQuery != "" { // flash messages and pagers travel in it
				to += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, to, http.StatusMovedPermanently)
		}))
	}
	// The forms of a page that was open before the rename still post here.
	mux.HandleFunc("POST /u/{id}/general/{item}/delete", s.user(s.measurementsDelete("wellbeing")))
	s.heartRoutes(mux)
	mux.HandleFunc("GET /u/{id}/"+otherPage.tab, s.user(s.otherList))
	mux.HandleFunc("POST /u/{id}/"+otherPage.tab+"/{item}/delete", s.user(s.measurementsDelete(otherPage.tab)))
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
		rows = append(rows, detailRow{ID: m.ID, When: m.MeasuredAt.In(u.Location()).Format("2006-01-02 15:04"), Source: sourceName(m.Source),
			Method: measurementMethod(m.Method), Device: deviceName(m.Device), Values: sortedValues(m.Values, m.Meta, u)})
	}
	s.render(w, otherPage.template, http.StatusOK, pageData{
		Title: u.DisplayName() + " · " + otherPage.title, Tab: otherPage.tab, User: &u, Details: rows,
		Timezone: u.Location().String(), Pager: &pager{Paged: before != "", Next: page.Next},
	})
}

func (s *Frontend) sectionsList(p sectionsPage) func(http.ResponseWriter, *http.Request, models.User) {
	return func(w http.ResponseWriter, r *http.Request, u models.User) {
		rng := selectedRange(r.URL.Query().Get("range"))
		points, err := s.api.MeasurementPoints(r.Context(), u.ID, sectionNames(p.sections))
		if err != nil {
			s.fail(w, err)
			return
		}
		daily := dailyMeans(points, u.Location())
		views := make([]sectionView, 0, len(p.sections))
		for _, sec := range p.sections {
			param := sec.name + "-before"
			before := r.URL.Query().Get(param)
			page, err := s.api.SectionPage(r.Context(), u.ID, sec.name, before)
			if err != nil {
				s.fail(w, err)
				return
			}
			rows := make([]row, 0, len(page.Measurements))
			for _, m := range page.Measurements {
				cells := make([]string, len(sec.columns))
				for i, c := range sec.columns {
					cells[i] = "–"
					if v, ok := m.Values[c.Key]; ok {
						cells[i] = models.AfibLabel(c.Key, v)
					}
				}
				var values []detailValue
				if len(sec.columns) == 0 {
					for _, v := range sortedValues(m.Values, m.Meta, u) {
						if slices.Contains(models.MeasurementSections[sec.name], v.Key) {
							values = append(values, v)
						}
					}
				}
				rows = append(rows, row{ID: m.ID, When: m.MeasuredAt.In(u.Location()).Format("2006-01-02 15:04"), Cells: cells, Values: values, Source: sourceName(m.Source),
					Method: measurementMethod(m.Method), Keep: m.Kind == models.KindScale})
			}
			views = append(views, sectionView{Name: sec.name, Title: sec.title, Param: param, DeletePath: userPath(u.ID, p.tab), Fields: sec.columns, Rows: rows,
				RangeKey: rng.Key, Charts: chartsFor(sec.name, daily, rng), Pager: &pager{Paged: before != "", Next: page.Next}})
		}
		var extras heartExtras
		if p.tab == "heart" {
			if extras, err = s.loadHeartExtras(r, u, rng.Key); err != nil {
				s.fail(w, err)
				return
			}
		}
		var sleep *sleepOverviewView
		if p.tab == "sleep" {
			if sleep, err = s.sleepOverviewFor(r, u); err != nil {
				s.fail(w, err)
				return
			}
		}
		s.render(w, p.template, http.StatusOK, pageData{
			Title: u.DisplayName() + " · " + p.title, Tab: p.tab, User: &u, Sections: views, Timezone: u.Location().String(),
			ECGs: extras.ECGs, ECGPager: extras.ECGPager, HeartDay: extras.Day, RangeKey: rng.Key,
			Ranges: rangeOptions(userPath(u.ID, p.tab), rng), Sleep: sleep,
		})
	}
}

func (s *Frontend) measurementsDelete(tab string) func(http.ResponseWriter, *http.Request, models.User) {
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
		http.Redirect(w, r, userPath(u.ID, tab), http.StatusSeeOther)
	}
}

// measurementMethod is the label of how a measurement was made: by a device, or typed into an app.
func measurementMethod(method string) string {
	if method == models.MethodDevice {
		return "Device"
	}
	return methodLabel(method)
}
