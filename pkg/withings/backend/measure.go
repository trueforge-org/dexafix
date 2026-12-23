package scalebackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

// minWeightKg is the smallest weight the body service takes.
const minWeightKg = 0.1

// DeviceRef is the reference a device's readings carry in the body service ("device:<id>").
func DeviceRef(deviceID int64) string { return bodyapi.DeviceRef(deviceID) }

// groupOut is one group of an upload, mapped onto our models.
type groupOut struct {
	group   scaleproto.Group
	reading *models.ScaleReading // nil for a group without a weight
	meas    models.Measurement
}

// convert maps a group (design 6.4, "Mapping each group").
// What the body service would refuse is left out here (the raw group keeps it): a refusal would make
// the scale send the whole upload forever. ok is false for a group with nothing left to store.
func convert(sc *sessionCtx, g scaleproto.Group) (out groupOut, ok bool, err error) {
	id, err := scaleproto.ExternalID(sc.dev.ID, g.MeasTime, g.Types())
	if err != nil { // too many different types for an external id (at most 128 characters)
		return groupOut{}, false, nil
	}
	at := time.Unix(g.MeasTime, 0).UTC()
	ref := &models.DeviceRef{ID: sc.scale.MAC, Model: sc.model.Name}
	values := map[string]float64{}
	meta := map[string]models.ValueMeta{}
	var r models.ScaleReading
	hasWeight, dropped := false, false
	for _, m := range g.Measures {
		if !devicemodel.HasValue(m.Type, m.Value) {
			continue
		}
		v, err := devicemodel.MetricValue(m.Value, m.Unit)
		if err != nil {
			return groupOut{}, false, err
		}
		key, _ := models.MeasureKey(m.Type, m.Position) // a type of 1 to 65535 always has a key
		if !models.ValidMeasureValue(key, v) || (m.Type == 1 && v < minWeightKg) {
			dropped = true
			continue
		}
		values[key] = v
		if g.Algo != nil || m.Position != nil {
			meta[key] = models.ValueMeta{Algo: g.Algo, Position: m.Position}
		}
		setReading(&r, m.Type, v)
		hasWeight = hasWeight || m.Type == 1
	}
	if dropped && len(values) == 0 {
		return groupOut{}, false, nil
	}
	raw := g.Raw
	if len(raw) > models.MaxMeasurementRaw {
		raw = nil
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
		Device: ref, Raw: raw,
	}}, true, nil
}

// rosterFM is the "fm" that the roster of the scale carries for one of its people, nil when they are
// not in it or it cannot be built. An upload does not say which calculation the scale used.
func (s *Service) rosterFM(ctx context.Context, sc *sessionCtx, yowUserID int, now time.Time) *int {
	entries, _ := s.rosterEntries(ctx, sc, now) // on an error there are none
	for _, e := range entries {
		if e.ID != int64(yowUserID) {
			continue
		}
		b, _ := e.MarshalJSON() // the entry as sent, ours or copied
		var sent struct {
			FM *int `json:"fm"`
		}
		if json.Unmarshal(b, &sent) != nil || sent.FM == nil || *sent.FM < 0 {
			return nil
		}
		return sent.FM
	}
	return nil
}

// setFM records the fm on a weigh-in in which the scale calculated body composition: on every value
// of the group, as the Withings cloud does, and on the reading.
func setFM(o *groupOut, fm *int) {
	r := o.reading
	if fm == nil || r == nil || (r.FatRatioPct == nil && r.FatMassKg == nil && r.FatFreeMassKg == nil && r.MuscleMassKg == nil) {
		return
	}
	if o.meas.Meta == nil {
		o.meas.Meta = map[string]models.ValueMeta{}
	}
	for key := range o.meas.Values {
		v := o.meas.Meta[key]
		v.FM = fm
		o.meas.Meta[key] = v
	}
	if r.Meta == nil {
		r.Meta = &models.ValueMeta{}
	}
	r.Meta.FM = fm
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
	quota := "yow:groups:" + strconv.FormatInt(sc.dev.ID, 10)
	if !s.c.Limits.Allow(ctx, quota, len(batch.Groups), GroupsPerDay, 24*time.Hour) {
		return fail(m, 429, textQuota)
	}
	// Only what gets stored counts against the quota: a failed upload is sent again.
	saved := 0
	defer func() {
		s.c.Limits.Allow(context.WithoutCancel(ctx), quota, saved-len(batch.Groups), GroupsPerDay, 24*time.Hour)
	}()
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
	var fm *int // what the scale was told to calculate the owner's body fat by
	if owner != nil && m.BodyTypes {
		fm = s.rosterFM(ctx, sc, owner.slot.YOWUserID, c.now)
	}
	for _, g := range batch.Groups {
		out, ok, err := convert(sc, g)
		if err != nil {
			return fail(m, 400, scaleproto.TextInvalidMeasure)
		}
		if !ok {
			log.Warn().Int64("device", sc.dev.ID).Msg("a group of a scale holds nothing that can be stored: left out")
			continue
		}
		switch {
		case owner == nil:
			pend = append(pend, pending{out, ReasonUnsure, candidates})
		case !g.Trusted:
			pend = append(pend, pending{out, ReasonUntrusted, candidates})
		default:
			setFM(&out, fm)
			if i, dup := ub.index[out.meas.ExternalID]; dup { // the same group twice in one upload: the later wins
				ub.outs[i] = out
				continue
			}
			ub.index[out.meas.ExternalID] = len(ub.outs)
			ub.outs = append(ub.outs, out)
		}
	}
	stored, unassigned := 0, 0
	if owner != nil && len(ub.outs) > 0 {
		done, res, err := s.reconcile(ctx, owner.member.UserID, ub)
		if err != nil {
			return c.unavail(err, m)
		}
		stored, saved = len(done), len(done)
		skipped := map[string]bool{}
		for _, d := range res.SkippedDays {
			skipped[d] = true
		}
		loc := userLocation(owner.member.Timezone)
		for _, o := range done {
			if o.reading != nil && skipped[o.reading.MeasuredAt.In(loc).Format("2006-01-02")] {
				pend = append(pend, pending{o, ReasonDayTaken, candidates})
				stored--
				saved--
			}
		}
		if res.Imported+res.Updated > 0 {
			s.RefreshReference(ctx, sc.dev.ID, owner.slot.YOWUserID, owner.member.UserID)
		}
	}
	for _, p := range pend {
		err := s.c.Readings.Unattributed(ctx, sc.dev.ID, unattributedInput(p), p.candidates)
		if errors.Is(err, ErrRejected) {
			log.Warn().Err(err).Int64("device", sc.dev.ID).Msg("a group of a scale was refused: left out")
			continue
		}
		if err != nil {
			return c.unavail(err, m)
		}
		unassigned++
		saved++
	}
	if err := s.c.Members.Touch(ctx, sc.dev.ID, nil, c.now); err != nil {
		log.Warn().Err(err).Int64("device", sc.dev.ID).Msg("could not record that a scale was heard from")
	}
	s.c.Audit.Record(ctx, Event{Action: AuditUpload, DeviceID: sc.dev.ID, Addr: c.req.ClientAddr,
		Detail: fmt.Sprintf("groups=%d stored=%d unassigned=%d", len(batch.Groups), stored, unassigned)})
	return answer(m, scaleproto.MeasureReply(m, c.now.Unix()))
}

// reconcile stores the groups of one user and returns those that were taken. When the body service
// refuses the content, they are tried one by one, so that one bad group does not lose the others.
func (s *Service) reconcile(ctx context.Context, userID int64, ub *userBatch) (done []groupOut, res bodyapi.ImportResult, err error) {
	send := func(outs []groupOut) (bodyapi.ImportResult, error) {
		req := ub.req
		for _, o := range outs {
			if o.reading != nil {
				req.Fetched = append(req.Fetched, *o.reading)
			}
			req.Measurements = append(req.Measurements, o.meas)
		}
		return s.c.Readings.Reconcile(ctx, userID, req)
	}
	res, err = send(ub.outs)
	if !errors.Is(err, ErrRejected) {
		return ub.outs, res, err
	}
	res = bodyapi.ImportResult{}
	for _, o := range ub.outs {
		one, err := send([]groupOut{o})
		if errors.Is(err, ErrRejected) {
			log.Warn().Err(err).Msg("a group of a scale was refused: left out")
			continue
		}
		if err != nil {
			return nil, res, err
		}
		done = append(done, o)
		res.Imported += one.Imported
		res.Updated += one.Updated
		res.SkippedDays = append(res.SkippedDays, one.SkippedDays...)
	}
	return done, res, nil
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
