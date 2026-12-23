package frontend

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The Withings model page of the Admin section: how Withings turns what its scale measures into body
// composition, month by month. It is about the scale's own numbers; DEXA scans play no part in it.
// The frontend only lays out what the backend fitted (pkg/backend/main/withings_model.go).

func (s *Frontend) withingsModelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/withings-model", s.admin(s.withingsModelPage))
	mux.HandleFunc("GET /admin/withings-versions", s.admin(s.withingsVersionsPage)) // hidden: not linked
	mux.HandleFunc("POST /admin/withings-model/refit", s.admin(s.withingsModelRefit))
}

// wmCell is one value of the table; Step marks one that moved beyond its noise since the month before.
type wmCell struct {
	Text string
	Step bool
}

type wmRow struct {
	Label    string // a month, or the span of an era
	Readings int
	Cells    []wmCell
	Why      string // for an era: why it starts
	Variants string // for a month: the scales, algorithm versions and fm values of its readings
}

// wmRuleRow is one step of the chain for one scale and algorithm version, as text.
type wmRuleRow struct {
	Output, Formula, Kind string
	N                     int
	Mean, SD, P95, Max    string
	Within, HeldOut, CV   string
	Grade                 string
}

// wmCombo is the chain of one scale with one version of its algorithm.
type wmCombo struct {
	Title string
	Rules []wmRuleRow
}

// wmTable is the columns and rows of one model: the formulas of each scale and version, and per month
// the sums and ratios, the distance from the formulas and the fitted coefficients.
type wmTable struct {
	Overall string // one line about the fit over all months
	Combos  []wmCombo
	Columns []string
	Months  []wmRow
	Eras    []wmRow
	Bounds  []estimate.WithingsBoundary
}

// wmTab is one user in the row of tabs.
type wmTab struct {
	Name   string
	Active bool
}

type wmView struct {
	Page  *apiclient.WithingsModelPage
	Tabs  []wmTab
	Name  string   // the user shown; empty when there is none
	Table *wmTable // that user's model
}

// wmRatioColumns and wmResidualColumns are the names of the checks of a month; the model puts the same
// names in a month's Steps.
var (
	wmRatioColumns    = []string{"ECW / total water", "total water / weight", "FM + FFM − weight", "muscle + bone − FFM", "ECW + ICW − total water"}
	wmResidualColumns = []string{"FFM fit (kg)", "bone line (kg)", "BMR fit (kcal)", "visceral fit"}
)

// wmCoefTerms are the terms the FFM fit can have, in the order of the columns.
var wmCoefTerms = []string{"const", "ecw", "icw", "tbw", "weight"}

func wmRatioStats(r estimate.WithingsRatios) []estimate.Stat {
	return []estimate.Stat{r.ECWTBW, r.HydrationWeight, r.FatBalance, r.MuscleBalance, r.WaterBalance}
}

func wmResidualStats(r estimate.WithingsResiduals) []estimate.Stat {
	return []estimate.Stat{r.FFM, r.Bone, r.BMR, r.Visceral}
}

func wmNum(v float64, digits int) string { return strconv.FormatFloat(v, 'f', digits, 64) }

func wmStatText(s estimate.Stat, digits int) string {
	if s.N == 0 {
		return "–"
	}
	return wmNum(s.Mean, digits) + " ± " + wmNum(s.SD, digits)
}

// wmRatioDigits: the two ratios have four digits, the sums that should be zero are in kg.
func wmRatioDigits(i int) int {
	if i < 2 {
		return 4
	}
	return 3
}

// wmResidualDigits: the BMR is in kcal, with a rounding step of 1.
func wmResidualDigits(i int) int {
	if i == 2 {
		return 2
	}
	return 3
}

// wmStepDigits are the digits to show for an output with this rounding step.
func wmStepDigits(step float64) int {
	switch {
	case step >= 1:
		return 2
	case step >= 0.1:
		return 3
	}
	return 4
}

func wmPercent(v float64) string { return wmNum(v*100, 1) + " %" }

func wmOptional(v *float64, digits int) string {
	if v == nil {
		return "–"
	}
	return wmNum(*v, digits)
}

func wmRuleText(r estimate.WithingsRule) wmRuleRow {
	d := wmStepDigits(r.Step)
	kind := "exact rule"
	if r.Fitted {
		kind = "fitted line"
	}
	return wmRuleRow{
		Output: r.Output, Formula: r.Formula, Kind: kind, N: r.N,
		Mean: wmNum(r.Mean, d), SD: wmNum(r.SD, d), P95: wmNum(r.P95, d), Max: wmNum(r.Max, d),
		Within: wmPercent(r.WithinStep), HeldOut: wmOptional(r.HeldOut, d), CV: wmOptional(r.CV, d), Grade: r.Grade,
	}
}

func wmComboText(c estimate.WithingsCombination) wmCombo {
	name := strings.TrimSpace(c.Device + " " + c.Algo)
	if name == "" {
		name = "Scale and version unknown"
	}
	name += wmModeText(c.Mode)
	out := wmCombo{Title: name + " · " + strconv.Itoa(c.Readings) + " readings · " + c.First + " to " + c.Last}
	for _, r := range c.Rules {
		out.Rules = append(out.Rules, wmRuleText(r))
	}
	return out
}

func wmFitCells(f *estimate.WithingsFit, steps map[string]bool) []wmCell {
	cells := make([]wmCell, 0, 1+len(wmCoefTerms))
	if f == nil {
		for range 1 + len(wmCoefTerms) {
			cells = append(cells, wmCell{Text: "–"})
		}
		return cells
	}
	cells = append(cells, wmCell{Text: wmNum(f.ResidualSD, 3)})
	for _, term := range wmCoefTerms {
		cell := wmCell{Text: "–"}
		for i, t := range f.Terms {
			if t == term {
				cell = wmCell{Text: wmNum(f.Coef[i], 4) + " ± " + wmNum(f.SE[i], 4), Step: steps["coefficient "+term]}
			}
		}
		cells = append(cells, cell)
	}
	return cells
}

func wmColumns() []string {
	cols := append([]string{}, wmRatioColumns...)
	cols = append(cols, wmResidualColumns...)
	cols = append(cols, "residual SD (kg)")
	for _, t := range wmCoefTerms {
		cols = append(cols, "FFM: "+t)
	}
	return cols
}

// wmModeText names a fat method that is not the standard one, after the scale and version.
func wmModeText(mode string) string {
	if mode == "" {
		return ""
	}
	return ", " + fatMethodName(models.FatMethod(mode))
}

// wmVariantText lists the scales and algorithm versions of a month with their readings, and the
// values of the fm flag: "Body Scan 13.3.1.0 (12), Body Scan 13.3.0.0 (3); fm 131 standard (14), 4 athlete (1)".
func wmVariantText(vs []estimate.WithingsVariant, fm map[string]int) string {
	var parts []string
	for _, v := range vs {
		name := strings.TrimSpace(v.Device + " " + v.Algo)
		if name == "" {
			name = "unknown"
		}
		parts = append(parts, name+wmModeText(v.Mode)+" ("+strconv.Itoa(v.N)+")")
	}
	text := strings.Join(parts, ", ")
	if len(fm) > 0 {
		keys := make([]string, 0, len(fm))
		for k := range fm {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if fm[keys[i]] != fm[keys[j]] {
				return fm[keys[i]] > fm[keys[j]]
			}
			return keys[i] < keys[j]
		})
		var fms []string
		for _, k := range keys {
			n, _ := strconv.Atoi(k) // the keys are numbers
			label := strings.TrimSpace(k + " " + fatMethodName(models.FatMethodOf(n)))
			fms = append(fms, label+" ("+strconv.Itoa(fm[k])+")")
		}
		if text != "" {
			text += "; "
		}
		text += "fm " + strings.Join(fms, ", ")
	}
	return text
}

func wmMonthRow(m estimate.WithingsMonth) wmRow {
	row := wmRow{Label: m.Month, Readings: m.Readings, Variants: wmVariantText(m.Variants, m.FM)}
	steps := map[string]bool{}
	for _, st := range m.Steps {
		steps[st] = true
	}
	for i, st := range wmRatioStats(m.Ratios) {
		row.Cells = append(row.Cells, wmCell{Text: wmStatText(st, wmRatioDigits(i)), Step: steps[wmRatioColumns[i]]})
	}
	for i, st := range wmResidualStats(m.Residuals) {
		row.Cells = append(row.Cells, wmCell{Text: wmStatText(st, wmResidualDigits(i)), Step: steps[wmResidualColumns[i]]})
	}
	row.Cells = append(row.Cells, wmFitCells(m.Fit, steps)...)
	return row
}

func wmEraRow(e estimate.WithingsEra) wmRow {
	row := wmRow{Label: e.Start + " to " + e.End, Readings: e.Readings, Why: strings.Join(e.Evidence, "; ")}
	for range len(wmRatioColumns) + len(wmResidualColumns) {
		row.Cells = append(row.Cells, wmCell{Text: "–"})
	}
	row.Cells = append(row.Cells, wmFitCells(e.Fit, nil)...)
	return row
}

func wmOverallText(m estimate.WithingsModel) string {
	if m.Overall == nil {
		return "Too few readings to fit."
	}
	parts := []string{"FFM = " + wmNum(m.Overall.Coef[0], 3)}
	for i := 1; i < len(m.Overall.Terms); i++ {
		parts = append(parts, wmNum(m.Overall.Coef[i], 4)+" × "+m.Overall.Terms[i])
	}
	text := strings.Join(parts, " + ") + " (residual SD " + wmNum(m.Overall.ResidualSD, 3) + " kg, " + strconv.Itoa(m.Overall.N) + " readings)"
	for _, o := range m.Modes {
		name := "standard"
		if o.Mode != "" {
			name = fatMethodName(models.FatMethod(o.Mode))
		}
		text += "; " + strconv.Itoa(o.Readings) + " readings of the " + name + " fat method are fitted apart"
		if o.Fit != nil {
			text += " (residual SD " + wmNum(o.Fit.ResidualSD, 3) + " kg)"
		}
	}
	return text
}

func wmModelTable(m estimate.WithingsModel) wmTable {
	t := wmTable{Overall: wmOverallText(m), Columns: wmColumns(), Bounds: m.Boundaries}
	for _, c := range m.Combinations {
		t.Combos = append(t.Combos, wmComboText(c))
	}
	for _, mo := range m.Months {
		t.Months = append(t.Months, wmMonthRow(mo))
	}
	for _, e := range m.Eras {
		t.Eras = append(t.Eras, wmEraRow(e))
	}
	return t
}

func (s *Frontend) withingsModelPage(w http.ResponseWriter, r *http.Request, u models.User) {
	page, err := s.api.AdminWithingsModel(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	v := &wmView{Page: page}
	// The user in the query, or the first one.
	chosen := r.URL.Query().Get("user")
	pick := -1
	for i, pu := range page.Users {
		if pu.Username == chosen || (pick < 0 && i == 0) {
			pick = i
		}
	}
	for i, pu := range page.Users {
		v.Tabs = append(v.Tabs, wmTab{Name: pu.Username, Active: i == pick})
	}
	if pick >= 0 {
		t := wmModelTable(page.Users[pick].Model)
		v.Name, v.Table = page.Users[pick].Username, &t
	}
	s.render(w, "adminwithingsmodel.html", http.StatusOK, pageData{Title: "Withings model · DexaFix", Tab: "admin", Section: "withings-model", User: &u, Msg: flashParam(r), WithingsModel: v})
}

func (s *Frontend) withingsModelRefit(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminRefitWithingsModel(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/admin/withings-model?"+apiclient.FlashQuery(res.Message), http.StatusSeeOther)
}

// withingsVersionsPage is the hidden research page: the algorithm versions and the firmware guess of
// each model of device over all users. Nothing links to it.
func (s *Frontend) withingsVersionsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	page, err := s.api.AdminWithingsVersions(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, "adminwithingsversions.html", http.StatusOK, pageData{Title: "Withings versions · DexaFix", Tab: "admin", Section: "withings-versions", User: &u, Versions: versionViews(page.Devices, time.UTC)})
}
