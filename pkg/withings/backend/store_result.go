package scalebackend

import (
	"context"
	"fmt"
	"hash/crc32"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

func (c *call) storeResult(sc *sessionCtx, f scaleproto.Form) scaleapi.ScaleCallResponse {
	s, ctx, m := c.s, c.ctx, sc.model
	r, err := scaleproto.ParseStore(f, c.now)
	if err != nil {
		log.Debug().Int64("device", sc.dev.ID).Str("reason", scaleproto.Reason(err)).Msg("a scale upload was refused")
		return fail(m, 400, scaleproto.TextInvalidMeasure)
	}
	quota := "yow:groups:" + strconv.FormatInt(sc.dev.ID, 10)
	if !s.c.Limits.Allow(ctx, quota, 1, GroupsPerDay, 24*time.Hour) {
		return fail(m, 429, textQuota)
	}
	saved := 0
	defer func() { s.c.Limits.Allow(context.WithoutCancel(ctx), quota, saved-1, GroupsPerDay, 24*time.Hour) }()
	if err := s.c.Readings.Healthy(ctx); err != nil {
		return c.unavail(err, m)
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
	replyUser := int64(0)
	if len(named) == 1 {
		replyUser = r.UserID
	}
	id := int64(crc32.ChecksumIEEE([]byte(fmt.Sprintf("%d:%d:%d", sc.dev.ID, replyUser, r.MeasTime)))) & 0x7fffffff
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
	at := time.Unix(r.MeasTime, 0).UTC()
	measurement := models.Measurement{MeasuredAt: at, Source: models.SourceYOW, Method: models.MethodDevice,
		Kind: models.MeasurementKind(values), ExternalID: fmt.Sprintf("ecg:%d:%d", sc.dev.ID, id),
		Values: values, Device: &models.DeviceRef{ID: sc.scale.MAC, Model: m.Name}, Raw: r.Raw}
	stored, unassigned := 0, 0
	if len(named) != 1 || !r.Trusted {
		reason := ReasonUnsure
		if !r.Trusted {
			reason = ReasonUntrusted
		}
		in := bodyapi.UnattributedInput{MeasuredAt: at, UntrustedTime: !r.Trusted,
			Group: models.UnattributedGroup{Measurements: []models.Measurement{measurement}, Reason: reason}}
		if err := s.c.Readings.Unattributed(ctx, sc.dev.ID, in, candidates); err != nil {
			return c.unavail(err, m)
		}
		unassigned = 1
	} else {
		req := bodyapi.ReconcileRequest{Source: models.SourceYOW, DeviceRef: DeviceRef(sc.dev.ID), Measurements: []models.Measurement{measurement},
			Devices: []models.Device{{Source: models.SourceYOW, ExternalID: sc.scale.MAC, Type: "scale", Model: m.Name, Firmware: strconv.Itoa(sc.scale.FirmwareVersion)}}}
		if _, err := s.c.Readings.Reconcile(ctx, named[0].member.UserID, req); err != nil {
			return c.unavail(err, m)
		}
		stored = 1
	}
	saved = 1
	if err := s.c.Members.Touch(ctx, sc.dev.ID, nil, c.now); err != nil {
		log.Warn().Err(err).Int64("device", sc.dev.ID).Msg("could not record that a scale was heard from")
	}
	s.c.Audit.Record(ctx, Event{Action: AuditUpload, DeviceID: sc.dev.ID, Addr: c.req.ClientAddr, Detail: fmt.Sprintf("groups=1 stored=%d unassigned=%d", stored, unassigned)})
	return answer(m, scaleproto.StoreReply(m, id))
}
