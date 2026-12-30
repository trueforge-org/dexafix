package bodybackend

import (
	"fmt"
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// maxSeries is the most series one import may carry: a year of intraday heart rate and every ECG a
// person is likely to have taken, with room to spare.
const maxSeries = 2000

// validSeries checks a series a source sent: it belongs to the source of the import, has a known
// kind and id, a time that could be real and a sane number of finite samples.
func validSeries(x *models.Series, source string) error {
	if x.Source != source || x.ExternalID == "" || len(x.ExternalID) > maxDeviceText {
		return fmt.Errorf("a series needs the source of the import and an id of at most %d characters", maxDeviceText)
	}
	if !models.ValidSeriesKind(x.Kind) {
		return fmt.Errorf("unknown kind %q", x.Kind)
	}
	if err := checkMeasuredAt(x.MeasuredAt); err != nil {
		return err
	}
	if x.Channel < 0 || x.Channel > models.MaxSeriesChannels {
		return fmt.Errorf("channel must be between 0 and %d", models.MaxSeriesChannels)
	}
	if err := checkDevice(x.Device); err != nil {
		return err
	}
	switch x.Kind {
	case models.SeriesECG:
		if len(x.Samples) == 0 || len(x.Samples) > models.MaxECGSamples || len(x.Points) > 0 {
			return fmt.Errorf("an ECG holds between 1 and %d samples", models.MaxECGSamples)
		}
		if x.SamplingHz <= 0 || x.SamplingHz > 10000 {
			return fmt.Errorf("sampling_hz must be between 0 and 10000")
		}
		for _, v := range x.Samples {
			if !models.SeriesSampleOK(v) {
				return fmt.Errorf("a sample is out of range")
			}
		}
	case models.SeriesHRIntraday:
		if len(x.Points) == 0 || len(x.Points) > models.MaxIntradayPoints || len(x.Samples) > 0 {
			return fmt.Errorf("an intraday series holds between 1 and %d points", models.MaxIntradayPoints)
		}
		for _, p := range x.Points {
			if p.V < 0 || p.V > 400 || p.T < earliestMeasurement.Unix() {
				return fmt.Errorf("a point is out of range")
			}
		}
	}
	if len(x.Values) > 4 {
		return fmt.Errorf("a series holds at most 4 values")
	}
	for key, v := range x.Values {
		if (key != "ecg_afib_class" && key != "ecg_heart_rate_bpm") || !models.ValidMeasureValue(key, v) {
			return fmt.Errorf("unknown or out of range value %q", key)
		}
	}
	if x.WearPosition != nil && (*x.WearPosition < 0 || *x.WearPosition > maxMetaNumber) {
		return fmt.Errorf("wear_position is out of range")
	}
	return nil
}

func (s *Service) listSeries(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	f, ok := listFilter(w, r)
	if !ok {
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "" && !models.ValidSeriesKind(kind) {
		fail(w, bodyapi.CodeInvalid, "invalid kind")
		return
	}
	ss, next, err := s.store.ListSeriesPage(r.Context(), c.Subject, kind, f)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(ss), "next": nextString(next)})
}

// seriesIDs lists the external ids of the user's series of one source and kind, so that an import
// can leave out the signals it has already fetched.
func (s *Service) seriesIDs(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	q := r.URL.Query()
	if q.Get("source") == "" || !models.ValidSeriesKind(q.Get("kind")) {
		fail(w, bodyapi.CodeInvalid, "a source and a kind are required")
		return
	}
	ids, err := s.store.SeriesExternalIDs(r.Context(), c.Subject, q.Get("source"), q.Get("kind"))
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(ids)})
}

func (s *Service) getSeries(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	x, err := s.store.GetSeries(r.Context(), c.Subject, id)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Service) deleteSeries(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteSeries(r.Context(), c.Subject, id); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
