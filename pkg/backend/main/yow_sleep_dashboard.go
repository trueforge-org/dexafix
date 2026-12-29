package mainbackend

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	"github.com/trueforge-org/dexafix/pkg/store"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

type sleepSource struct {
	device models.SharedDevice
	active bool
	own    []matstore.Sleeper
}

// Only the viewer's mappings are retained. The other mats are used to recognize a two-mat
// household; their labels, state observations and body data are not used in the dashboard.
func (s *Backend) sleepSourcesForUser(ctx context.Context, userID int64) (map[string]sleepSource, error) {
	out := map[string]sleepSource{}
	if s.yow == nil || s.yow.mats == nil {
		return out, nil
	}
	mats, err := s.yow.mats.ListDevices(ctx)
	if err != nil {
		return nil, s.yowSleepErr(err)
	}
	devices, err := s.store.ListSharedDevices(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]models.SharedDevice, len(devices))
	for _, d := range devices {
		byID[d.ID] = d
	}
	membership := map[int64]bool{}
	for _, m := range mats {
		d, ok := byID[m.DeviceID]
		if !ok || d.Kind != matbackend.DeviceKind || d.HouseholdID == 0 {
			continue
		}
		member, checked := membership[d.HouseholdID]
		if !checked {
			_, err := s.activeMembership(ctx, d.HouseholdID, userID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
			member = err == nil
			membership[d.HouseholdID] = member
		}
		if !member {
			continue
		}
		rows, err := s.yow.mats.Sleepers(ctx, m.DeviceID)
		if errors.Is(err, matstore.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, s.yowSleepErr(err)
		}
		src := sleepSource{device: d, active: d.Enabled && m.State == matstore.StateActive}
		for _, row := range rows {
			if row.UserID == userID {
				src.own = append(src.own, row)
			}
		}
		out[bodyapi.DeviceRef(m.DeviceID)] = src
	}
	return out, nil
}

func (s sleepSource) label(start, end time.Time) string {
	for _, row := range s.own {
		if sleepSleeperCovers(row, start, end) && s.device.Label != "" {
			return "Sleep mat (" + s.device.Label + ")"
		}
	}
	return "Sleep mat"
}

// Partition before running the sleep analysis, including when two mats have the same timestamp.
func sleepMinutesByMat(minutes []models.SleepMinute) map[string][]models.SleepMinute {
	out := map[string][]models.SleepMinute{}
	for _, m := range minutes {
		out[m.DeviceRef] = append(out[m.DeviceRef], m)
	}
	return out
}

type matSession struct {
	ref     string
	session sleepnight.Session
	minutes []models.SleepMinute
}

func pickSleepNight(minutes []models.SleepMinute, at int64, ref string) (matSession, bool) {
	var out matSession
	for source, rows := range sleepMinutesByMat(minutes) {
		if ref != "" && ref != source {
			continue
		}
		for _, sess := range sleepnight.Sessions(toSleepnightMinutes(rows)) {
			if sess.Start.Unix() == at && (out.session.Start.IsZero() || source < out.ref) {
				out = matSession{source, sess, rows}
			}
		}
	}
	return out, !out.session.Start.IsZero()
}

func sleepDetail(n matSession, src sleepSource, allMinutes bool) apiclient.SleepNightDetail {
	sess := n.session
	out := apiclient.SleepNightDetail{
		SleepNightSummary: sleepNightSummary(sess, src.label(sess.Start, sess.End)),
		Interruptions:     sess.Interruptions, AwakeAfterOnsetMinutes: sleepMinutes(sess.AwakeAfterOnset),
	}
	out.DeviceRef = n.ref
	if sess.TimeToSleep != nil {
		out.TimeToSleepMinutes = new(sleepMinutes(*sess.TimeToSleep))
	}
	if sess.TimeToWakeUp != nil {
		out.TimeToWakeUpMinutes = new(sleepMinutes(*sess.TimeToWakeUp))
	}
	if allMinutes {
		for _, m := range n.minutes {
			if m.At >= sess.Start.Unix() && m.At < sess.End.Unix() {
				out.Minutes = append(out.Minutes, m)
			}
		}
	}
	return out
}

func (s *Backend) dashboardBedState(ctx context.Context, src sleepSource, mapping matstore.Sleeper, ms []sleepnight.Minute, now time.Time) (sleepnight.BedState, error) {
	var recent []sleepnight.Minute
	var newest time.Time
	for _, m := range ms {
		if _, known := m.InBed(); known && !m.Time.Truncate(time.Minute).Before(mapping.ValidFrom) && !m.Time.After(now.Add(5*time.Minute)) {
			recent = append(recent, m)
			if m.Time.After(newest) {
				newest = m.Time
			}
		}
	}
	state := sleepnight.CurrentState(recent, now)
	repo, ok := s.yow.mats.Registry.(matstore.SleepStore)
	if !ok {
		return state, nil
	}
	push, found, err := repo.SleepState(ctx, src.device.ID)
	if err != nil {
		return state, err
	}
	if found && push.LastEventAt.Equal(push.ObservedAt) && !push.ObservedAt.Before(newest) &&
		!push.ObservedAt.Before(mapping.ValidFrom) && !push.ObservedAt.After(now) &&
		!push.Since.Before(mapping.ValidFrom) {
		ttl := 45 * time.Minute
		if push.State == sleepnight.StateAway {
			ttl = 20 * time.Minute
		}
		if now.Sub(push.ObservedAt) <= ttl {
			return sleepnight.BedState{State: push.State, Since: push.Since}, nil
		}
	}
	return state, nil
}

func (s *Backend) sleepDashboard(ctx context.Context, u models.User, days int, minutes []models.SleepMinute, now time.Time) (apiclient.SleepOverview, error) {
	sources, err := s.sleepSourcesForUser(ctx, u.ID)
	if err != nil {
		return apiclient.SleepOverview{}, err
	}
	out := apiclient.SleepOverview{Days: days, Nights: []apiclient.SleepNightSummary{}}
	grouped := sleepMinutesByMat(minutes)
	for ref, src := range sources {
		if len(src.own) != 0 && grouped[ref] == nil {
			grouped[ref] = nil
		}
	}
	own := map[string]apiclient.SleepMatSummary{}
	for ref, rows := range grouped {
		src := sources[ref]
		card := apiclient.SleepMatSummary{DeviceRef: ref, Label: "Sleep mat"}
		ms := toSleepnightMinutes(rows)
		for _, sl := range src.own {
			if !src.active || !sl.ValidUntil.IsZero() || now.Before(sl.ValidFrom) {
				continue
			}
			card.Current, card.Label = true, sleepDeviceLabel(src.device)
			state, err := s.dashboardBedState(ctx, src, sl, ms, now)
			if err != nil {
				return apiclient.SleepOverview{}, err
			}
			if state.State != sleepnight.StateUnknown {
				card.State = string(state.State)
			}
			if !state.Since.IsZero() {
				card.Since = &state.Since
			}
			break
		}
		sessions := sleepnight.Sessions(ms)
		for i := len(sessions) - 1; i >= 0; i-- {
			sess := sessions[i]
			if sess.Kind == sleepnight.KindRest {
				continue
			}
			n := matSession{ref, sess, rows}
			out.Nights = append(out.Nights, sleepDetail(n, src, false).SleepNightSummary)
			if card.LastNight == nil && sess.Kind == sleepnight.KindNight && !sess.End.After(now) {
				detail := sleepDetail(n, src, true)
				card.LastNight = &detail
				if !card.Current {
					card.Label = detail.Source
				}
			}
		}
		if card.Current || card.LastNight != nil {
			own[ref] = card
			out.Mats = append(out.Mats, card)
		}
	}
	sort.Slice(out.Mats, func(i, j int) bool { return out.Mats[i].DeviceRef < out.Mats[j].DeviceRef })
	sort.Slice(out.Nights, func(i, j int) bool {
		a, b := out.Nights[i], out.Nights[j]
		if a.Start.Equal(b.Start) {
			return a.DeviceRef < b.DeviceRef
		}
		return a.Start.After(b.Start)
	})
	if len(out.Mats) == 1 {
		out.State, out.StateSince = out.Mats[0].State, out.Mats[0].Since
	}
	out.Beds = sleepBeds(sources, own)
	return out, nil
}

// A two-mat household is a possible shared bed. No partner consent exists for publishing another
// person's presence, not even as a boolean that can be inferred from the viewer's own state.
func sleepBeds(sources map[string]sleepSource, own map[string]apiclient.SleepMatSummary) []apiclient.SleepBedSummary {
	byHome := map[int64][]string{}
	for ref, src := range sources {
		if src.active {
			byHome[src.device.HouseholdID] = append(byHome[src.device.HouseholdID], ref)
		}
	}
	var homes []int64
	for id, refs := range byHome {
		if len(refs) == 2 {
			homes = append(homes, id)
		}
	}
	sort.Slice(homes, func(i, j int) bool { return homes[i] < homes[j] })
	var beds []apiclient.SleepBedSummary
	for _, home := range homes {
		refs := byHome[home]
		sort.Strings(refs)
		bed := apiclient.SleepBedSummary{}
		visible, empty, occupied := 0, 0, 0
		for _, ref := range refs {
			mat := own[ref]
			if !mat.Current {
				bed.Mats = append(bed.Mats, apiclient.SleepMatSummary{Label: "Other mat"})
				continue
			}
			visible++
			bed.Mats = append(bed.Mats, apiclient.SleepMatSummary{Label: mat.Label, Current: true, State: mat.State, Since: mat.Since})
			switch sleepnight.State(mat.State) {
			case sleepnight.StateAway:
				empty++
			case sleepnight.StateAwake, sleepnight.StateFallingAsleep, sleepnight.StateAsleep:
				occupied++
			}
		}
		if visible == 0 {
			continue
		}
		if occupied > 0 || empty == 2 {
			bed.Anyone = new(occupied > 0)
		}
		if empty > 0 || occupied == 2 {
			bed.Both = new(occupied == 2)
		}
		beds = append(beds, bed)
	}
	return beds
}
