package matbackend

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	"strconv"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	scale "github.com/trueforge-org/dexafix/pkg/withings/backend"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// A sleeper row is consent for that wire id and interval only. Membership alone never suffices.
type consent map[int64]matstore.Sleeper

func (s *Service) consent(ctx context.Context, id int64) (consent, error) {
	_, out, err := s.sleepers(ctx, id)
	return out, err
}

// sleepers returns every sleeper row of a mat, and the consent of those who are active members.
func (s *Service) sleepers(ctx context.Context, id int64) ([]matstore.Sleeper, consent, error) {
	rows, err := s.Sleepers(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	active, err := s.Active(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	out := consent{}
	for _, row := range rows {
		if _, ok := active[row.UserID]; ok {
			out[int64(row.WireID)] = row
		}
	}
	return rows, out, nil
}

func covers(sl matstore.Sleeper, start, end time.Time) bool {
	return !start.Before(sl.ValidFrom) && (sl.ValidUntil.IsZero() || start.Before(sl.ValidUntil) && !end.After(sl.ValidUntil))
}

func (c consent) target(wire *int64, start, end time.Time, summary bool) int64 {
	if wire != nil {
		if sl, ok := c[*wire]; ok && covers(sl, start, end) {
			return sl.UserID
		}
	} else if summary {
		// A type 1 summary has no wire id. Never split one across two sleepers.
		for _, sl := range c {
			if covers(sl, start, end) {
				return sl.UserID
			}
		}
	}
	return 0
}

func minute(m p.Minute) models.SleepMinute {
	return models.SleepMinute{At: m.Time, Detail: m.Detail, Stage: m.Stage, StageBefore: m.StageBeforeRewrite, StillAwake: m.StillAwake,
		HRTenths: m.HR, RRTenths: m.RR, Snoring: m.Snoring, Gain: m.Gain, Pressure: m.Pressure, MCUTempTenths: m.MCUTemp, MicRMS: m.MicRMS,
		BreathingProb: m.BreathingProbability, AHI: m.AHI, SDNN: m.SDNN, RMSSD: m.RMSSD, AFib: m.AFib, Movement: m.Movement, HRVQuality: m.HRVQuality}
}

func record(r matapi.Request, now time.Time) (models.SleepRecord, *int64, bool) {
	var rec models.SleepRecord
	var start, end, wire *int64
	if r.Kind == p.KindSummary {
		a, err := p.ParseSummary(r.Payload, now)
		if err != nil || !a.Trusted {
			return rec, nil, false
		}
		start, end = a.StartDate, a.EndDate
		rec.Kind, rec.Raw = models.SleepRecordSummary, a.Raw
	} else {
		a, err := p.ParseActivity(r.Proto(), now)
		if err != nil || !a.Trusted || a.Model != nil && *a.Model != p.MeasureModel {
			return rec, nil, false
		}
		start, end, wire = a.StartDate, a.EndDate, a.UserID
		rec.Kind = models.SleepRecordActivity
		if a.Data != nil {
			rec.Raw = a.Data.Raw
			if len(rec.Raw) == 0 {
				// Older forms carry individual values instead of a night_events object.
				// Persist only the validated activity fields, never the request form.
				rec.Raw, _ = json.Marshal(a.Data)
			}
		}
		// The start epoch is the stable numeric activity id returned to the mat on store.
		if a.Update {
			id, err := strconv.ParseInt(a.ActivityID, 10, 64)
			if err != nil || !p.TrustedTime(id, now) || start != nil && *start != id {
				return rec, nil, false
			}
			start = &id
		}
	}
	if start == nil || end == nil || *end < *start || len(rec.Raw) > models.MaxSleepRecordRaw || !json.Valid(rec.Raw) {
		return rec, nil, false
	}
	rec.ExternalID = strconv.FormatInt(*start, 10)
	rec.Start, rec.End = time.Unix(*start, 0).UTC(), time.Unix(*end, 0).UTC()
	return rec, wire, true
}

func (s *Service) upload(ctx context.Context, id int64, r matapi.Request, now time.Time) matapi.Response {
	ref := scale.DeviceRef(id)
	sleepers, err := s.consent(ctx, id)
	if err != nil {
		return refused(503)
	}
	reply := p.OKReply()
	var bedEmpty, bedKnown bool
	var syncedRows []p.Minute
	switch r.Kind {
	case p.KindDetail, p.KindMeasure:
		var rows []p.Minute
		if r.Kind == p.KindDetail {
			rows, err = p.ParseDetail(r.Payload, now)
		} else {
			rows, err = p.ParseGroups(r.Payload, now)
		}
		if err != nil || len(rows) == 0 || len(rows) > models.MaxSleepMinutes {
			return refused(400)
		}
		syncedRows = rows
		bedEmpty, bedKnown = latestBedState(rows, now)
		if !s.Limits.Allow(ctx, "mat/minutes/"+ref, len(rows), 100000, time.Hour) {
			return refused(429)
		}
		// Validate the entire upload before writing. A retry of a partially stored batch is idempotent.
		groups := map[int64][]models.SleepMinute{}
		for _, m := range rows {
			if !m.Trusted {
				return refused(400)
			}
			wire := m.UserID
			if r.Kind == p.KindMeasure {
				wire = r.UserID
			}
			start := time.Unix(m.Time, 0)
			target := sleepers.target(wire, start, start.Add(time.Minute), false)
			groups[target] = append(groups[target], minute(m))
		}
		for target, minutes := range groups {
			if _, err := s.PutSleep(ctx, ref, target, minutes, nil); err != nil {
				return refused(503)
			}
		}
	case p.KindSummary, p.KindActivityStore, p.KindActivityUpdate:
		rec, wire, valid := record(r, now)
		if !valid {
			return refused(400)
		}
		if !s.Limits.Allow(ctx, "mat/records/"+ref, 1, 200, time.Hour) {
			return refused(429)
		}
		target := sleepers.target(wire, rec.Start, rec.End, r.Kind == p.KindSummary)
		if _, err := s.PutSleep(ctx, ref, target, nil, []models.SleepRecord{rec}); err != nil {
			return refused(503)
		}
		if r.Kind == p.KindActivityStore {
			reply = p.ActivityReply(rec.Start.Unix())
		}
	default:
		return refused(400)
	}
	if s.MarkUpload(ctx, id, now) != nil {
		return refused(503)
	}
	if bedKnown {
		s.ObserveBed(id, bedEmpty, now)
	}
	if len(syncedRows) > 0 {
		var minutes []sleepnight.Minute
		var newest time.Time
		for _, row := range syncedRows {
			at := time.Unix(row.Time, 0).UTC()
			if row.Stage == nil || at.After(now.Add(5*time.Minute)) {
				continue
			}
			stage := *row.Stage
			minutes = append(minutes, sleepnight.Minute{Time: at, Stage: &stage, StillAwake: row.StillAwake})
			if at.After(newest) {
				newest = at
			}
		}
		if !newest.IsZero() {
			bed := sleepnight.CurrentState(minutes, newest)
			if err := s.withExtras(ctx, id, func(ctx context.Context, _ matstore.Extras, ex *extrasbackend.Service) error {
				_, err := ex.SyncSleepMinutes(ctx, id, bed, newest)
				return err
			}); err != nil && !errors.Is(err, extrasbackend.ErrExtrasMissing) {
				return refused(503)
			}
		}
	}
	s.Audit.Record(ctx, scale.Event{Action: AuditUpload, DeviceID: id, Addr: r.ClientAddr})
	return ok(reply)
}
