package mainbackend

import (
	"context"
	"net/http"
	
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// yowUnsupportedCalls adapts the YOW store to the scalebackend.UnsupportedCalls port.
type yowUnsupportedCalls struct{ s *Backend }

func (u yowUnsupportedCalls) RecordUnsupportedCalls(ctx context.Context, calls []yowstore.UnsupportedCall, now time.Time, maxVerified, maxUnverified int) (int, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return u.s.yow.stores.RecordUnsupportedCalls(ctx, calls, now, maxVerified, maxUnverified)
}

func (s *Backend) yowAdminUnsupportedCalls(w http.ResponseWriter, r *http.Request, _ models.User) {
	rows, err := s.yow.stores.ListUnsupportedCalls(r.Context())
	if err != nil {
		log.Error().Msg("could not read unsupported scale calls")
		internalFail(w, http.StatusInternalServerError, apiclient.CodeInternal, "internal error")
		return
	}
	out := apiclient.YOWScaleUnsupportedCallsPage{Rows: make([]apiclient.YOWScaleUnsupportedCall, 0, len(rows))}
	for _, row := range rows {
		out.Rows = append(out.Rows, apiclient.YOWScaleUnsupportedCall{
			Path: row.Path, Action: row.Action, Method: row.Method, Status: row.Status,
			Transport: row.Transport, Model: row.Model, Firmware: row.Firmware,
			ClaimedModel: row.ClaimedModel, ClaimedFirmware: row.ClaimedFirmware,
			Detail: row.Detail, FirstSeen: row.FirstSeen.Unix(), LastSeen: row.LastSeen.Unix(),
			Count: row.Count,
		})
	}
	internalJSON(w, http.StatusOK, out)
}

// purgeUnsupportedCalls removes unsupported calls older than the YOW unsupported calls retention setting.
func (s *Backend) purgeUnsupportedCalls(ctx context.Context, now time.Time) {
	if s.yow == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	days := s.cfg().yow.unservedDays
	if days <= 0 {
		days = defaultYowUnsupportedDays
	}
	if _, err := s.yow.stores.PurgeUnsupportedCalls(ctx, now.Add(-time.Duration(days)*24*time.Hour)); err != nil && ctx.Err() == nil {
		log.Error().Err(err).Msg("purge unsupported scale calls")
	}
}
