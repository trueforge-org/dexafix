package scalebackend

import (
	"fmt"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"
	scaleapi "github.com/trueforge-org/dexafix/pkg/yow/scale/api"
	scaleproto "github.com/trueforge-org/dexafix/pkg/yow/scale/proto"
)

// DeviceRef is the reference a device's readings carry in the body service ("device:<id>").
func DeviceRef(deviceID int64) string { return "device:" + strconv.FormatInt(deviceID, 10) }

// groupOut is one group of an upload, mapped onto our models.
type groupOut struct {
	group   scaleproto.Group
	reading *models.ScaleReading // nil for a group without a weight
	meas    models.Measurement
}

// convert maps a group (design 6.4, "Mapping each group").
func convert(sc *sessionCtx, g scaleproto.Group) (groupOut, error) {
	id, err := scaleproto.ExternalID(sc.dev.ID, g.MeasTime, g.Types())
	if err != nil {
		return groupOut{}, err
	}
	at := time.Unix(g.MeasTime, 0).UTC()
	ref := &models.DeviceRef{ID: sc.scale.MAC, Model: sc.model.Name}
	values := map[string]float64{}
	meta := map[string]models.ValueMeta{}
	var r models.ScaleReading
	hasWeight := g.Weight != nil
	for _, m := range g.Measures {
		if !yowcommon.HasValue(m.Type, m.Value) {
			continue
		}
		v, err := yowcommon.MetricValue(m.Value, m.Unit)
		if err != nil {
			return groupOut{}, err
		}
		key, _ := models.MeasureKey(m.Type, m.Position) // a type of 1 to 65535 always has a key
		values[key] = v
		if g.Algo != nil || m.Position != nil {
			meta[key] = models.ValueMeta{Algo: g.Algo, Position: m.Position}
		}
		if hasWeight {
			setReading(&r, m.Type, v)
		}
	}
	method := models.MethodDevice
	var reading *models.ScaleReading
	if hasWeight {
		method = models.MethodScale
		e := id
		r.MeasuredAt, r.Source, r.Method, r.ExternalID, r.Device = at, models.SourceYOW, models.MethodScale, &e, ref
		if g.Algo != nil {
			r.Meta = &models.ValueMeta{Algo: g.Algo}
		}
		reading = &r
	}
	if len(meta) == 0 {
		meta = nil
	}
	return groupOut{group: g, reading: reading, meas: models.Measurement{
		MeasuredAt: at, Source: models.SourceYOW, Method: method, ExternalID: id, Values: values, Meta: meta,
		Device: ref, Raw: g.Raw,
	}}, nil
}

// setReading puts a value of a weigh-in into the field of the scale reading it belongs to.
func setReading(r *models.ScaleReading, typ int, v float64) {
	switch typ {
	case 1:
		r.WeightKg = &v
	case 5:
		r.FatFreeMassKg = &v
	case 6:
		r.FatRatioPct = &v
	case 8:
		r.FatMassKg = &v
	case 76:
		r.MuscleMassKg = &v
	case 77:
		r.HydrationKg = &v
	case 88:
		r.BoneMassKg = &v
	case 170:
		r.VisceralFatIndex = &v
	}
}

// pending is a group that nobody owns yet.
type pending struct {
	out        groupOut
	reason     string
	candidates []int64
}

// userBatch is what one known user gets from an upload.
type userBatch struct {
	slot  activeSlot
	outs  []groupOut
	req   bodyapi.ReconcileRequest
	index map[string]int
}

// measure is /measure action=batchstore (design 6.4).
//
// yow:mirror server/ts/scale_api.ts#measure
func (c *call) measure(sc *sessionCtx, f scaleproto.Form) scaleapi.ScaleCallResponse {
	s := c.s
	ctx := c.ctx
	m := sc.model
	batch, err := scaleproto.ParseMeasure(f, c.now)
	if err != nil {
		log.Debug().Int64("device", sc.dev.ID).Str("reason", scaleproto.Reason(err)).Msg("a scale upload was refused")
		return fail(m, 400, scaleproto.TextInvalidMeasure)
	}
	if batch.MAC != sc.scale.MAC {
		return fail(m, 403, scaleproto.TextInvalidSession)
	}
	if !s.c.Limits.Allow(ctx, "yow:groups:"+strconv.FormatInt(sc.dev.ID, 10), len(batch.Groups), GroupsPerDay, 24*time.Hour) {
		return fail(m, 429, textQuota)
	}
	// The body service must be there before anything is stored, so that the scale keeps the reading
	// and sends it again (design 19).
	if err := s.c.Readings.Healthy(ctx); err != nil {
		return c.unavail(err, m)
	}
	active, err := s.activeSlots(ctx, sc.dev.ID)
	if err != nil {
		return c.unavail(err, m)
	}
	// Who stood on the scale: exactly one userid that maps to an active slot.
	var named []activeSlot
	for _, id := range batch.Candidates {
		for _, a := range active {
			if int64(a.slot.YOWUserID) == id {
				named = append(named, a)
			}
		}
	}
	var candidates []int64
	for _, a := range named {
		candidates = append(candidates, a.member.UserID)
	}
	var owner *activeSlot
	if len(batch.Candidates) == 1 && len(named) == 1 {
		owner = &named[0]
	}

	var pend []pending
	ub := &userBatch{}
	if owner != nil {
		ub.slot = *owner
		ub.req = bodyapi.ReconcileRequest{
			Source: models.SourceYOW, DeviceRef: DeviceRef(sc.dev.ID),
			Devices: []models.Device{{Source: models.SourceYOW, ExternalID: sc.scale.MAC, Type: "scale", Model: m.Name,
				Firmware: strconv.Itoa(sc.scale.FirmwareVersion)}},
		}
		ub.index = map[string]int{}
	}
	for _, g := range batch.Groups {
		out, err := convert(sc, g)
		if err != nil {
			return fail(m, 400, scaleproto.TextInvalidMeasure)
		}
		switch {
		case owner == nil:
			pend = append(pend, pending{out, ReasonUnsure, candidates})
		case !g.Trusted:
			pend = append(pend, pending{out, ReasonUntrusted, candidates})
		default:
			if i, dup := ub.index[out.meas.ExternalID]; dup { // the same group twice in one upload: the later wins
				ub.outs[i] = out
				continue
			}
			ub.index[out.meas.ExternalID] = len(ub.outs)
			ub.outs = append(ub.outs, out)
		}
	}
	stored := 0
	if owner != nil && len(ub.outs) > 0 {
		for _, o := range ub.outs {
			if o.reading != nil {
				ub.req.Fetched = append(ub.req.Fetched, *o.reading)
			}
			ub.req.Measurements = append(ub.req.Measurements, o.meas)
		}
		res, err := s.c.Readings.Reconcile(ctx, owner.member.UserID, ub.req)
		if err != nil {
			return c.unavail(err, m)
		}
		stored = len(ub.outs)
		skipped := map[string]bool{}
		for _, d := range res.SkippedDays {
			skipped[d] = true
		}
		loc := userLocation(owner.member.Timezone)
		for _, o := range ub.outs {
			if o.reading != nil && skipped[o.reading.MeasuredAt.In(loc).Format("2006-01-02")] {
				pend = append(pend, pending{o, ReasonDayTaken, candidates})
				stored--
			}
		}
		if res.Imported+res.Updated > 0 {
			s.RefreshReference(ctx, sc.dev.ID, owner.slot.YOWUserID, owner.member.UserID)
		}
	}
	for _, p := range pend {
		if err := s.c.Readings.Unattributed(ctx, sc.dev.ID, unattributedInput(p), p.candidates); err != nil {
			return c.unavail(err, m)
		}
	}
	if err := s.c.Members.Touch(ctx, sc.dev.ID, nil, c.now); err != nil {
		log.Warn().Err(err).Int64("device", sc.dev.ID).Msg("could not record that a scale was heard from")
	}
	s.c.Audit.Record(ctx, Event{Action: AuditUpload, DeviceID: sc.dev.ID, Addr: c.req.ClientAddr,
		Detail: fmt.Sprintf("groups=%d stored=%d unassigned=%d", len(batch.Groups), stored, len(pend))})
	return answer(m, scaleproto.MeasureReply(m, c.now.Unix()))
}

func unattributedInput(p pending) bodyapi.UnattributedInput {
	g := models.UnattributedGroup{Reading: p.out.reading, Measurements: []models.Measurement{p.out.meas}, Reason: p.reason}
	return bodyapi.UnattributedInput{MeasuredAt: p.out.meas.MeasuredAt, UntrustedTime: !p.out.group.Trusted, Group: g}
}

// userLocation is the zone of a user, UTC when it is empty or unknown.
func userLocation(zone string) *time.Location {
	if loc, err := time.LoadLocation(zone); err == nil {
		return loc
	}
	return time.UTC
}
