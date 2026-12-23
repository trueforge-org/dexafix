package frontend

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

// ---- DEXA scans ----

// reportUnits are the units the form of a scan is drawn in: a report need not use the units the
// person reads in, so the page offers the others (?units=), and a form that is shown again keeps
// what it was sent in.
func reportUnits(r *http.Request, u models.User) units.Weight {
	if v := r.FormValue("units"); v != "" {
		return units.ParseWeight(v)
	}
	return weightUnit(u)
}

func (s *Frontend) dexaPage(w http.ResponseWriter, r *http.Request, u models.User, errMsg string, status int) {
	scans, err := s.api.DexaScans(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	rows := make([]row, 0, len(scans))
	shown := weightUnit(u)
	for i := range scans {
		sc := &scans[i]
		when := sc.MeasuredAt.Format(dateLayout)
		if sc.TakenAt != nil {
			when = sc.TakenAt.In(u.Location()).Format("2006-01-02 15:04")
		}
		rows = append(rows, row{ID: sc.ID, When: when, Context: scanContext(sc), Cells: cells(dexaFields, dexaTargets(sc), shown), Notes: sc.Notes})
	}
	s.render(w, "dexa.html", status, pageData{
		Title: u.DisplayName() + " · DEXA scans", Tab: "dexa", User: &u, Error: errMsg,
		Fields: fieldsIn(dexaFields, shown), Units: reportUnits(r, u), Rows: rows, Phases: models.Phases, Today: time.Now().In(u.Location()).Format(dateLayout),
	})
}

func (s *Frontend) dexaCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	scan := &models.DexaScan{UserID: u.ID}
	var err error
	if scan.MeasuredAt, err = parseWhen(r.PostFormValue("measured_at"), dateLayout, time.UTC); err == nil {
		err = parseScanTime(r.PostFormValue("taken_at"), scan, u.Location())
	}
	if err == nil {
		if err = parseScanContext(r, scan); err == nil {
			if err = parseMeasures(r, dexaFields, dexaTargets(scan)); err == nil {
				scan.Notes, err = parseNotes(r)
			}
		}
	}
	if err != nil {
		s.dexaPage(w, r, u, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err := s.api.CreateDexaScan(r.Context(), u.ID, *scan); err != nil {
		var refused *apiclient.Error
		if errors.As(err, &refused) && refused.Code == apiclient.CodeInvalid {
			s.dexaPage(w, r, u, sayLimit(refused, dexaFields, parseUnits(r), units.Centimetre), http.StatusUnprocessableEntity)
			return
		}
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, userPath(u.ID, "dexa"), http.StatusSeeOther)
}

// parseScanTime reads the optional time of day of a scan, typed in the user's time zone on the
// scan's date. An empty time leaves the scan with a date only.
func parseScanTime(raw string, scan *models.DexaScan, loc *time.Location) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	at, err := parseWhen(scan.MeasuredAt.Format(dateLayout)+"T"+raw, dateTimeLayout, loc)
	if err != nil {
		return errors.New("Enter a valid time.")
	}
	scan.TakenAt = &at
	return nil
}

// parseConditions reads the conditions of a scan or a weigh-in: fasted, loading and the phase. All
// of it is optional.
func parseConditions(r *http.Request) (fasted, loaded *bool, phase string, err error) {
	switch r.PostFormValue("fasted") {
	case "yes":
		t := true
		fasted = &t
	case "no":
		f := false
		fasted = &f
	}
	if r.PostFormValue("loaded_last_day") != "" {
		t := true
		loaded = &t
	}
	if phase = r.PostFormValue("phase"); !models.ValidPhase(phase) {
		return nil, nil, "", errors.New("Choose a phase from the list.")
	}
	return fasted, loaded, phase, nil
}

// parseScanContext reads how and where the scan was done. All of it is optional.
func parseScanContext(r *http.Request, scan *models.DexaScan) (err error) {
	scan.Facility = strings.TrimSpace(r.PostFormValue("facility"))
	scan.Scanner = strings.TrimSpace(r.PostFormValue("scanner"))
	scan.Fasted, scan.LoadedLastDay, scan.Phase, err = parseConditions(r)
	return err
}

// conditionsLine is the short text shown next to a date: the conditions of a scan or a weigh-in,
// after what the caller already has (a scanner and a facility).
func conditionsLine(parts []string, fasted, loaded *bool, phase string) string {
	if fasted != nil {
		if *fasted {
			parts = append(parts, "fasted")
		} else {
			parts = append(parts, "not fasted")
		}
	}
	if loaded != nil && *loaded {
		parts = append(parts, "exercise or carb loading")
	}
	if phase != "" {
		parts = append(parts, models.PhaseLabel(phase))
	}
	return strings.Join(parts, ", ")
}

// scanContext is the line shown next to a scan's date: scanner, facility and conditions.
func scanContext(sc *models.DexaScan) string {
	var parts []string
	for _, p := range []string{sc.Scanner, sc.Facility} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return conditionsLine(parts, sc.Fasted, sc.LoadedLastDay, sc.Phase)
}

func (s *Frontend) dexaDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := itemID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err := s.api.DeleteDexaScan(r.Context(), u.ID, id); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, userPath(u.ID, "dexa"), http.StatusSeeOther)
}

// ---- scale readings ----

func (s *Frontend) scalePage(w http.ResponseWriter, r *http.Request, u models.User, errMsg string, status int) {
	before := r.URL.Query().Get("before")
	page, err := s.api.ScalePage(r.Context(), u.ID, before)
	if err != nil {
		s.fail(w, err)
		return
	}
	pager := &pager{Paged: before != "", Next: page.Next}
	rows := make([]row, 0, len(page.Readings))
	shown := weightUnit(u)
	for i := range page.Readings {
		rd := &page.Readings[i]
		rows = append(rows, row{ID: rd.ID, When: rd.MeasuredAt.In(u.Location()).Format("2006-01-02 15:04"), Cells: cells(scaleFields, scaleTargets(rd), shown), Source: sourceName(rd.Source), Method: methodLabel(rd.Method), Athlete: rd.AthleteMode, FatMethod: readingFatMethod(rd.Meta), Context: conditionsLine(nil, rd.Fasted, rd.LoadedLastDay, rd.Phase), Notes: rd.Notes})
	}
	s.render(w, "scale.html", status, pageData{
		Title: u.DisplayName() + " · scale readings", Tab: "scale", User: &u, Error: errMsg,
		Fields: fieldsIn(scaleFields, shown), Units: shown, Rows: rows, Now: time.Now().In(u.Location()).Format(dateTimeLayout), Timezone: u.Location().String(),
		Methods: models.Methods, Phases: models.Phases, AthleteDefault: u.AthleteDefault, Pager: pager,
	})
}

// scalePageSize is how many readings the scale page shows at a time.
const scalePageSize = 100

// pager links the pages of a long list.
type pager struct {
	Next  string // cursor of the next (older) page; empty on the last page
	Paged bool   // this is not the first page
}

func (s *Frontend) scaleCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	rd := models.ScaleReading{UserID: u.ID, Source: models.SourceManual, AthleteMode: r.PostFormValue("athlete_mode") != ""}
	var err error
	if rd.MeasuredAt, err = parseWhen(r.PostFormValue("measured_at"), dateTimeLayout, u.Location()); err == nil {
		if rd.Method, err = parseMethod(r); err == nil {
			if rd.Fasted, rd.LoadedLastDay, rd.Phase, err = parseConditions(r); err == nil {
				if err = parseMeasures(r, scaleFields, scaleTargets(&rd)); err == nil {
					rd.Notes, err = parseNotes(r)
				}
			}
		}
	}
	if err != nil {
		s.scalePage(w, r, u, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err := s.api.CreateScaleReading(r.Context(), u.ID, rd); err != nil {
		var refused *apiclient.Error
		if errors.As(err, &refused) && refused.Code == apiclient.CodeInvalid {
			s.scalePage(w, r, u, sayLimit(refused, scaleFields, parseUnits(r), units.Centimetre), http.StatusUnprocessableEntity)
			return
		}
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, userPath(u.ID, "scale"), http.StatusSeeOther)
}

func (s *Frontend) scaleDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := itemID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err := s.api.DeleteScaleReading(r.Context(), u.ID, id); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, userPath(u.ID, "scale"), http.StatusSeeOther)
}
