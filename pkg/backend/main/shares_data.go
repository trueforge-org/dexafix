package mainbackend

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// What a share shows of another person's data. Every request checks the share again, asks the body
// service for the owner with a read token and copies only the allowed fields into new values: no
// value of the body service goes to the web process as it came.

const (
	// friendPages bounds how many pages of measurements are read to fill a table.
	friendPages = 20
	// friendNightDays is how far back the nights of a Sleep mat go.
	friendNightDays = 30
	// friendZoneSlack is how far the start of a day series may lie from the owner's midnight.
	friendZoneSlack = 14 * time.Hour
	heartPulseKey   = "heart_pulse_bpm"
)

// friendWindow is the first day that is shown: date as a UTC midnight, start as the owner's moment.
// Both are zero without a limit.
type friendWindow struct {
	date, start time.Time
}

// shareWindow applies the share's first day, and days (0: everything) counted back from today.
func shareWindow(sh models.Share, loc *time.Location, days int, now time.Time) friendWindow {
	var w friendWindow
	if sh.Since != nil {
		w.date = *sh.Since
	}
	if days > 0 {
		if d := calendarDate(now, loc).AddDate(0, 0, -(days - 1)); d.After(w.date) {
			w.date = d
		}
	}
	if !w.date.IsZero() {
		w.start = startOfDay(w.date, loc)
	}
	return w
}

// sharedWithMe loads the share of the path, which must be accepted and running for u, and its owner.
func (s *Backend) sharedWithMe(w http.ResponseWriter, r *http.Request, u models.User) (models.Share, models.User, bool) {
	var owner models.User
	id, ok := pathID(w, r, "share")
	if !ok {
		return models.Share{}, owner, false
	}
	sh, err := s.store.GetReceivedShare(r.Context(), u.ID, id)
	if err == nil {
		owner, err = s.store.GetUser(r.Context(), sh.OwnerID)
	}
	if err != nil {
		internalError(w, err)
		return sh, owner, false
	}
	return sh, owner, true
}

// viewed notes that the recipient looked. The owner's activity gets one line a day.
func (s *Backend) viewed(ctx context.Context, userID int64, sh models.Share) {
	ctx = context.WithoutCancel(ctx)
	if err := s.store.MarkShareViewed(ctx, sh.ID); err != nil {
		log.Warn().Err(err).Msg("could not note that a share was viewed")
	}
	e := models.AuditEvent{ActorID: &userID, TargetID: &sh.OwnerID, Action: auditShareView, Detail: shareDetail(sh.ID)}
	if _, err := s.store.AddAuditEventCapped(ctx, &e, store.AuditCap{Since: time.Now().Add(-deviceDay), Max: 1, SameDetail: true}); err != nil {
		log.Error().Err(err).Str("action", auditShareView).Msg("audit log write failed")
	}
}

func (s *Backend) internalFriend(w http.ResponseWriter, r *http.Request, u models.User) {
	days, ok := friendDays(w, r)
	if !ok {
		return
	}
	sh, owner, ok := s.sharedWithMe(w, r, u)
	if !ok {
		return
	}
	data, err := s.friendData(r.Context(), sh, owner, days, time.Now())
	if err != nil {
		internalError(w, err)
		return
	}
	s.viewed(r.Context(), u.ID, sh)
	internalJSON(w, http.StatusOK, data)
}

// friendData gathers what the share shows. A part that cannot be read sets Down; only when no part
// could be read is there an error.
func (s *Backend) friendData(ctx context.Context, sh models.Share, owner models.User, days int, now time.Time) (apiclient.FriendData, error) {
	loc := userLocation(owner.Timezone)
	win := shareWindow(sh, loc, days, now)
	out := apiclient.FriendData{Share: receivedShare(sh, owner), Timezone: loc.String()}
	var read, failed int
	var first error
	part := func(err error) {
		if err == nil {
			read++
			return
		}
		log.Warn().Err(err).Msg("could not read a part of a shared page")
		failed++
		if first == nil {
			first = err
		}
		out.Down = true
	}

	estimates := map[string]bool{}
	var sections []string
	for _, m := range models.ShareMetrics {
		switch {
		case !sh.Has(m.Key):
		case m.Estimate:
			estimates[m.Key] = true
		case m.Section:
			sections = append(sections, m.Key)
		}
	}
	if len(estimates) > 0 {
		var err error
		out.Days, err = s.friendDayEstimates(ctx, owner, estimates, win, days)
		part(err)
	}
	if sh.Has(models.ShareDexa) {
		var err error
		out.Scans, err = s.friendScans(ctx, owner, win)
		part(err)
	}
	pointKeys := map[string]bool{}
	for _, name := range sections {
		keys := models.MeasurementSections[name]
		for _, k := range keys {
			pointKeys[k] = true
		}
		rows, err := s.friendRows(ctx, owner, name, sh.Has("heart-rate"), win)
		part(err)
		if len(rows) > 0 {
			if out.Sections == nil {
				out.Sections = map[string][]apiclient.FriendMeasurement{}
			}
			out.Sections[name] = rows
		}
	}
	if len(pointKeys) > 0 {
		var err error
		out.Points, err = s.friendPoints(ctx, owner, pointKeys, win)
		part(err)
	}
	if sh.Has(models.ShareECG) {
		var err error
		out.ECGs, err = s.friendECGs(ctx, owner, win)
		part(err)
	}
	if sh.Has(models.ShareDailyHeart) {
		var err error
		out.HeartDay, err = s.friendHeartDay(ctx, owner, win)
		part(err)
	}
	if sh.Has(models.ShareSleepNights) {
		var err error
		out.Nights, err = s.friendNights(ctx, owner, win, days, now)
		part(err)
	}
	if read == 0 && failed > 0 {
		return out, first
	}
	return out, nil
}

// friendDayEstimates are the estimated days with the shared values only.
func (s *Backend) friendDayEstimates(ctx context.Context, owner models.User, keys map[string]bool, win friendWindow, days int) ([]estimate.DayEstimate, error) {
	res, err := s.computeEstimatesWindow(ctx, owner, days)
	if err != nil {
		return nil, err
	}
	var out []estimate.DayEstimate
	for _, d := range res.Days {
		if d.Date.Before(win.date) {
			continue
		}
		values := map[string]estimate.Value{}
		for k, v := range d.Values {
			if !keys[k] {
				continue
			}
			c := estimate.Value{V: v.V, Origin: v.Origin}
			if v.SD != nil {
				c.SD = new(*v.SD)
			}
			values[k] = c
		}
		if len(values) > 0 {
			out = append(out, estimate.DayEstimate{Date: d.Date, Values: values})
		}
	}
	return out, nil
}

func (s *Backend) friendScans(ctx context.Context, owner models.User, win friendWindow) ([]apiclient.FriendScan, error) {
	scans, _, err := s.body.Scans(ctx, owner, bodyapi.Page{Limit: apiclient.FriendRows, Since: win.date})
	if err != nil {
		return nil, err
	}
	var out []apiclient.FriendScan
	for _, c := range scans {
		if c.MeasuredAt.Before(win.date) {
			continue
		}
		out = append(out, apiclient.FriendScan{
			Date: c.MeasuredAt, WeightKg: c.WeightKg, FatRatioPct: c.FatRatioPct, FatMassKg: c.FatMassKg,
			FatFreeMassKg: c.FatFreeMassKg, LeanMassKg: c.LeanMassKg, BoneMassKg: c.BoneMassKg,
			VisceralFatMassKg: c.VisceralFatMassKg, BMDGCm2: c.BMDGCm2, TScore: c.TScore, ZScore: c.ZScore,
			AndroidFatPct: c.AndroidFatPct, GynoidFatPct: c.GynoidFatPct,
		})
	}
	return out, nil
}

// onlyValues copies the values of the keys.
func onlyValues(values map[string]float64, keys []string) map[string]float64 {
	out := maps.Clone(values)
	maps.DeleteFunc(out, func(k string, _ float64) bool { return !slices.Contains(keys, k) })
	return out
}

// friendRows are the newest measurements of one shared section. The pulse of a blood pressure
// reading goes with it when the heart rate is shared too.
func (s *Backend) friendRows(ctx context.Context, owner models.User, section string, heartRate bool, win friendWindow) ([]apiclient.FriendMeasurement, error) {
	keys := models.MeasurementSections[section]
	p := bodyapi.Page{Limit: apiclient.FriendRows, Keys: keys, WithoutKinds: models.SectionWithoutKinds[section], Since: win.start}
	var out []apiclient.FriendMeasurement
	for range friendPages {
		ms, next, err := s.body.Measurements(ctx, owner, p)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			values := onlyValues(m.Values, keys)
			if len(values) == 0 || m.MeasuredAt.Before(win.start) {
				continue
			}
			if pulse, ok := m.Values[heartPulseKey]; ok && heartRate && section == "blood-pressure" {
				values[heartPulseKey] = pulse
			}
			if out = append(out, apiclient.FriendMeasurement{At: m.MeasuredAt, Values: values}); len(out) == apiclient.FriendRows {
				return out, nil
			}
		}
		if next == "" {
			break
		}
		p.Before = next
	}
	return out, nil
}

func (s *Backend) friendPoints(ctx context.Context, owner models.User, keys map[string]bool, win friendWindow) ([]apiclient.ChartPoint, error) {
	pts, err := s.body.Points(ctx, owner, slices.Sorted(maps.Keys(keys)), win.start)
	if err != nil {
		return nil, err
	}
	var out []apiclient.ChartPoint
	for _, p := range pts {
		if keys[p.Key] && !p.T.Before(win.start) {
			out = append(out, apiclient.ChartPoint{T: p.T, Key: p.Key, V: p.V})
		}
	}
	return out, nil
}

// friendRecording copies a recording; the signal only when asked for.
func friendRecording(x models.Series, signal bool) apiclient.FriendECG {
	out := apiclient.FriendECG{
		ID: x.ID, At: x.MeasuredAt, Channel: x.Channel, N: x.N, SamplingHz: x.SamplingHz,
		Values: onlyValues(x.Values, models.MeasurementSections[models.ShareECG]),
	}
	if signal {
		out.Samples = x.Samples
	}
	return out
}

func (s *Backend) friendECGs(ctx context.Context, owner models.User, win friendWindow) ([]apiclient.FriendECG, error) {
	ss, _, err := s.body.Series(ctx, owner, bodyapi.Page{Limit: apiclient.FriendRows, Kind: models.SeriesECG, Since: win.start})
	if err != nil {
		return nil, err
	}
	var out []apiclient.FriendECG
	for _, x := range ss {
		if x.Kind == models.SeriesECG && !x.MeasuredAt.Before(win.start) {
			out = append(out, friendRecording(x, false))
		}
	}
	return out, nil
}

// friendHeartDay is the heart rate through the newest day that has one.
func (s *Backend) friendHeartDay(ctx context.Context, owner models.User, win friendWindow) ([]models.SeriesPoint, error) {
	p := bodyapi.Page{Limit: 1, Kind: models.SeriesHRIntraday}
	var from int64
	if !win.start.IsZero() {
		// The series sits at the start of its day in the zone the import used.
		p.Since, from = win.start.Add(-friendZoneSlack), win.start.Unix()
	}
	ss, _, err := s.body.Series(ctx, owner, p)
	if err != nil || len(ss) == 0 {
		return nil, err
	}
	full, err := s.body.GetSeries(ctx, owner, ss[0].ID)
	if err != nil {
		return nil, err
	}
	var out []models.SeriesPoint
	for _, pt := range full.Points {
		if from == 0 || pt.T >= from {
			out = append(out, models.SeriesPoint{T: pt.T, V: pt.V})
		}
	}
	return out, nil
}

// friendNight keeps the times, the durations and the two scores. The heart, breathing and atrial
// fibrillation values of a night, and what a score is made of, are not what was ticked.
func friendNight(n apiclient.SleepNightSummary) apiclient.SleepNightSummary {
	score := func(x apiclient.SleepScore) apiclient.SleepScore {
		return apiclient.SleepScore{Value: x.Value, Reason: x.Reason}
	}
	return apiclient.SleepNightSummary{
		Start: n.Start, End: n.End, Kind: n.Kind, Source: n.Source,
		InBedMinutes: n.InBedMinutes, AsleepMinutes: n.AsleepMinutes, AwakeMinutes: n.AwakeMinutes,
		OutOfBedMinutes: n.OutOfBedMinutes, UnknownMinutes: n.UnknownMinutes,
		LightMinutes: n.LightMinutes, DeepMinutes: n.DeepMinutes, REMMinutes: n.REMMinutes,
		SleepScore: score(n.SleepScore), RecoveryScore: score(n.RecoveryScore),
	}
}

// friendNights are the nights of the last days (at most friendNightDays), without the name of the
// mat, which may name a household.
func (s *Backend) friendNights(ctx context.Context, owner models.User, win friendWindow, days int, now time.Time) ([]apiclient.SleepNightSummary, error) {
	if days <= 0 || days > friendNightDays {
		days = friendNightDays
	}
	now = now.UTC()
	from := now.Add(-time.Duration(days) * 24 * time.Hour)
	if win.start.After(from) {
		from = win.start.UTC()
	}
	minutes, err := s.body.SleepMinutes(ctx, owner, from, now.Add(12*time.Hour))
	if err != nil {
		return nil, err
	}
	minutes = slices.DeleteFunc(minutes, func(m models.SleepMinute) bool { return time.Unix(m.At, 0).Before(win.start) })
	var out []apiclient.SleepNightSummary
	for _, rows := range sleepMinutesByMat(minutes) {
		for _, sess := range sleepnight.Sessions(toSleepnightMinutes(rows)) {
			if sess.Kind != sleepnight.KindRest {
				out = append(out, friendNight(sleepNightSummary(sess, "Sleep mat")))
			}
		}
	}
	slices.SortFunc(out, func(a, b apiclient.SleepNightSummary) int { return b.Start.Compare(a.Start) })
	return out, nil
}

// internalFriendECG returns one shared recording with its signal.
func (s *Backend) internalFriendECG(w http.ResponseWriter, r *http.Request, u models.User) {
	sh, owner, ok := s.sharedWithMe(w, r, u)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "ecg")
	if !ok {
		return
	}
	err := error(store.ErrNotFound)
	var x models.Series
	if sh.Has(models.ShareECG) {
		x, err = s.body.GetSeries(r.Context(), owner, id)
	}
	win := shareWindow(sh, userLocation(owner.Timezone), 0, time.Now())
	if err == nil && (x.Kind != models.SeriesECG || x.UserID != owner.ID || x.MeasuredAt.Before(win.start)) {
		err = store.ErrNotFound
	}
	if err != nil {
		internalError(w, err)
		return
	}
	s.viewed(r.Context(), u.ID, sh)
	internalJSON(w, http.StatusOK, friendRecording(x, true))
}
