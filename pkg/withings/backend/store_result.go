package scalebackend

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// ecgBaseID is the id a group's measurement and series are known by (without the "ecg:" prefix the
// measurement's external id carries): stable for the life of a staged result, so a retry of /measure
// or a later /v2/signal names the same rows.
func ecgBaseID(deviceID, resultID int64) string {
	return fmt.Sprintf("%d:%d", deviceID, resultID)
}

// storeResult is /measure action=store (design 6.4 and 22): an ECG classification result. The
// attribution (whether it belongs to one person, or stays with the device for somebody to claim) is
// decided once, the first time this (device, claimed user, measurement time) tuple is accepted, and
// frozen in yow_ecg_results; a retry of the same tuple reuses it, whatever the roster now looks
// like, and redoes the write to the body service so a resend that failed last time can still land.
func (c *call) storeResult(sc *sessionCtx, f scaleproto.Form) scaleapi.ScaleCallResponse {
	s, ctx, m := c.s, c.ctx, sc.model
	r, err := scaleproto.ParseStore(f, c.now)
	if err != nil {
		log.Debug().Int64("device", sc.dev.ID).Str("reason", scaleproto.Reason(err)).Msg("a scale upload was refused")
		return fail(m, 400, scaleproto.TextInvalidMeasure)
	}
	values := make(map[string]float64, len(r.Measures))
	for _, measure := range r.Measures {
		key, _ := models.MeasureKey(measure.Type, measure.Position)
		value, _ := devicemodel.MetricValue(measure.Value, measure.Unit)
		if _, duplicate := values[key]; duplicate || !models.ValidMeasureValue(key, value) {
			return fail(m, 400, scaleproto.TextInvalidMeasure)
		}
		values[key] = value
	}
	if len(r.Raw) > models.MaxMeasurementRaw {
		return fail(m, 400, scaleproto.TextInvalidMeasure)
	}
	active, err := s.activeSlots(ctx, sc.dev.ID)
	if err != nil {
		return c.unavail(err, m)
	}
	var named []activeSlot
	var candidates []int64
	for _, a := range active {
		if int64(a.slot.YOWUserID) == r.UserID {
			named = append(named, a)
			candidates = append(candidates, a.member.UserID)
		}
	}
	in := yowstore.ECGResult{DeviceID: sc.dev.ID, ClaimedUserID: r.UserID, MeasTime: r.MeasTime,
		UntrustedTime: !r.Trusted, Values: values, Raw: r.Raw}
	if len(named) == 1 && r.Trusted {
		in.ResolvedUserID = named[0].member.UserID
	} else {
		in.Reason = ReasonUnsure
		if !r.Trusted {
			in.Reason = ReasonUntrusted
		}
		in.Candidates = candidates
	}
	staged, created, err := s.c.Store.StageECGResult(ctx, in)
	if err != nil {
		return c.unavail(err, m)
	}
	quota := "yow:groups:" + strconv.FormatInt(sc.dev.ID, 10)
	if created && !s.c.Limits.Allow(ctx, quota, 1, GroupsPerDay, 24*time.Hour) {
		// The quota decides only for a genuinely new recording: undoing the row lets the next retry
		// of the same tuple start over, instead of a stale accepted-but-uncharged row staying around.
		if derr := s.c.Store.DeleteECGResult(ctx, sc.dev.ID, staged.ID); derr != nil {
			log.Warn().Err(derr).Int64("device", sc.dev.ID).Msg("could not undo a staged ECG result refused for quota")
		}
		return fail(m, 429, textQuota)
	}
	saved := false
	if created {
		defer func() {
			if !saved {
				s.c.Limits.Allow(context.WithoutCancel(ctx), quota, -1, GroupsPerDay, 24*time.Hour)
			}
		}()
	}
	at := time.Unix(staged.MeasTime, 0).UTC()
	measurement := models.Measurement{MeasuredAt: at, Source: models.SourceYOW, Method: models.MethodDevice,
		Kind: models.MeasurementKind(staged.Values), ExternalID: "ecg:" + ecgBaseID(sc.dev.ID, staged.ID),
		Values: staged.Values, Device: &models.DeviceRef{ID: sc.scale.MAC, Model: m.Name}, Raw: staged.Raw}
	stored, unassigned := 0, 0
	if staged.ResolvedUserID == 0 {
		in := bodyapi.UnattributedInput{MeasuredAt: at, UntrustedTime: staged.UntrustedTime,
			Group: models.UnattributedGroup{Measurements: []models.Measurement{measurement}, Reason: staged.Reason}}
		if err := s.c.Readings.Unattributed(ctx, sc.dev.ID, in, staged.Candidates); err != nil {
			return c.unavail(err, m)
		}
		unassigned = 1
	} else {
		req := bodyapi.ReconcileRequest{Source: models.SourceYOW, DeviceRef: DeviceRef(sc.dev.ID), Measurements: []models.Measurement{measurement},
			Devices: []models.Device{{Source: models.SourceYOW, ExternalID: sc.scale.MAC, Type: "scale", Model: m.Name, Firmware: strconv.Itoa(sc.scale.FirmwareVersion)}}}
		if _, err := s.c.Readings.Reconcile(ctx, staged.ResolvedUserID, req); err != nil {
			return c.unavail(err, m)
		}
		stored = 1
	}
	saved = true
	if err := s.c.Members.Touch(ctx, sc.dev.ID, nil, c.now); err != nil {
		log.Warn().Err(err).Int64("device", sc.dev.ID).Msg("could not record that a scale was heard from")
	}
	s.c.Audit.Record(ctx, Event{Action: AuditUpload, DeviceID: sc.dev.ID, Addr: c.req.ClientAddr, Detail: fmt.Sprintf("groups=1 stored=%d unassigned=%d", stored, unassigned)})
	return answer(m, scaleproto.StoreReply(m, staged.ID))
}
