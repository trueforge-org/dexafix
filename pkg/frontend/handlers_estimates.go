package frontend

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

type estCell struct {
	Text  string
	Class string // "", "dexa" or "corrected"
	Badge string
	Title string
}

type estRow struct {
	Date  string
	Cells []estCell
	// Estimated is set when no value of the day comes from a reading or a scan: every value is
	// interpolated or held. It looks at all values of the day, not only the visible columns.
	Estimated bool
}

// fullyEstimated reports whether a day has values and none of them is measured or from DEXA.
func fullyEstimated(values map[string]estimate.Value) bool {
	for _, v := range values {
		if v.Origin == estimate.OriginMeasured || v.Origin == estimate.OriginDexa {
			return false
		}
	}
	return len(values) > 0
}

// estColumn is one entry of the daily table's column picker.
type estColumn struct {
	Key, Label string
	Visible    bool
}

type calRow struct {
	Date  string
	Group string
	Items []string
}

// columnsSave remembers the hidden columns of the daily table. The form posts the visible ones, so
// columns added later start out visible.
func (s *Frontend) columnsSave(w http.ResponseWriter, r *http.Request, u models.User) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	visible := make(map[string]bool, len(r.PostForm["column"]))
	for _, key := range r.PostForm["column"] {
		visible[key] = true
	}
	var hidden []string
	for _, f := range estimate.Fields {
		if !visible[f.Key] {
			hidden = append(hidden, f.Key)
		}
	}
	if err := s.api.SaveHiddenColumns(r.Context(), u.ID, hidden); err != nil {
		s.fail(w, err)
		return
	}
	target := userPath(u.ID, "estimates")
	if rng := r.PostFormValue("range"); rng != "" {
		target += "?" + url.Values{"range": {rng}}.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// uncertaintySave remembers whether the user sees the band around the graphs and the ± on the
// tiles. The form posts the checked ones, so unchecking both hides both.
func (s *Frontend) uncertaintySave(w http.ResponseWriter, r *http.Request, u models.User) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if err := s.api.SaveUncertaintyDisplay(r.Context(), u.ID, r.PostFormValue("chart") != "", r.PostFormValue("tiles") != ""); err != nil {
		s.fail(w, err)
		return
	}
	target := userPath(u.ID, "estimates")
	if rng := r.PostFormValue("range"); rng != "" {
		target += "?" + url.Values{"range": {rng}}.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// smootherLines words what the Kalman smoother learned. It estimates the fat-free share of the weight
// (fat-free mass over weight); the fat-free mass, fat mass, body fat % and lean mass follow from it.
// So each scale's bias against DEXA is given in points of that share (which is the opposite of body fat
// %), and, when the newest weight is known, in kilograms at that weight. The first line is the lead,
// the others one scale each.
func smootherLines(sm *estimate.SmootherFit, weight *float64, w units.Weight) []string {
	lines := []string{fmt.Sprintf("The Kalman smoother (%d scans, %d fitting rounds) makes the estimates; the factors are shown for information and are not used. It estimates your fat-free mass as a share of your weight; fat mass, body fat %% and lean mass are calculated from it. Each scale has a bias against DEXA of its own:", sm.Scans, sm.Iterations)}
	for _, g := range sm.Groups {
		// A bias in the fat-free share is the opposite of a bias in fat mass and body fat %.
		dir, opp := "higher", "lower"
		if g.Bias < 0 {
			dir, opp = opp, dir
		}
		points, spread := math.Abs(g.Bias)*100, g.BiasSD*100
		in, noise := "", ""
		if weight != nil && *weight > 0 {
			mass, unit := w.FromKg(math.Abs(g.Bias)**weight), w.Mass()
			at := strings.TrimSpace(w.Body(*weight, 1) + " " + w.BodyUnit())
			in = fmt.Sprintf(": fat-free mass %.1f ± %.1f %s %s at %s, so fat mass %.1f %s and body fat %.1f points %s", mass, w.FromKg(g.BiasSD**weight), unit, dir, at, mass, unit, points, opp)
			noise = fmt.Sprintf(" (%.1f %s)", w.FromKg(g.Noise**weight), unit)
		}
		lines = append(lines, fmt.Sprintf("%s reads the fat-free share of the weight %.1f ± %.1f points %s than DEXA%s, and one reading varies by about %.1f points%s from day to day.",
			groupLabel(g.Method, g.AthleteMode), points, spread, dir, in, g.Noise*100, noise))
	}
	return lines
}

// chartsSave remembers which graphs the estimates chart shows. The form posts the checked ones, so
// unchecking every graph shows none. The backend keeps the known ones and caps their number.
func (s *Frontend) chartsSave(w http.ResponseWriter, r *http.Request, u models.User) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if err := s.api.SaveChartFields(r.Context(), u.ID, r.PostForm["chart"]); err != nil {
		s.fail(w, err)
		return
	}
	target := userPath(u.ID, "estimates")
	if rng := r.PostFormValue("range"); rng != "" {
		target += "?" + url.Values{"range": {rng}}.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Frontend) estimatesPage(w http.ResponseWriter, r *http.Request, u models.User) {
	window := selectedRange(r.URL.Query().Get("range"))
	pg, err := s.api.EstimatesPage(r.Context(), u.ID, pageDays(window))
	if err != nil {
		s.fail(w, err)
		return
	}
	res := pg.Result
	weights := weightUnit(u)
	visible := daysIn(daysInRange(res.Days, window.Days), weights)
	hidden := make(map[string]bool, len(u.HiddenColumns))
	for _, key := range u.HiddenColumns {
		hidden[key] = true
	}
	var shown []estimate.Field
	columns := make([]estColumn, 0, len(estimate.Fields))
	for _, f := range estimateFields(weights) {
		columns = append(columns, estColumn{Key: f.Key, Label: f.Label, Visible: !hidden[f.Key]})
		if !hidden[f.Key] {
			shown = append(shown, f)
		}
	}
	rows := make([]estRow, 0, len(visible))
	for _, d := range visible {
		er := estRow{Date: d.Date.Format(dateLayout)}
		for _, f := range shown {
			v, ok := d.Values[f.Key]
			if !ok {
				er.Cells = append(er.Cells, estCell{Text: "–"})
				continue
			}
			text := cellText(f.Key, weights)
			c := estCell{Text: text.write(v.V), Title: string(v.Origin)}
			if v.Method != "" {
				c.Title += " · " + groupLabel(v.Method, v.AthleteMode)
			}
			if v.Raw != nil {
				c.Title += " · raw " + text.write(*v.Raw)
			}
			if v.SD != nil {
				c.Title += fmt.Sprintf(" · ± %.2f", *v.SD)
				if f.Key == weightKey && weights.Mass() == units.Pound {
					c.Title += " " + string(units.Pound)
				}
			}
			if v.Scan != nil {
				c.Title += " · the scan said " + text.write(*v.Scan)
			}
			switch {
			case v.Origin == estimate.OriginDexa:
				c.Class, c.Badge = "dexa", "DEXA"
			case v.Corrected:
				c.Class, c.Badge = "corrected", "corr."
			}
			if v.Origin == estimate.OriginInterpolated || v.Origin == estimate.OriginHeld {
				c.Class += " filled"
			}
			er.Cells = append(er.Cells, c)
		}
		er.Estimated = fullyEstimated(d.Values)
		rows = append(rows, er)
	}
	var cals []calRow
	for i := len(res.Calibrations) - 1; i >= 0; i-- {
		c := res.Calibrations[i]
		cr := calRow{Date: c.Date.Format(dateLayout), Group: groupLabel(c.Method, c.AthleteMode)}
		for _, f := range estimate.Fields {
			if factor, ok := c.Factors[f.Key]; ok {
				cr.Items = append(cr.Items, fmt.Sprintf("%s ×%.3f", f.Label, factor))
			}
		}
		cals = append(cals, cr)
	}
	msg := flashParam(r)
	data := pageData{
		Title: u.DisplayName() + " · estimates", Tab: "estimates", User: &u,
		EstFields: shown, EstColumns: columns, EstRows: rows, EstRange: window.Desc, EstRangeKey: window.Key, Cals: cals, Msg: msg,
		Overview: buildOverviewWith(res, u.ID, u.ChartFields, r.URL.Query().Get("range"), uncertaintyView{Chart: !u.HideSDChart, Tiles: !u.HideSDTiles, Weight: weights}),
	}
	if res.Smoother != nil {
		var weight *float64
		if len(res.Days) > 0 { // the newest day first
			if w, ok := res.Days[0].Values["weight_kg"]; ok {
				weight = &w.V
			}
		}
		data.Smoother = smootherLines(res.Smoother, weight, weights)
	}
	data.SLSend = pg.SLReady
	data.Withings = pg.Withings
	data.Resync = data.Withings != nil && data.Withings.Connected
	s.render(w, "estimates.html", http.StatusOK, data)
}

// groupLabel names a reading group, e.g. "Smart scale (Withings, manual), athlete".
func groupLabel(method string, athlete bool) string {
	l := methodLabel(method)
	if athlete {
		l += ", athlete"
	}
	return l
}
