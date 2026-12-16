package mainbackend

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Internal endpoints for the DEXA scan and scale reading pages.

func (s *Backend) internalMeasureRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}"
	mux.HandleFunc("GET "+p+"/pages/dexa", s.internalUser(s.internalDexaList))
	mux.HandleFunc("POST "+p+"/dexa", s.internalUser(s.internalDexaCreate))
	mux.HandleFunc("DELETE "+p+"/dexa/{item}", s.internalUser(s.internalDexaDelete))
	mux.HandleFunc("GET "+p+"/pages/scale", s.internalUser(s.internalScaleList))
	mux.HandleFunc("POST "+p+"/scale", s.internalUser(s.internalScaleCreate))
	mux.HandleFunc("DELETE "+p+"/scale/{item}", s.internalUser(s.internalScaleDelete))
	mux.HandleFunc("GET "+p+"/pages/measurements/{kind}", s.internalUser(s.internalMeasurementList))
	mux.HandleFunc("GET "+p+"/pages/sections/{section}", s.internalUser(s.internalSectionList))
	mux.HandleFunc("GET "+p+"/pages/points", s.internalUser(s.internalPoints))
	mux.HandleFunc("DELETE "+p+"/measurements/{item}", s.internalUser(s.internalMeasurementDelete))
}

func internalItemID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return 0, false
	}
	return id, true
}

func (s *Backend) internalDexaList(w http.ResponseWriter, r *http.Request, u models.User) {
	scans, _, err := s.body.Scans(r.Context(), u, bodyapi.Page{})
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, orEmpty(scans))
}

func (s *Backend) internalDexaCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	var sc models.DexaScan
	if !internalDecode(w, r, &sc) {
		return
	}
	sc.ID, sc.UserID = 0, u.ID
	err := validDexaScan(&sc)
	if err == nil {
		err = checkScanTime(&sc, u.Location())
	}
	if err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, err.Error())
		return
	}
	if err := s.body.CreateScan(r.Context(), u, &sc); err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusNoContent, nil)
}

func (s *Backend) internalDexaDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := internalItemID(w, r)
	if !ok {
		return
	}
	if err := s.body.DeleteScan(r.Context(), u, id); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditScanDeleted, "")
	internalJSON(w, http.StatusNoContent, nil)
}

func (s *Backend) internalScaleList(w http.ResponseWriter, r *http.Request, u models.User) {
	p := bodyapi.Page{Limit: scalePageSize}
	if raw := r.URL.Query().Get("before"); raw != "" {
		if _, err := store.ParseCursor(raw); err != nil {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid page")
			return
		}
		p.Before = raw
	}
	readings, next, err := s.body.Readings(r.Context(), u, p)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, apiclient.ScalePage{Readings: orEmpty(readings), Next: next})
}

func (s *Backend) internalScaleCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	var rd models.ScaleReading
	if !internalDecode(w, r, &rd) {
		return
	}
	rd.ID, rd.UserID, rd.Source, rd.ExternalID = 0, u.ID, models.SourceManual, nil
	if err := validScaleReading(&rd); err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, err.Error())
		return
	}
	if _, err := s.body.UpsertReadings(r.Context(), u, []models.ScaleReading{rd}); err != nil {
		internalError(w, err)
		return
	}
	s.pushStrengthLevelAfterScale(r.Context(), u)
	internalJSON(w, http.StatusNoContent, nil)
}

func (s *Backend) internalScaleDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := internalItemID(w, r)
	if !ok {
		return
	}
	if err := s.body.DeleteReading(r.Context(), u, id); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditReadingDeleted, "")
	s.pushStrengthLevelAfterScale(r.Context(), u)
	internalJSON(w, http.StatusNoContent, nil)
}

// The pages of the measurements that a scale does not make have a kind each; scale readings have
// their own page. The kind "other" (everything else Withings sent) is only listed for a user who
// has the Withings details allowed and switched on, and is not found for anyone else. It leaves out
// the measurements whose values are all shown by a section of the Heart or General page.
func (s *Backend) internalMeasurementList(w http.ResponseWriter, r *http.Request, u models.User) {
	kind := r.PathValue("kind")
	details := u.WithingsVerboseAllowed && u.WithingsVerbose
	if kind != models.KindBloodPressure && kind != models.KindTemperature && (kind != models.KindOther || !details) {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	p := bodyapi.Page{Limit: scalePageSize, Kind: kind}
	if kind == models.KindOther { // what a section of the Heart or General page shows is not "other"
		p.Without = models.SectionKeys()
	}
	if raw := r.URL.Query().Get("before"); raw != "" {
		if _, err := store.ParseCursor(raw); err != nil {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid page")
			return
		}
		p.Before = raw
	}
	ms, next, err := s.body.Measurements(r.Context(), u, p)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, apiclient.MeasurementPage{Measurements: orEmpty(ms), Next: next})
}

// internalSectionList lists the measurements of one section of the Heart and General pages: those
// that have one of the section's values, whatever their kind. It is open to the user, like the
// pages of blood pressure and temperature before it.
func (s *Backend) internalSectionList(w http.ResponseWriter, r *http.Request, u models.User) {
	keys, ok := models.MeasurementSections[r.PathValue("section")]
	if !ok {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	p := bodyapi.Page{Limit: scalePageSize, Keys: keys, WithoutKinds: models.SectionWithoutKinds[r.PathValue("section")]}
	if raw := r.URL.Query().Get("before"); raw != "" {
		if _, err := store.ParseCursor(raw); err != nil {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid page")
			return
		}
		p.Before = raw
	}
	ms, next, err := s.body.Measurements(r.Context(), u, p)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, apiclient.MeasurementPage{Measurements: orEmpty(ms), Next: next})
}

// internalPoints returns the values over time of every key of some sections, for the charts. The
// sections are named by the page, never the keys, so a request can only ask for what a page shows.
func (s *Backend) internalPoints(w http.ResponseWriter, r *http.Request, u models.User) {
	var keys []string
	for _, name := range strings.Split(r.URL.Query().Get("sections"), ",") {
		sec, ok := models.MeasurementSections[name]
		if !ok {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "unknown section")
			return
		}
		for _, k := range sec {
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	pts, err := s.body.Points(r.Context(), u, keys, time.Time{})
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]apiclient.ChartPoint, 0, len(pts))
	for _, p := range pts {
		out = append(out, apiclient.ChartPoint{T: p.T, Key: p.Key, V: p.V})
	}
	internalJSON(w, http.StatusOK, map[string]any{"points": out})
}

func (s *Backend) internalMeasurementDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := internalItemID(w, r)
	if !ok {
		return
	}
	if err := s.body.DeleteMeasurement(r.Context(), u, id); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditMeasurementDeleted, "")
	internalJSON(w, http.StatusNoContent, nil)
}
