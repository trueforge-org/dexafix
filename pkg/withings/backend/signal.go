package scalebackend

import (
	"errors"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// signalStore is /v2/signal action=store (design 6.4 and 22): the raw ECG recording that follows an
// accepted result. The grpid names the staged result the scale was given by storeResult; its
// attribution is read back frozen, never recomputed here, so the recording lands on the same person
// (or stays with the device) that the classification did. body is the request's raw bytes: never
// parsed as form pairs (it is a binary recording), only the query string (already in f) is.
func (c *call) signalStore(sc *sessionCtx, f scaleproto.Form, body []byte) scaleapi.ScaleCallResponse {
	s, ctx, m := c.s, c.ctx, sc.model
	r, err := scaleproto.ParseSignal(f, body)
	if err != nil {
		log.Debug().Int64("device", sc.dev.ID).Str("reason", scaleproto.Reason(err)).Msg("a scale ECG signal was refused")
		return fail(m, 400, scaleproto.TextInvalidMeasure)
	}
	staged, err := s.c.Store.ECGResultByGrpID(ctx, sc.dev.ID, r.GrpID)
	if errors.Is(err, yowstore.ErrNotFound) {
		return fail(m, 400, scaleproto.TextInvalidMeasure)
	}
	if err != nil {
		return c.unavail(err, m)
	}
	if !staged.SignalReceivedAt.IsZero() {
		// Already flushed once: a repeat (the device resent the call) is answered the same way
		// without writing the recording again.
		return answer(m, scaleproto.EventReply(m))
	}
	base := ecgBaseID(sc.dev.ID, staged.ID)
	at := time.Unix(staged.MeasTime, 0).UTC()
	series := make([]models.Series, len(r.Channels))
	for ch, samples := range r.Channels {
		series[ch] = models.Series{Source: models.SourceYOW, Kind: models.SeriesECG, ExternalID: base + strconv.Itoa(ch+1),
			MeasuredAt: at, SamplingHz: r.SamplingHz, Channel: ch + 1,
			Device: &models.DeviceRef{ID: sc.scale.MAC, Model: m.Name}, Samples: samples}
	}
	if staged.ResolvedUserID != 0 {
		req := bodyapi.ReconcileRequest{Source: models.SourceYOW, DeviceRef: DeviceRef(sc.dev.ID), Series: series}
		if _, err := s.c.Readings.Reconcile(ctx, staged.ResolvedUserID, req); err != nil {
			return c.unavail(err, m)
		}
	} else {
		// The unattributed group's whole document is replaced on every write (InsertUnattributed), so
		// the classification travels with the signal again: leaving it out would lose it.
		measurement := models.Measurement{MeasuredAt: at, Source: models.SourceYOW, Method: models.MethodDevice,
			Kind: models.MeasurementKind(staged.Values), ExternalID: "ecg:" + base, Values: staged.Values,
			Device: &models.DeviceRef{ID: sc.scale.MAC, Model: m.Name}, Raw: staged.Raw}
		in := bodyapi.UnattributedInput{MeasuredAt: at, UntrustedTime: staged.UntrustedTime,
			Group: models.UnattributedGroup{Measurements: []models.Measurement{measurement}, Series: series, Reason: staged.Reason}}
		if err := s.c.Readings.Unattributed(ctx, sc.dev.ID, in, staged.Candidates); err != nil {
			return c.unavail(err, m)
		}
	}
	if err := s.c.Store.MarkECGSignalReceived(ctx, sc.dev.ID, staged.ID, c.now); err != nil {
		log.Warn().Err(err).Int64("device", sc.dev.ID).Msg("could not record that an ECG signal was received")
	}
	return answer(m, scaleproto.EventReply(m))
}
