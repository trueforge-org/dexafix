package mainbackend

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
)

func (s *Backend) yowObserveScale(ctx context.Context, finderID int64, o bridgebackend.Observation) {
	at := time.Now().UTC()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.yow.stores.AddScaleObservation(ctx, yowstore.ScaleObservation{
		FinderID: &finderID, ObservedAt: at, Model: o.Model, Name: o.Name, MAC: o.MAC, Secret: o.Secret,
		Firmware: o.Firmware, Hardware: o.Hardware, Bootloader: o.Bootloader, Rescue: o.Rescue,
		Transport: o.Transport, Supported: o.Supported,
	}); err != nil {
		// Driver errors may quote row values. Never log any of the device data.
		log.Error().Msg("could not record the scale observation")
	}
}

func (s *Backend) yowAdminScaleObservations(w http.ResponseWriter, r *http.Request, _ models.User) {
	var before int64
	if raw := r.URL.Query().Get("before"); raw != "" {
		var err error
		before, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || before <= 0 {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Invalid scale observations page.")
			return
		}
	}
	rows, next, err := s.yow.stores.ScaleObservations(r.Context(), before)
	if err != nil {
		log.Error().Msg("could not read scale observations")
		internalFail(w, http.StatusInternalServerError, apiclient.CodeInternal, "internal error")
		return
	}
	out := apiclient.YOWScaleObservationsPage{Rows: make([]apiclient.YOWScaleObservation, 0, len(rows)), Next: next}
	for _, row := range rows {
		out.Rows = append(out.Rows, apiclient.YOWScaleObservation{
			ObservedAt: row.ObservedAt.Unix(), Finder: row.Finder,
			Model: row.Model, Name: row.Name, MAC: row.MAC, Secret: row.Secret,
			Firmware: row.Firmware, Hardware: row.Hardware, Bootloader: row.Bootloader, Rescue: row.Rescue,
			Transport: row.Transport, Supported: row.Supported,
		})
	}
	internalJSON(w, http.StatusOK, out)
}
