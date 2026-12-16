package mainbackend

import (
	"net/http"
	"slices"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Internal endpoints for the ECG recordings and the heart rate through a day: runs of samples that
// the body service keeps as series.

// ecgPageSize is how many ECG recordings one page lists.
const ecgPageSize = 20

// maxHeartDays bounds the days with intraday heart rate that one answer names.
const maxHeartDays = 4000

func (s *Backend) internalSeriesRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}"
	mux.HandleFunc("GET "+p+"/pages/ecg", s.internalUser(s.internalECGList))
	mux.HandleFunc("GET "+p+"/pages/ecg/{item}", s.internalUser(s.internalECGGet))
	mux.HandleFunc("DELETE "+p+"/ecg/{item}", s.internalUser(s.internalECGDelete))
	mux.HandleFunc("GET "+p+"/pages/heart-day", s.internalUser(s.internalHeartDay))
}

// internalECGList lists one page of the user's ECG recordings, newest first, without the signal.
func (s *Backend) internalECGList(w http.ResponseWriter, r *http.Request, u models.User) {
	p := bodyapi.Page{Limit: ecgPageSize, Kind: models.SeriesECG}
	if raw := r.URL.Query().Get("before"); raw != "" {
		if _, err := store.ParseCursor(raw); err != nil {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid page")
			return
		}
		p.Before = raw
	}
	ss, next, err := s.body.Series(r.Context(), u, p)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, apiclient.SeriesPage{Series: orEmpty(ss), Next: next})
}

// internalECGGet returns one ECG recording with its signal.
func (s *Backend) internalECGGet(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := internalItemID(w, r)
	if !ok {
		return
	}
	x, err := s.body.GetSeries(r.Context(), u, id)
	if err != nil {
		internalError(w, err)
		return
	}
	if x.Kind != models.SeriesECG { // the number is the user's, but it is no recording
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	internalJSON(w, http.StatusOK, x)
}

func (s *Backend) internalECGDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := internalItemID(w, r)
	if !ok {
		return
	}
	x, err := s.body.GetSeries(r.Context(), u, id)
	if err != nil {
		internalError(w, err)
		return
	}
	if x.Kind != models.SeriesECG {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	if err := s.body.DeleteSeries(r.Context(), u, id); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditMeasurementDeleted, "ecg")
	internalJSON(w, http.StatusNoContent, nil)
}

// internalHeartDay returns the heart rate through one day (the newest day with data when none is
// named) and the days that have any, oldest first, for the date picker.
func (s *Backend) internalHeartDay(w http.ResponseWriter, r *http.Request, u models.User) {
	days, err := s.body.SeriesIDs(r.Context(), u, providerWithings, models.SeriesHRIntraday)
	if err != nil {
		internalError(w, err)
		return
	}
	slices.Sort(days)
	if len(days) > maxHeartDays {
		days = days[len(days)-maxHeartDays:]
	}
	out := apiclient.HeartDay{Days: orEmpty(days)}
	day := r.URL.Query().Get("day")
	switch {
	case day == "" && len(days) > 0:
		day = days[len(days)-1]
	case day != "":
		if _, err := time.Parse(dateLayout, day); err != nil {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid day")
			return
		}
	}
	out.Day = day
	if day != "" && slices.Contains(days, day) {
		start, err := time.ParseInLocation(dateLayout, day, userLocation(u.Timezone))
		if err != nil {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid day")
			return
		}
		// The series sits at the start of its day in the zone the import used; look around it.
		near, _, err := s.body.Series(r.Context(), u, bodyapi.Page{Kind: models.SeriesHRIntraday, Since: start.Add(-14 * time.Hour), Until: start.Add(14 * time.Hour), Limit: 10})
		if err != nil {
			internalError(w, err)
			return
		}
		for _, x := range near {
			if x.ExternalID != day {
				continue
			}
			full, err := s.body.GetSeries(r.Context(), u, x.ID)
			if err != nil {
				internalError(w, err)
				return
			}
			out.Series = &full
			break
		}
	}
	internalJSON(w, http.StatusOK, out)
}
