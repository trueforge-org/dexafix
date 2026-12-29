package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	"github.com/trueforge-org/dexafix/pkg/store"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// Sleep data of the Withings Sleep mat (WSM02): the nights a person has, the detail of one night,
// the unassigned nights of a household owner and the device and sleeper management of an
// administrator. The values live encrypted in the body service; this backend decides who may see
// which of them. Night detail is always the signed-in person's own, and an owner sees only the
// metadata of unassigned nights, never their health values.

const (
	// sleepMinDays and sleepMaxDays bound the history of the Sleep page.
	sleepMinDays = 1
	sleepMaxDays = 30
	// sleepMaxWindow is the longest range the body service accepts in one call.
	sleepMaxWindow = 31 * 24 * time.Hour
	// sleepUnassignedJoin groups unassigned spans that belong to one night, matching sleepnight.
	sleepUnassignedJoin = 3 * time.Hour
	// sleepNightFetch is the window read to rebuild one night and the sessions around it.
	sleepNightFetch = 15 * time.Hour
)

// Audit actions of the Sleep mats.
const (
	auditSleepDevice      = "sleep.device"
	auditSleepDeleted     = "sleep.device_deleted"
	auditSleepSleeper     = "sleep.sleeper"
	auditSleepAssign      = "sleep.assign"
	auditSleepReject      = "sleep.reject"
	auditSleepCalibration = "sleep.calibration"
)

func init() {
	for k, v := range map[string]string{
		auditSleepDevice: "Sleep mat changed", auditSleepDeleted: "Sleep mat removed",
		auditSleepSleeper: "Sleep mat sleeper mapping changed", auditSleepAssign: "Unassigned Sleep mat nights assigned",
		auditSleepReject: "Unassigned Sleep mat nights deleted", auditSleepCalibration: "Sleep mat calibration changed",
	} {
		auditLabels[k] = v
	}
}

// sleepInvalid is a refusal of a value for the person, mapped like the store's own ErrInvalid.
type sleepInvalid struct{ msg string }

func (e sleepInvalid) Error() string        { return e.msg }
func (e sleepInvalid) Is(target error) bool { return target == store.ErrInvalid }

// validSleepRange checks a window for the body service and reports a message for the person.
func validSleepRange(from, to time.Time) error {
	switch {
	case from.IsZero() || to.IsZero():
		return sleepInvalid{"Both the start and the end of the range are required."}
	case !from.Before(to):
		return sleepInvalid{"The start of the range must be before the end."}
	case to.Sub(from) > sleepMaxWindow:
		return sleepInvalid{"The range can cover at most 31 days."}
	}
	return nil
}

// ---- body service ----

func (b bodyService) SleepMinutes(ctx context.Context, u models.User, from, to time.Time) ([]models.SleepMinute, error) {
	ms, err := b.c.ListSleepMinutes(ctx, b.subject(u), from, to)
	return ms, bodyErr(err)
}

func (b bodyService) SleepRecords(ctx context.Context, u models.User, from, to time.Time) ([]models.SleepRecord, error) {
	rs, err := b.c.ListSleepRecords(ctx, b.subject(u), from, to)
	return rs, bodyErr(err)
}

func (b bodyService) UnassignedSleep(ctx context.Context, deviceRef string, from, to time.Time) ([]models.SleepSpan, error) {
	sp, err := b.c.UnassignedSleep(ctx, deviceRef, from, to)
	return sp, bodyErr(err)
}

func (b bodyService) ClaimSleep(ctx context.Context, deviceRef string, from, to time.Time, target int64) (bodyapi.SleepResult, error) {
	r, err := b.c.ClaimSleep(ctx, deviceRef, from, to, target)
	return r, bodyErr(err)
}

func (b bodyService) DeleteUnassignedSleep(ctx context.Context, deviceRef string, from, to time.Time) (bodyapi.SleepResult, error) {
	r, err := b.c.DeleteUnassignedSleep(ctx, deviceRef, from, to)
	return r, bodyErr(err)
}

func (b bodyService) SleepClips(ctx context.Context, u models.User, from, to time.Time) ([]models.SleepClip, error) {
	clips, err := b.c.ListSleepClips(ctx, b.subject(u), from, to)
	return clips, bodyErr(err)
}

func (b bodyService) SleepClipData(ctx context.Context, u models.User, id int64) ([]byte, error) {
	audio, err := b.c.SleepClipData(ctx, b.subject(u), id)
	return audio, bodyErr(err)
}

func (b bodyService) ClaimSleepClips(ctx context.Context, deviceRef string, from, to time.Time, target int64) (int, error) {
	n, err := b.c.ClaimSleepClips(ctx, deviceRef, from, to, target)
	return n, bodyErr(err)
}

func (b bodyService) DeleteUnassignedSleepClips(ctx context.Context, deviceRef string, from, to time.Time) (int, error) {
	n, err := b.c.DeleteUnassignedSleepClips(ctx, deviceRef, from, to)
	return n, bodyErr(err)
}

// ---- nights ----

func toSleepnightMinutes(in []models.SleepMinute) []sleepnight.Minute {
	out := make([]sleepnight.Minute, 0, len(in))
	for _, m := range in {
		out = append(out, sleepnight.Minute{
			Time:  time.Unix(m.At, 0).UTC(),
			Stage: m.Stage, StillAwake: m.StillAwake,
			HR: m.HRTenths, RR: m.RRTenths,
			RMSSD: m.RMSSD, SDNN: m.SDNN, HRVQuality: m.HRVQuality,
			Snoring: m.Snoring, BreathingProbability: m.BreathingProb,
			AHI: m.AHI, AFib: m.AFib, Movement: m.Movement, Pressure: m.Pressure,
		})
	}
	return out
}

func sleepMinutes(d time.Duration) int { return int(d / time.Minute) }

func sleepScoreView(sc sleepnight.Score) apiclient.SleepScore {
	out := apiclient.SleepScore{Reason: sc.Reason}
	if sc.Value != nil {
		v := *sc.Value
		out.Value = &v
	}
	for _, c := range sc.Components {
		out.Components = append(out.Components, apiclient.SleepScorePart{Name: c.Name, Value: c.Value, Weight: c.Weight})
	}
	return out
}

func sleepStatsView(st *sleepnight.Stats) *apiclient.SleepStats {
	if st == nil {
		return nil
	}
	return &apiclient.SleepStats{Min: st.Min, Avg: st.Avg, Max: st.Max, Minutes: st.Minutes}
}

func sleepNightSummary(s sleepnight.Session, source string) apiclient.SleepNightSummary {
	out := apiclient.SleepNightSummary{
		Start: s.Start, End: s.End, Kind: string(s.Kind), Source: source,
		InBedMinutes: sleepMinutes(s.InBed), AsleepMinutes: sleepMinutes(s.Asleep), AwakeMinutes: sleepMinutes(s.Awake),
		OutOfBedMinutes: sleepMinutes(s.OutOfBed), UnknownMinutes: sleepMinutes(s.Unknown),
		LightMinutes: sleepMinutes(s.Light), DeepMinutes: sleepMinutes(s.Deep), REMMinutes: sleepMinutes(s.REM),
		SleepScore: sleepScoreView(s.SleepScore), RecoveryScore: sleepScoreView(s.RecoveryScore),
		HR: sleepStatsView(s.HR), RR: sleepStatsView(s.RR), RMSSD: sleepStatsView(s.RMSSD), SDNN: sleepStatsView(s.SDNN),
		Movement: sleepStatsView(s.Movement), AHI: sleepStatsView(s.AHI), Breathing: sleepStatsView(s.Breathing),
	}
	if s.SnoringTime != nil {
		m := sleepMinutes(*s.SnoringTime)
		out.SnoringMinutes = &m
	}
	if s.AFib != nil {
		out.AFib = &apiclient.SleepAFib{Max: s.AFib.Max, HighMinutes: sleepMinutes(s.AFib.High), CoveredMinutes: sleepMinutes(s.AFib.Covered)}
	}
	return out
}

// sleepSleeperCovers reports whether a sleeper mapping covers the whole half-open range [start, end).
func sleepSleeperCovers(row matstore.Sleeper, start, end time.Time) bool {
	return !start.Before(row.ValidFrom) && (row.ValidUntil.IsZero() || start.Before(row.ValidUntil) && !end.After(row.ValidUntil))
}

// sleepSleeperOverlaps reports whether a sleeper mapping overlaps the half-open range [from, to).
func sleepSleeperOverlaps(row matstore.Sleeper, from, to time.Time) bool {
	return row.ValidFrom.Before(to) && (row.ValidUntil.IsZero() || row.ValidUntil.After(from))
}

type sleepSource struct {
	label string
	rows  []matstore.Sleeper
}

// sleepSourcesForUser finds the mats whose sleeper mappings name the user, for the source label.
func (s *Backend) sleepSourcesForUser(ctx context.Context, userID int64) ([]sleepSource, error) {
	if s.yow == nil || s.yow.mats == nil {
		return nil, nil
	}
	mats, err := s.yow.mats.ListDevices(ctx)
	if err != nil {
		return nil, s.yowSleepErr(err)
	}
	devices, err := s.store.ListSharedDevices(ctx)
	if err != nil {
		return nil, err
	}
	labels := map[int64]string{}
	for _, d := range devices {
		labels[d.ID] = d.Label
	}
	var out []sleepSource
	for _, m := range mats {
		rows, err := s.yow.mats.Sleepers(ctx, m.DeviceID)
		if err != nil {
			if errors.Is(err, matstore.ErrNotFound) {
				continue
			}
			return nil, s.yowSleepErr(err)
		}
		var mine []matstore.Sleeper
		for _, row := range rows {
			if row.UserID == userID {
				mine = append(mine, row)
			}
		}
		if len(mine) > 0 {
			out = append(out, sleepSource{label: labels[m.DeviceID], rows: mine})
		}
	}
	return out, nil
}

// sleepSourceLabel names where a night came from: Sleep mat (label) when one mat's sleeper mapping
// covers it, and Sleep mat when that is not known.
func sleepSourceLabel(sources []sleepSource, start, end time.Time) string {
	label := ""
	for _, src := range sources {
		for _, row := range src.rows {
			if !sleepSleeperCovers(row, start, end) {
				continue
			}
			if label != "" && label != src.label {
				return "Sleep mat"
			}
			label = src.label
			break
		}
	}
	if label == "" {
		return "Sleep mat"
	}
	return "Sleep mat (" + label + ")"
}

// sleepOverview builds a person's Sleep page for the last days days (1 to 30).
func (s *Backend) sleepOverview(ctx context.Context, u models.User, days int) (apiclient.SleepOverview, error) {
	if days < sleepMinDays || days > sleepMaxDays {
		return apiclient.SleepOverview{}, sleepInvalid{"The sleep history can cover 1 to 30 days."}
	}
	now := time.Now().UTC()
	from := now.Add(-time.Duration(days) * 24 * time.Hour)
	to := now.Add(12 * time.Hour)
	if err := validSleepRange(from, to); err != nil {
		return apiclient.SleepOverview{}, err
	}
	minutes, err := s.body.SleepMinutes(ctx, u, from, to)
	if err != nil {
		return apiclient.SleepOverview{}, err
	}
	sources, err := s.sleepSourcesForUser(ctx, u.ID)
	if err != nil {
		return apiclient.SleepOverview{}, err
	}
	out := apiclient.SleepOverview{Days: days, Nights: []apiclient.SleepNightSummary{}}
	sessions := sleepnight.Sessions(toSleepnightMinutes(minutes))
	for i := len(sessions) - 1; i >= 0; i-- {
		sess := sessions[i]
		if sess.Kind == sleepnight.KindRest {
			continue
		}
		out.Nights = append(out.Nights, sleepNightSummary(sess, sleepSourceLabel(sources, sess.Start, sess.End)))
	}
	if st := sleepnight.CurrentState(toSleepnightMinutes(minutes), now); st.State != sleepnight.StateUnknown {
		out.State = string(st.State)
		if !st.Since.IsZero() {
			t := st.Since
			out.StateSince = &t
		}
	}
	return out, nil
}

// sleepNight builds the detail of the person's night that begins at the Unix second at.
func (s *Backend) sleepNight(ctx context.Context, u models.User, at int64) (apiclient.SleepNightDetail, error) {
	now := time.Now().UTC()
	if at <= 0 {
		return apiclient.SleepNightDetail{}, sleepInvalid{"The night time is not valid."}
	}
	start := time.Unix(at, 0).UTC()
	if start.Year() < 2000 || start.After(now.Add(24*time.Hour)) {
		return apiclient.SleepNightDetail{}, sleepInvalid{"The night time is not valid."}
	}
	end := start.Add(sleepNightFetch)
	minutes, err := s.body.SleepMinutes(ctx, u, start, end)
	if err != nil {
		return apiclient.SleepNightDetail{}, err
	}
	sessions := sleepnight.Sessions(toSleepnightMinutes(minutes))
	idx := slices.IndexFunc(sessions, func(sess sleepnight.Session) bool { return sess.Start.Unix() == at })
	if idx < 0 {
		return apiclient.SleepNightDetail{}, store.ErrNotFound
	}
	sess := sessions[idx]
	sources, err := s.sleepSourcesForUser(ctx, u.ID)
	if err != nil {
		return apiclient.SleepNightDetail{}, err
	}
	out := apiclient.SleepNightDetail{
		SleepNightSummary: sleepNightSummary(sess, sleepSourceLabel(sources, sess.Start, sess.End)),
		Interruptions:     sess.Interruptions, AwakeAfterOnsetMinutes: sleepMinutes(sess.AwakeAfterOnset),
	}
	if sess.TimeToSleep != nil {
		m := sleepMinutes(*sess.TimeToSleep)
		out.TimeToSleepMinutes = &m
	}
	if sess.TimeToWakeUp != nil {
		m := sleepMinutes(*sess.TimeToWakeUp)
		out.TimeToWakeUpMinutes = &m
	}
	for _, m := range minutes {
		t := time.Unix(m.At, 0).UTC()
		if t.Before(sess.Start) || !t.Before(sess.End) {
			continue
		}
		out.Minutes = append(out.Minutes, m)
	}
	recs, err := s.body.SleepRecords(ctx, u, sess.Start.Add(-2*time.Hour), sess.End.Add(2*time.Hour))
	if err != nil {
		return apiclient.SleepNightDetail{}, err
	}
	for _, r := range recs {
		if !r.Start.Before(sess.End) || !r.End.After(sess.Start) {
			continue
		}
		out.Records = append(out.Records, apiclient.SleepRecord{
			Kind: r.Kind, ExternalID: r.ExternalID, Start: r.Start, End: r.End, Raw: string(r.Raw),
		})
	}
	return out, nil
}

// ---- devices and sleepers ----

func (s *Backend) yowSleepErr(err error) error {
	if errors.Is(err, matstore.ErrNotFound) {
		return store.ErrNotFound
	}
	return err
}

func sleepDeviceLabel(d models.SharedDevice) string {
	if d.Label != "" {
		return d.Label
	}
	return "Sleep mat"
}

// sleepMembers lists the active members of a household as the pages name them.
func (s *Backend) sleepMembers(ctx context.Context, householdID int64, names map[int64]models.User) ([]apiclient.SleepMember, error) {
	members, err := s.activeHouseholdMembers(ctx, householdID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(members))
	for id := range members {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := names[ids[i]], names[ids[j]]
		return strings.Compare(userDisplayName(a)+"\x00"+strconv.FormatInt(a.ID, 10), userDisplayName(b)+"\x00"+strconv.FormatInt(b.ID, 10)) < 0
	})
	out := make([]apiclient.SleepMember, 0, len(ids))
	for _, id := range ids {
		u := names[id]
		out = append(out, apiclient.SleepMember{UserID: id, Name: userDisplayName(u), Owner: members[id].Owner, Profile: u.IsProfile()})
	}
	return out, nil
}

// sleepSleeperViews lists the sleeper mappings of a mat with the names of the people.
func sleepSleeperViews(rows []matstore.Sleeper, names map[int64]models.User) []apiclient.SleepSleeper {
	out := make([]apiclient.SleepSleeper, 0, len(rows))
	for _, row := range rows {
		u := names[row.UserID]
		v := apiclient.SleepSleeper{WireID: row.WireID, UserID: row.UserID, Name: userDisplayName(u), Profile: u.IsProfile(), ValidFrom: row.ValidFrom}
		if !row.ValidUntil.IsZero() {
			t := row.ValidUntil
			v.ValidUntil = &t
		}
		out = append(out, v)
	}
	return out
}

// sleepUnassignedNights groups unassigned spans that belong to one night. It carries no values.
func sleepUnassignedNights(spans []models.SleepSpan) []apiclient.SleepUnassignedNight {
	sorted := slices.Clone(spans)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].First.Before(sorted[j].First) })
	var out []apiclient.SleepUnassignedNight
	for _, sp := range sorted {
		from, to := sp.First.UTC(), sp.Last.Add(time.Minute).UTC()
		if n := len(out); n > 0 && !from.After(out[n-1].To.Add(sleepUnassignedJoin)) {
			if to.After(out[n-1].To) {
				out[n-1].To = to
			}
			out[n-1].Minutes += sp.Count
			continue
		}
		out = append(out, apiclient.SleepUnassignedNight{From: from, To: to, Minutes: sp.Count})
	}
	return out
}

// sleepDeviceView builds one mat for the Admin page or the owner's household page.
func (s *Backend) sleepDeviceView(ctx context.Context, d models.SharedDevice, mat matstore.Device, household string, names map[int64]models.User, from, to time.Time) (apiclient.SleepDevice, error) {
	v := apiclient.SleepDevice{
		DeviceID: d.ID, MAC: mat.MAC, Label: d.Label, TimeZone: d.TimeZone, Enabled: d.Enabled,
		Firmware: mat.Firmware, Bootloader: mat.Bootloader, State: mat.State, LastSecure: mat.LastSecure,
		LastSeen: d.LastSeenAt, Settings: mat.Settings, SnoringClips: matbackend.ClipsAllowed(mat.Settings), HouseholdID: d.HouseholdID, Household: household,
		Members: []apiclient.SleepMember{}, Sleepers: []apiclient.SleepSleeper{},
	}
	if !mat.LastUploadAt.IsZero() {
		t := mat.LastUploadAt
		v.LastUpload = &t
	}
	var err error
	if v.Members, err = s.sleepMembers(ctx, d.HouseholdID, names); err != nil {
		return v, err
	}
	rows, err := s.yow.mats.Sleepers(ctx, d.ID)
	if err != nil {
		if !errors.Is(err, matstore.ErrNotFound) {
			return v, s.yowSleepErr(err)
		}
	} else {
		v.Sleepers = sleepSleeperViews(rows, names)
	}
	spans, err := s.body.UnassignedSleep(ctx, bodyapi.DeviceRef(d.ID), from, to)
	if err != nil {
		return v, err
	}
	v.Unassigned = sleepUnassignedNights(spans)
	return v, nil
}

// sleepDevicesPage builds the Sleep mats of one household, or all mats when householdID is 0.
func (s *Backend) sleepDevicesPage(ctx context.Context, householdID int64, from, to time.Time) (apiclient.SleepDevicesPage, error) {
	out := apiclient.SleepDevicesPage{Devices: []apiclient.SleepDevice{}, From: from, To: to}
	if s.yow == nil || s.yow.mats == nil {
		return out, nil
	}
	mats, err := s.yow.mats.ListDevices(ctx)
	if err != nil {
		return out, s.yowSleepErr(err)
	}
	byID := map[int64]matstore.Device{}
	for _, m := range mats {
		byID[m.DeviceID] = m
	}
	var devices []models.SharedDevice
	if householdID == 0 {
		devices, err = s.store.ListSharedDevices(ctx)
	} else {
		devices, err = s.store.ListHouseholdDevices(ctx, householdID)
	}
	if err != nil {
		return out, err
	}
	names, err := s.userNames(ctx)
	if err != nil {
		return out, err
	}
	households := map[int64]string{}
	if householdID != 0 {
		if h, herr := s.store.GetHousehold(ctx, householdID); herr == nil {
			households[householdID] = h.Name
		} else if !errors.Is(herr, store.ErrNotFound) {
			return out, herr
		}
	}
	for _, d := range devices {
		if d.Kind != matbackend.DeviceKind {
			continue
		}
		m, ok := byID[d.ID]
		if !ok {
			continue
		}
		name := households[d.HouseholdID]
		if d.HouseholdID != 0 && name == "" {
			if h, herr := s.store.GetHousehold(ctx, d.HouseholdID); herr == nil {
				name = h.Name
				households[d.HouseholdID] = name
			} else if !errors.Is(herr, store.ErrNotFound) {
				return out, herr
			}
		}
		v, err := s.sleepDeviceView(ctx, d, m, name, names, from, to)
		if err != nil {
			return out, err
		}
		out.Devices = append(out.Devices, v)
	}
	return out, nil
}

// sleepDefaultWindow is the unassigned nights window when the request names none.
func sleepDefaultWindow() (time.Time, time.Time) {
	now := time.Now().UTC()
	return now.Add(-30 * 24 * time.Hour), now.Add(12 * time.Hour)
}

// sleepMat loads a shared device and checks that it is a Sleep mat.
func (s *Backend) sleepMat(ctx context.Context, id int64) (models.SharedDevice, error) {
	d, err := s.store.GetSharedDevice(ctx, id)
	if err != nil {
		return d, err
	}
	if d.Kind != matbackend.DeviceKind {
		return d, store.ErrNotFound
	}
	return d, nil
}

func sleepDeviceDetail(id int64) string { return "device=" + strconv.FormatInt(id, 10) }

// sleepSleeperSet maps the open sleeper of a mat to an active member of its household, or closes
// it. The mapping is the consent for that sleeper and its time range; an older range is never
// rewritten.
func (s *Backend) sleepSleeperSet(ctx context.Context, d models.SharedDevice, in apiclient.SleepSleeperForm) (msg string, refused bool, err error) {
	if s.yow == nil || s.yow.mats == nil {
		return "", false, store.ErrNotFound
	}
	from := in.From.UTC()
	if in.From.IsZero() {
		from = time.Now().UTC()
	}
	now := time.Now().UTC()
	if from.After(now.Add(5 * time.Minute)) {
		return "The mapping cannot start in the future.", true, nil
	}
	if from.Year() < 2000 {
		return "The mapping cannot start before the year 2000.", true, nil
	}
	rows, err := s.yow.mats.Sleepers(ctx, d.ID)
	if err != nil {
		if !errors.Is(err, matstore.ErrNotFound) {
			return "", false, s.yowSleepErr(err)
		}
	}
	var open *matstore.Sleeper
	for i := range rows {
		if rows[i].ValidUntil.IsZero() {
			open = &rows[i]
			break
		}
	}
	if in.UserID != 0 {
		if d.HouseholdID == 0 {
			return "Put the mat in a household before mapping a sleeper.", true, nil
		}
		if _, err := s.store.GetUser(ctx, in.UserID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return "There is no such person.", true, nil
			}
			return "", false, err
		}
		members, err := s.activeHouseholdMembers(ctx, d.HouseholdID)
		if err != nil {
			return "", false, err
		}
		if _, ok := members[in.UserID]; !ok {
			return "Choose an active member of the mat's household.", true, nil
		}
	}
	if open != nil && from.Before(open.ValidFrom) {
		return "Choose a time at or after the start of the current sleeper mapping.", true, nil
	}
	if in.UserID != 0 {
		for _, row := range rows {
			if !row.ValidUntil.IsZero() && row.ValidUntil.After(from) {
				return "That time overlaps an older sleeper mapping.", true, nil
			}
		}
	}
	switch {
	case in.UserID == 0 && open == nil:
		return "No sleeper is mapped.", false, nil
	case in.UserID != 0 && open != nil && open.UserID == in.UserID:
		return "That person already has the open sleeper mapping.", false, nil
	}
	if err := s.yow.mats.SetSleeper(ctx, d.ID, in.UserID, from); err != nil {
		return "", false, s.yowSleepErr(err)
	}
	if in.UserID == 0 {
		return "The sleeper mapping was closed.", false, nil
	}
	return "The sleeper mapping was saved.", false, nil
}

// sleepConsent reports whether the user has sleep consent for [from, to): an active sleeper
// mapping of theirs covering the whole range, with no other member's mapping crossing it.
func (s *Backend) sleepConsent(ctx context.Context, deviceID, userID int64, from, to time.Time) (bool, error) {
	if s.yow == nil || s.yow.mats == nil {
		return false, nil
	}
	rows, err := s.yow.mats.Sleepers(ctx, deviceID)
	if err != nil {
		if errors.Is(err, matstore.ErrNotFound) {
			return false, nil
		}
		return false, s.yowSleepErr(err)
	}
	covers := false
	for _, row := range rows {
		if row.UserID == userID && sleepSleeperCovers(row, from, to) {
			covers = true
		}
		if row.UserID != userID && sleepSleeperOverlaps(row, from, to) {
			return false, nil
		}
	}
	return covers, nil
}

// sleepClaim gives unassigned nights of a mat to an active member whose sleeper mapping covers
// them. It never assigns across another member's consent.
func (s *Backend) sleepClaim(ctx context.Context, d models.SharedDevice, in apiclient.SleepUnassignedForm) (msg string, refused bool, err error) {
	if err := validSleepRange(in.From, in.To); err != nil {
		return "", false, err
	}
	if in.ToUserID <= 0 {
		return "Choose the person the nights belong to.", true, nil
	}
	members, err := s.activeHouseholdMembers(ctx, d.HouseholdID)
	if err != nil {
		return "", false, err
	}
	if _, ok := members[in.ToUserID]; !ok {
		return "Choose an active member of the mat's household.", true, nil
	}
	ok, err := s.sleepConsent(ctx, d.ID, in.ToUserID, in.From, in.To)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "Map this mat to that member for those nights before assigning them.", true, nil
	}
	res, err := s.body.ClaimSleep(ctx, bodyapi.DeviceRef(d.ID), in.From, in.To, in.ToUserID)
	if err != nil {
		return "", false, err
	}
	clips, err := s.body.ClaimSleepClips(ctx, bodyapi.DeviceRef(d.ID), in.From, in.To, in.ToUserID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", false, err
	}
	if res.Minutes == 0 && res.Records == 0 && clips == 0 {
		return "No unassigned nights were in that range.", true, nil
	}
	return "The unassigned nights were assigned.", false, nil
}

// sleepDeleteUnassigned deletes unassigned nights of a mat.
func (s *Backend) sleepDeleteUnassigned(ctx context.Context, d models.SharedDevice, in apiclient.SleepUnassignedForm) (msg string, refused bool, err error) {
	if err := validSleepRange(in.From, in.To); err != nil {
		return "", false, err
	}
	res, err := s.body.DeleteUnassignedSleep(ctx, bodyapi.DeviceRef(d.ID), in.From, in.To)
	if err != nil {
		return "", false, err
	}
	clips, err := s.body.DeleteUnassignedSleepClips(ctx, bodyapi.DeviceRef(d.ID), in.From, in.To)
	if err != nil {
		return "", false, err
	}
	if res.Minutes == 0 && res.Records == 0 && clips == 0 {
		return "No unassigned nights were in that range.", true, nil
	}
	return "The unassigned nights were deleted.", false, nil
}

// sleepSaveDevice changes the label, time zone and enabled flag of a mat.
func (s *Backend) sleepSaveDevice(ctx context.Context, d models.SharedDevice, in apiclient.SleepDeviceForm) (msg string, refused bool, err error) {
	label, zone := strings.TrimSpace(in.Label), strings.TrimSpace(in.TimeZone)
	switch {
	case label == "" || !validScaleLabel(label):
		return "The label is required, with at most 64 characters and no control characters.", true, nil
	case !validZone(zone):
		return "The time zone must be an IANA name like Europe/Amsterdam.", true, nil
	}
	if err := s.store.UpdateSharedDevice(ctx, d.ID, label, zone, in.Enabled); err != nil {
		return "", false, err
	}
	if err := s.sleepSaveClips(ctx, d.ID, in.SnoringClips); err != nil {
		return "", false, err
	}
	if !in.Enabled && s.yow != nil && s.yow.mats != nil {
		s.clearWSM02Update(d.ID)
		if err := s.yow.mats.DeleteDeviceSessions(ctx, d.ID); err != nil {
			return "", false, s.yowSleepErr(err)
		}
	}
	return "The Sleep mat was saved.", false, nil
}

// sleepSaveClips opts a mat in to or out of snoring clips in its settings, keeping the others.
// Opting out removes the microphone setting and does not mute the mat.
func (s *Backend) sleepSaveClips(ctx context.Context, deviceID int64, on bool) error {
	if s.yow == nil || s.yow.mats == nil {
		return nil
	}
	mat, err := s.yow.mats.DeviceByID(ctx, deviceID)
	if errors.Is(err, matstore.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if matbackend.ClipsAllowed(mat.Settings) == on {
		return nil
	}
	settings := map[string]any{}
	if mat.Settings != "" {
		if err := json.Unmarshal([]byte(mat.Settings), &settings); err != nil {
			return fmt.Errorf("Sleep mat settings: %w", err)
		}
	}
	if on {
		settings["mm"] = false
	} else {
		delete(settings, "mm")
	}
	raw := must.Value(json.Marshal(settings)) // a map that was just decoded
	return s.yow.mats.SetSettings(ctx, deviceID, string(raw), time.Now())
}

// removeSleepMat removes a mat and its device. The nights already uploaded stay with their owners.
func (s *Backend) removeSleepMat(ctx context.Context, d models.SharedDevice) error {
	s.dropSleepCalibration(d.ID)
	if s.yow != nil && s.yow.mats != nil {
		s.clearWSM02Update(d.ID)
		if err := s.yow.mats.DeleteDeviceSessions(ctx, d.ID); err != nil && !errors.Is(err, matstore.ErrNotFound) {
			return s.yowSleepErr(err)
		}
	}
	return s.store.DeleteSharedDevice(ctx, d.ID)
}
