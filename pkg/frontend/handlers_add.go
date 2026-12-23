package frontend

import (
	"net/http"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// addPage is the overview of Add data: what can be typed in, the connections and the scales that
// send by themselves.
func (s *Frontend) addPage(w http.ResponseWriter, r *http.Request, u models.User) {
	pg, err := s.api.SettingsPage(r.Context(), u.ID, "")
	if err != nil {
		s.fail(w, err)
		return
	}
	data := pageData{
		Title: u.DisplayName() + " · add data", Tab: "add", User: &u, Msg: flashParam(r),
		Withings: pg.Withings, StrengthLevel: pg.StrengthLevel,
	}
	// The dates and the scales are extras: when they cannot be had, as with the body service down,
	// the page still shows, so that a connection can be managed.
	const unknown = "not available right now"
	if scans, err := s.api.DexaScans(r.Context(), u.ID); err != nil {
		log.Warn().Err(err).Msg("add data: could not list the scans")
		data.LastScan = unknown
	} else {
		var newest time.Time
		for i := range scans {
			if scans[i].MeasuredAt.After(newest) {
				newest = scans[i].MeasuredAt
			}
		}
		if !newest.IsZero() {
			data.LastScan = newest.Format(dateLayout) // a scan has a date, not a moment
		}
	}
	if readings, err := s.api.ScalePage(r.Context(), u.ID, ""); err != nil {
		log.Warn().Err(err).Msg("add data: could not list the readings")
		data.LastReading = unknown
	} else if len(readings.Readings) > 0 { // newest first
		data.LastReading = readings.Readings[0].MeasuredAt.In(u.Location()).Format(dateLayout)
	}
	if devices, err := s.api.Devices(r.Context(), u.ID); err != nil {
		log.Warn().Err(err).Msg("add data: could not list the scales")
	} else {
		data.SendingScales = devices.Devices
	}
	s.render(w, "add.html", http.StatusOK, data)
}
