package frontend

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/sleepnight"
)

// The Sleep mat pages: the person's nights on the Sleep page, the detail of one night, the owner's
// mats, sleepers and unassigned nights in a household, and the administrator's Sleep devices page.
// The frontend parses the forms and renders; the backend decides who may see and change what.

const (
	sleepNightPath   = "sleep/night/"
	sleepMaxRangeDay = 31
	sleepListLimit   = 50
)

type sleepOverviewView struct {
	Days       int
	Nights     []sleepNightRow
	Clips      []sleepClipRow
	State      string
	StateSince string
	RangeLinks []chartOption
	Mats       []sleepMatCard
	Beds       []sleepBedCard
}

type sleepClipRow struct {
	ID          int64
	When        string
	Duration    string
	Size        string
	Aborted     bool
	URL         string
	DownloadURL string
}

type sleepNightRow struct {
	URL           string
	At            int64
	When          string
	KindLabel     string
	Asleep, InBed string
	Awake         string
	Stages        string
	SleepScore    string
	RecoveryScore string
	Source        string
}

type sleepScorePartView struct{ Label, Value, Weight string }

type sleepScoreView struct {
	Value, Reason string
	Parts         []sleepScorePartView
}

type sleepVitalRow struct{ Label, Value string }

type sleepSegmentRow struct{ Start, End, Duration, Label string }

type sleepRecordRow struct{ Kind, Range, Raw string }

type sleepIssueRow struct{ When, Issues string }

type sleepNightView struct {
	Download  string
	At        int64
	When      string
	Until     string
	KindLabel string
	Source    string
	Timezone  string

	InBed, Asleep, Awake, OutOfBed, Unknown string
	Light, Deep, REM                        string
	SleepScore, RecoveryScore               sleepScoreView
	TimeToSleep, TimeToWakeUp               string
	Interruptions, AwakeAfterOnset          string
	Vitals                                  []sleepVitalRow
	Snoring, AFib                           string

	Hypnogram  *chartView
	Charts     []chartCard
	Segments   []sleepSegmentRow
	Records    []sleepRecordRow
	Issues     []sleepIssueRow
	IssueCount int
	IssueMore  int
	Live       int
	Detail     int
	RangeNote  string
	HasMinutes bool
	NoCharts   bool
	Clips      []sleepClipRow
}

type sleepSleeperRow struct {
	WireID      int
	Name        string
	Profile     bool
	From, Until string
	Open        bool
}

type sleepUnassignedRow struct {
	From, To           string
	FromParam, ToParam string
	Minutes            int
}

type sleepDeviceRow struct {
	DeviceID    int64
	MAC         string
	Label       string
	TimeZone    string
	Household   string
	HouseholdID int64
	State       string
	Enabled     bool
	Firmware    string
	LastSeen    string
	LastUpload  string
	LastSecure  bool
	Settings    string
	// SnoringClips says that snoring clips are opted in.
	SnoringClips                bool
	Connection                  string
	SetupURL, ChangeURL         string
	Updates                     string
	Ind                         sleepIndView
	Maintenance                 *apiclient.SleepMaintenance
	WifiStatus, BluetoothStatus string

	Members       []apiclient.SleepMember
	Sleepers      []sleepSleeperRow
	Unassigned    []sleepUnassignedRow
	HasUnassigned bool
}

type sleepDevicesView struct {
	Available bool
	Base      string
	IsAdmin   bool
	Devices   []sleepDeviceRow
	Error     string
	SleepFrom string
	SleepTo   string
}

func sleepDurationText(m int) string {
	if m <= 0 {
		return "0m"
	}
	h, min := m/60, m%60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm", h, min)
	}
	return fmt.Sprintf("%dm", min)
}

func sleepKindText(kind string) string {
	switch kind {
	case "night":
		return "Night"
	case "nap":
		return "Nap"
	case "rest":
		return "Rest"
	}
	return kind
}

func sleepScoreText(sc apiclient.SleepScore) string {
	if sc.Value != nil {
		return strconv.Itoa(*sc.Value)
	}
	if sc.Reason != "" {
		return "– (" + sc.Reason + ")"
	}
	return "–"
}

func sleepScoreViewOf(sc apiclient.SleepScore) sleepScoreView {
	v := sleepScoreView{Value: sleepScoreText(sc), Reason: sc.Reason}
	for _, c := range sc.Components {
		v.Parts = append(v.Parts, sleepScorePartView{
			Label:  sleepComponentLabel(c.Name),
			Value:  fmt.Sprintf("%.0f", c.Value),
			Weight: strconv.Itoa(c.Weight),
		})
	}
	return v
}

func sleepComponentLabel(name string) string {
	switch name {
	case sleepnight.ComponentDuration:
		return "Duration"
	case sleepnight.ComponentDepth:
		return "Depth (deep and REM)"
	case sleepnight.ComponentContinuity:
		return "Continuity"
	case sleepnight.ComponentTimeToSleep:
		return "Time to fall asleep"
	case sleepnight.ComponentVariability:
		return "Variability (RMSSD)"
	case sleepnight.ComponentHeartSettles:
		return "Heart rate settling"
	case sleepnight.ComponentBreathing:
		return "Breathing"
	case sleepnight.ComponentRestfulness:
		return "Restfulness"
	}
	return name
}

func sleepStatsText(st *apiclient.SleepStats, unit string) string {
	if st == nil {
		return "–"
	}
	value := fmt.Sprintf("%.1f avg (min %.1f, max %.1f, %d min)", st.Avg, st.Min, st.Max, st.Minutes)
	if unit != "" {
		value += " " + unit
	}
	return value
}

func sleepMinutesPointerText(p *int) string {
	if p == nil {
		return "–"
	}
	return sleepDurationText(*p)
}

func sleepStateText(state string) string {
	switch state {
	case string(sleepnight.StateAway):
		return "Away"
	case string(sleepnight.StateAwake):
		return "In bed, awake"
	case string(sleepnight.StateFallingAsleep):
		return "Falling asleep"
	case string(sleepnight.StateAsleep):
		return "Asleep"
	}
	return ""
}

func sleepClipDuration(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%d ms", ms)
	}
	return fmt.Sprintf("%.1f s", float64(ms)/1000)
}

func sleepClipSize(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KiB", float64(n)/1024)
}

func sleepClipRows(clips []models.SleepClip, u models.User) []sleepClipRow {
	out := make([]sleepClipRow, 0, len(clips))
	for _, c := range clips {
		url := userPath(u.ID, "sleep/clips/"+strconv.FormatInt(c.ID, 10))
		out = append(out, sleepClipRow{
			ID: c.ID, When: whenIn(c.Start, u), Duration: sleepClipDuration(c.DurationMs),
			Size: sleepClipSize(c.Size), Aborted: c.Aborted, URL: url, DownloadURL: url + "?download=1",
		})
	}
	return out
}

// sleepOverviewFor loads the Sleep page part of a person.
func (s *Frontend) sleepOverviewFor(r *http.Request, u models.User) (*sleepOverviewView, error) {
	days := 30
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			n = 0
		}
		days = n
	}
	ov, err := s.api.SleepOverview(r.Context(), u.ID, days)
	if err != nil {
		return nil, err
	}
	v := &sleepOverviewView{Days: ov.Days, State: sleepStateText(ov.State)}
	v.Mats, v.Beds = buildSleepDashboard(ov, u)
	if ov.StateSince != nil {
		v.StateSince = whenIn(*ov.StateSince, u)
	}
	now := time.Now().UTC()
	clips, err := s.api.SleepClips(r.Context(), u.ID, now.Add(-time.Duration(ov.Days)*24*time.Hour), now.Add(12*time.Hour))
	if err != nil {
		return nil, err
	}
	v.Clips = sleepClipRows(clips, u)
	for _, n := range ov.Nights {
		row := sleepNightRow{
			URL: sleepNightURL(u.ID, n.Start.Unix(), n.DeviceRef), At: n.Start.Unix(), When: whenIn(n.Start, u), KindLabel: sleepKindText(n.Kind),
			Asleep: sleepDurationText(n.AsleepMinutes), InBed: sleepDurationText(n.InBedMinutes), Awake: sleepDurationText(n.AwakeMinutes),
			Stages:     fmt.Sprintf("Light %s · Deep %s · REM %s", sleepDurationText(n.LightMinutes), sleepDurationText(n.DeepMinutes), sleepDurationText(n.REMMinutes)),
			SleepScore: sleepScoreText(n.SleepScore), RecoveryScore: sleepScoreText(n.RecoveryScore), Source: n.Source,
		}
		v.Nights = append(v.Nights, row)
	}
	for _, d := range []struct{ key, label string }{{"7", "7d"}, {"14", "14d"}, {"30", "30d"}} {
		v.RangeLinks = append(v.RangeLinks, chartOption{
			Label: d.label, Href: userPath(u.ID, "sleep") + "?days=" + d.key, Active: strconv.Itoa(days) == d.key,
		})
	}
	return v, nil
}

// sleepNightPage is the detail of one of the person's nights.
func (s *Frontend) sleepNightPage(w http.ResponseWriter, r *http.Request, u models.User) {
	at, err := strconv.ParseInt(r.PathValue("at"), 10, 64)
	if err != nil {
		http.Error(w, "The night time is not valid.", http.StatusBadRequest)
		return
	}
	d, err := s.api.SleepNight(r.Context(), u.ID, at, r.URL.Query().Get("mat"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if r.URL.Query().Get("download") == "1" {
		downloadSleepNight(w, d)
		return
	}
	clips, err := s.api.SleepClips(r.Context(), u.ID, d.Start, d.End)
	if err != nil {
		s.fail(w, err)
		return
	}
	v := buildSleepNightView(d, u)
	v.Clips = sleepClipRows(clips, u)
	v.Download = sleepNightDownloadURL(u.ID, d.Start.Unix(), d.DeviceRef)
	s.render(w, "sleep_night.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · sleep night", Tab: "sleep", User: &u, Timezone: u.Location().String(), SleepNight: v,
	})
}

func sleepStageText(m models.SleepMinute, present bool) string {
	if !present {
		return "No data"
	}
	if m.Stage == nil {
		return "No stage"
	}
	switch *m.Stage {
	case sleepnight.StageAwake:
		return "Awake"
	case sleepnight.StageLight:
		return "Light"
	case sleepnight.StageDeep:
		return "Deep"
	case sleepnight.StageREM:
		return "REM"
	case sleepnight.StageEmpty:
		return "Out of bed"
	}
	return fmt.Sprintf("Unknown stage (%d)", *m.Stage)
}

func buildSleepNightView(d apiclient.SleepNightDetail, u models.User) *sleepNightView {
	loc := u.Location()
	v := &sleepNightView{
		At: d.Start.Unix(), When: whenIn(d.Start, u), Until: whenIn(d.End, u), KindLabel: sleepKindText(d.Kind),
		Source: d.Source, Timezone: loc.String(),
		InBed: sleepDurationText(d.InBedMinutes), Asleep: sleepDurationText(d.AsleepMinutes), Awake: sleepDurationText(d.AwakeMinutes),
		OutOfBed: sleepDurationText(d.OutOfBedMinutes), Unknown: sleepDurationText(d.UnknownMinutes),
		Light: sleepDurationText(d.LightMinutes), Deep: sleepDurationText(d.DeepMinutes), REM: sleepDurationText(d.REMMinutes),
		SleepScore: sleepScoreViewOf(d.SleepScore), RecoveryScore: sleepScoreViewOf(d.RecoveryScore),
		TimeToSleep: sleepMinutesPointerText(d.TimeToSleepMinutes), TimeToWakeUp: sleepMinutesPointerText(d.TimeToWakeUpMinutes),
		Interruptions: strconv.Itoa(d.Interruptions), AwakeAfterOnset: sleepDurationText(d.AwakeAfterOnsetMinutes),
		RangeNote: "Usable ranges: heart rate 35–150 bpm, breathing rate 6–40 br/min, RMSSD and SDNN 5–250 ms, AFib probability 0–100 %. Values outside them, and negative sentinels, are left out of the charts and listed below as sent.",
		NoCharts:  true,
	}
	v.Vitals = []sleepVitalRow{
		{"Heart rate", sleepStatsText(d.HR, "bpm")},
		{"Breathing rate", sleepStatsText(d.RR, "br/min")},
		{"RMSSD", sleepStatsText(d.RMSSD, "ms")},
		{"SDNN", sleepStatsText(d.SDNN, "ms")},
		{"Movement (as sent)", sleepStatsText(d.Movement, "")},
		{"Apnea-hypopnea index (as sent)", sleepStatsText(d.AHI, "")},
		{"Breathing probability (as sent)", sleepStatsText(d.Breathing, "")},
	}
	if d.SnoringMinutes != nil {
		v.Snoring = sleepDurationText(*d.SnoringMinutes)
	} else {
		v.Snoring = "–"
	}
	if d.AFib != nil {
		v.AFib = fmt.Sprintf("max %d %%, %s at 50 %% or more of %s asleep with a value", d.AFib.Max,
			sleepDurationText(d.AFib.HighMinutes), sleepDurationText(d.AFib.CoveredMinutes))
	} else {
		v.AFib = "–"
	}
	if len(d.Minutes) == 0 {
		return v
	}
	v.HasMinutes = true

	byAt := map[int64]models.SleepMinute{}
	for _, m := range d.Minutes {
		at := time.Unix(m.At, 0).UTC().Truncate(time.Minute)
		byAt[at.Unix()] = m
		if m.Detail {
			v.Detail++
		} else {
			v.Live++
		}
	}
	// The stage table: every minute from the start to the end, with gaps and unknown stages named.
	start := d.Start.UTC().Truncate(time.Minute)
	end := d.End.UTC().Truncate(time.Minute)
	type run struct {
		start   time.Time
		minutes int
		label   string
	}
	var runs []run
	for t := start; t.Before(end); t = t.Add(time.Minute) {
		m, ok := byAt[t.Unix()]
		label := sleepStageText(m, ok)
		if n := len(runs); n > 0 && runs[n-1].label == label {
			runs[n-1].minutes++
			continue
		}
		runs = append(runs, run{start: t, minutes: 1, label: label})
	}
	for _, rn := range runs {
		v.Segments = append(v.Segments, sleepSegmentRow{
			Start:    rn.start.In(loc).Format("2 Jan 15:04"),
			End:      rn.start.Add(time.Duration(rn.minutes) * time.Minute).In(loc).Format("2 Jan 15:04"),
			Duration: sleepDurationText(rn.minutes), Label: rn.label,
		})
	}

	// The raw values that are not measurements: sentinels and unknown codes, as sent.
	for _, m := range d.Minutes {
		issues := sleepMinuteIssues(m)
		if len(issues) == 0 {
			continue
		}
		v.IssueCount++
		if len(v.Issues) < sleepListLimit {
			v.Issues = append(v.Issues, sleepIssueRow{
				When: time.Unix(m.At, 0).In(loc).Format("2 Jan 15:04"), Issues: strings.Join(issues, ", "),
			})
		}
	}
	if v.IssueCount > sleepListLimit {
		v.IssueMore = v.IssueCount - sleepListLimit
	}

	for _, r := range d.Records {
		v.Records = append(v.Records, sleepRecordRow{
			Kind: r.Kind, Range: whenIn(r.Start, u) + " – " + whenIn(r.End, u), Raw: r.Raw,
		})
	}

	v.Hypnogram = buildSleepHypnogram(d.Minutes, d.Start, d.End, loc)
	v.Charts = buildSleepCharts(d.Minutes, d.Start, d.End, loc)
	v.NoCharts = len(v.Charts) == 0
	return v
}

// sleepClipAudio streams one of the person's own snoring clips through from the backend. Range
// requests (206 and 416) are relayed, and ?download=1 saves it as a file.
func (s *Frontend) sleepClipAudio(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := itemID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	resp, err := s.api.SleepClipAudio(r.Context(), u.ID, id, r.Header.Get("Range"))
	if err != nil {
		s.fail(w, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		h := w.Header()
		for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
			if v := resp.Header.Get(k); v != "" {
				h.Set(k, v)
			}
		}
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			h.Set("Content-Type", "text/plain; charset=utf-8")
		} else {
			h.Set("Content-Type", "audio/wav")
		}
		if r.URL.Query().Get("download") == "1" {
			h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "sleep-clip-" + strconv.FormatInt(id, 10) + ".wav"}))
		}
		w.WriteHeader(resp.StatusCode)
		if _, err := io.Copy(w, resp.Body); err != nil {
			log.Warn().Err(err).Int64("clip", id).Msg("the snoring clip download was cut off")
		}
	case resp.StatusCode == http.StatusNotFound:
		http.NotFound(w, r)
	case resp.StatusCode >= 500:
		s.fail(w, apiclient.ErrUnavailable)
	default:
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var e apiclient.Error
		if json.Unmarshal(raw, &e) != nil || e.Message == "" {
			e = apiclient.Error{Message: "the snoring clip could not be read"}
		}
		if e.Status == 0 {
			e.Status = resp.StatusCode
		}
		s.fail(w, &e)
	}
}

// ---- devices (Admin and household owners) ----

func sleepDevicesViewOf(page apiclient.SleepDevicesPage, base string, admin bool, u models.User) *sleepDevicesView {
	v := &sleepDevicesView{Available: true, Base: base, IsAdmin: admin}
	for _, d := range page.Devices {
		row := sleepDeviceRow{
			DeviceID: d.DeviceID, MAC: d.MAC, Label: d.Label, TimeZone: d.TimeZone, Household: d.Household, HouseholdID: d.HouseholdID,
			State: d.State, Enabled: d.Enabled, LastSecure: d.LastSecure, Settings: d.Settings, SnoringClips: d.SnoringClips,
			Connection: "Not checked in", Members: d.Members, Ind: buildSleepIndView(d.Ind),
		}
		row.Maintenance = d.Maintenance
		if d.Maintenance != nil {
			row.WifiStatus = sleepMaintenanceStatus(d.Maintenance.Wifi, d.Maintenance.WifiCode, false)
			row.BluetoothStatus = sleepMaintenanceStatus(d.Maintenance.Bluetooth, d.Maintenance.BluetoothCode, true)
		}
		switch d.State {
		case "pending":
			row.State = "Pending setup"
		case "active":
			row.State = "Active"
		}
		if d.UpdateAvailable != 0 {
			row.State += " · Update available: build " + strconv.Itoa(d.UpdateAvailable)
		}
		if d.Firmware == 0 && d.Bootloader == 0 {
			row.Firmware = "unknown"
		} else {
			row.Firmware = fmt.Sprintf("%d / bootloader %d", d.Firmware, d.Bootloader)
		}
		if d.LastSeen != nil {
			row.LastSeen = whenIn(*d.LastSeen, u)
			row.Connection = "Plain HTTP (not secure)"
			if d.LastSecure {
				row.Connection = "HTTPS (TLS)"
			}
		} else {
			row.LastSeen = "never"
		}
		if d.LastUpload != nil {
			row.LastUpload = whenIn(*d.LastUpload, u)
		} else {
			row.LastUpload = "never"
		}
		for _, sl := range d.Sleepers {
			name := sl.Name
			if name == "" {
				name = "User " + strconv.FormatInt(sl.UserID, 10)
			}
			r := sleepSleeperRow{WireID: sl.WireID, Name: name, Profile: sl.Profile, From: whenIn(sl.ValidFrom, u), Open: sl.ValidUntil == nil}
			if sl.ValidUntil != nil {
				r.Until = whenIn(*sl.ValidUntil, u)
			} else {
				r.Until = "open"
			}
			row.Sleepers = append(row.Sleepers, r)
		}
		for _, n := range d.Unassigned {
			row.Unassigned = append(row.Unassigned, sleepUnassignedRow{
				From: whenIn(n.From, u), To: whenIn(n.To, u), Minutes: n.Minutes,
				FromParam: n.From.UTC().Format(time.RFC3339Nano), ToParam: n.To.UTC().Format(time.RFC3339Nano),
			})
		}
		if admin {
			row.SetupURL = "/admin/scales/setup?kind=sleep"
			if d.HouseholdID > 0 {
				row.SetupURL += "&household=" + strconv.FormatInt(d.HouseholdID, 10)
			}
		} else {
			row.SetupURL = householdPath(u.ID, d.HouseholdID) + "/setup?kind=sleep"
		}
		if d.State == "active" {
			row.ChangeURL = row.SetupURL + "&change=" + strconv.FormatInt(d.DeviceID, 10)
		}
		row.HasUnassigned = len(row.Unassigned) > 0
		v.Devices = append(v.Devices, row)
	}
	return v
}

func householdSleepBase(userID, householdID int64) string {
	return userPath(userID, "households") + "/" + strconv.FormatInt(householdID, 10) + "/sleep"
}

func parseSleepMember(r *http.Request) (int64, bool) {
	raw := strings.TrimSpace(r.PostFormValue("member"))
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id >= 0
}

func sleepLocalTime(raw string, u models.User) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, true
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, raw, u.Location()); err == nil {
			return t, true
		}
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func parseSleepWindowForm(r *http.Request) (from, to time.Time, msg string) {
	fs, ts := r.PostFormValue("from"), r.PostFormValue("to")
	var err error
	if from, err = time.Parse(time.RFC3339Nano, fs); err != nil {
		return time.Time{}, time.Time{}, "Choose a valid range of unassigned nights."
	}
	if to, err = time.Parse(time.RFC3339Nano, ts); err != nil {
		return time.Time{}, time.Time{}, "Choose a valid range of unassigned nights."
	}
	if !from.Before(to) {
		return time.Time{}, time.Time{}, "The start of the range must be before the end."
	}
	if to.Sub(from) > sleepMaxRangeDay*24*time.Hour {
		return time.Time{}, time.Time{}, "The range can cover at most 31 days."
	}
	return from, to, ""
}

func (s *Frontend) sleepRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/sleep/night/{at}", s.user(s.sleepNightPage))
	mux.HandleFunc("GET /u/{id}/sleep/clips/{item}", s.user(s.sleepClipAudio))

	mux.HandleFunc("POST /u/{id}/households/{hid}/sleep/{device}", s.user(s.householdAction(backSleep, s.householdSleepSave)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/sleep/{device}/settings", s.user(s.householdAction(backSleep, s.householdSleepSettings)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/sleep/{device}/delete", s.user(s.householdAction(backSleep, s.householdSleepDelete)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/sleep/{device}/sleeper", s.user(s.householdAction(backSleep, s.householdSleepSleeper)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/sleep/{device}/unassigned/claim", s.user(s.householdAction(backSleep, s.householdSleepClaim)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/sleep/{device}/unassigned/delete", s.user(s.householdAction(backSleep, s.householdSleepDeleteUnassigned)))

	mux.HandleFunc("POST /u/{id}/households/{hid}/sleep/{device}/maintenance", s.user(s.householdAction(backSleep, s.householdSleepMaintenance)))
	mux.HandleFunc("POST /admin/sleep/{id}/maintenance", s.admin(s.adminSleepMaintenance))
	mux.HandleFunc("GET /admin/sleep", s.admin(s.adminSleepList))
	mux.HandleFunc("GET /admin/sleep/{id}", s.admin(s.adminSleepPage))
	mux.HandleFunc("POST /admin/sleep/{id}", s.admin(s.adminSleepSave))
	mux.HandleFunc("POST /admin/sleep/{id}/settings", s.admin(s.adminSleepSettings))
	mux.HandleFunc("POST /admin/sleep/{id}/delete", s.admin(s.adminSleepDelete))
	mux.HandleFunc("POST /admin/sleep/{id}/sleeper", s.admin(s.adminSleepSleeper))
	mux.HandleFunc("POST /admin/sleep/{id}/unassigned/claim", s.admin(s.adminSleepClaim))
	mux.HandleFunc("POST /admin/sleep/{id}/unassigned/delete", s.admin(s.adminSleepDeleteUnassigned))
}

func (s *Frontend) householdSleepFor(r *http.Request, u models.User, hid int64) (*sleepDevicesView, error) {
	fromStr, toStr := r.URL.Query().Get("sleep_from"), r.URL.Query().Get("sleep_to")
	var from, to time.Time
	if fromStr != "" || toStr != "" {
		if fromStr == "" || toStr == "" {
			return &sleepDevicesView{Error: "Enter both a start and an end date for the unassigned nights."}, nil
		}
		f, err1 := time.ParseInLocation("2006-01-02", fromStr, u.Location())
		t, err2 := time.ParseInLocation("2006-01-02", toStr, u.Location())
		if err1 != nil || err2 != nil {
			return &sleepDevicesView{Error: "Enter the dates as YYYY-MM-DD."}, nil
		}
		from, to = f, t.AddDate(0, 0, 1)
		if !from.Before(to) {
			return &sleepDevicesView{Error: "The start date must be before or on the end date."}, nil
		}
		if to.Sub(from) > sleepMaxRangeDay*24*time.Hour {
			return &sleepDevicesView{Error: "The range can cover at most 31 days."}, nil
		}
	}
	page, err := s.api.HouseholdSleep(r.Context(), u.ID, hid, from, to)
	if err != nil {
		var apiErr *apiclient.Error
		if errors.As(err, &apiErr) {
			switch apiErr.Code {
			case apiclient.CodeNotFound, apiclient.CodeForbidden:
				return &sleepDevicesView{Available: true, Base: householdSleepBase(u.ID, hid)}, nil
			case apiclient.CodeInvalid:
				return &sleepDevicesView{Error: apiErr.Message}, nil
			}
		}
		return nil, err
	}
	v := sleepDevicesViewOf(page, householdSleepBase(u.ID, hid), false, u)
	v.SleepFrom, v.SleepTo = fromStr, toStr
	return v, nil
}

func (s *Frontend) householdSleepSave(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	return scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		return s.api.HouseholdSleepSave(r.Context(), u.ID, hid, device, apiclient.SleepDeviceForm{
			Label: r.PostFormValue("label"), TimeZone: r.PostFormValue("time_zone"), Enabled: r.PostFormValue("enabled") == "1",
			SnoringClips: r.PostFormValue("snoring_clips") == "1",
		})
	})
}

func (s *Frontend) householdSleepSettings(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	in, msg := parseSleepIndForm(r)
	if msg != "" {
		return apiclient.DeviceResult{Message: msg}, false, nil
	}
	return scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		return s.api.HouseholdSleepSettings(r.Context(), u.ID, hid, device, in)
	})
}

func (s *Frontend) householdSleepDelete(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	res, _, err := scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		return s.api.HouseholdSleepDelete(r.Context(), u.ID, hid, device)
	})
	return res, true, err
}

func (s *Frontend) householdSleepSleeper(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	return scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		member, ok := parseSleepMember(r)
		if !ok {
			return apiclient.DeviceResult{Message: "Choose an active member of the mat's household, or no sleeper."}, nil
		}
		from, ok := sleepLocalTime(r.PostFormValue("from"), u)
		if !ok {
			return apiclient.DeviceResult{Message: "Enter the start time in YYYY-MM-DD HH:MM or leave it empty."}, nil
		}
		return s.api.HouseholdSleepSleeper(r.Context(), u.ID, hid, device, apiclient.SleepSleeperForm{UserID: member, From: from})
	})
}

func (s *Frontend) householdSleepClaim(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	return scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		from, to, msg := parseSleepWindowForm(r)
		if msg != "" {
			return apiclient.DeviceResult{Message: msg}, nil
		}
		member, ok := parseSleepMember(r)
		if !ok || member == 0 {
			return apiclient.DeviceResult{Message: "Choose the person the nights belong to."}, nil
		}
		return s.api.HouseholdSleepClaim(r.Context(), u.ID, hid, device, apiclient.SleepUnassignedForm{From: from, To: to, ToUserID: member})
	})
}

func (s *Frontend) householdSleepDeleteUnassigned(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	return scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		from, to, msg := parseSleepWindowForm(r)
		if msg != "" {
			return apiclient.DeviceResult{Message: msg}, nil
		}
		return s.api.HouseholdSleepDeleteUnassigned(r.Context(), u.ID, hid, device, apiclient.SleepUnassignedForm{From: from, To: to})
	})
}

// ---- Admin -> Scales and mats: the Sleep mats ----

// adminMats are all Sleep mats; a server without them says so through Available.
func (s *Frontend) adminMats(r *http.Request, u models.User) (*sleepDevicesView, error) {
	page, err := s.api.AdminSleep(r.Context())
	switch {
	case apiclient.IsCode(err, apiclient.CodeNotFound):
		return &sleepDevicesView{Base: adminSleepBase, IsAdmin: true}, nil
	case err != nil:
		return nil, err
	}
	return sleepDevicesViewOf(page, adminSleepBase, true, u), nil
}

const adminSleepBase = "/admin/sleep"

// adminMatPath is the page of one Sleep mat.
func adminMatPath(id int64) string { return adminSleepBase + "/" + strconv.FormatInt(id, 10) }

// adminSleepList is the old address of the list of mats, which is with the scales now. The query
// carries the message of a change.
func (s *Frontend) adminSleepList(w http.ResponseWriter, r *http.Request, _ models.User) {
	to := adminScalesPath
	if r.URL.RawQuery != "" {
		to += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Frontend) adminSleepPage(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	page, err := s.api.AdminSleep(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	i := slices.IndexFunc(page.Devices, func(d apiclient.SleepDevice) bool { return d.DeviceID == id })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	page.Devices = page.Devices[i : i+1]
	s.render(w, "admin_sleep.html", http.StatusOK, pageData{
		Title: "Sleep devices · DexaFix", Tab: "admin", Section: "sleep", User: &u, Msg: flashParam(r),
		Timezone: u.Location().String(), AdminSleep: sleepDevicesViewOf(page, adminSleepBase, true, u),
	})
}

func (s *Frontend) adminSleepSave(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	res, err := s.api.AdminSleepSave(r.Context(), id, apiclient.SleepDeviceForm{
		Label: r.PostFormValue("label"), TimeZone: r.PostFormValue("time_zone"), Enabled: r.PostFormValue("enabled") == "1",
		SnoringClips: r.PostFormValue("snoring_clips") == "1",
	})
	s.adminSaid(w, r, adminMatPath(id), res.Message, err)
}

func (s *Frontend) adminSleepDelete(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	res, err := s.api.AdminSleepDelete(r.Context(), id)
	s.adminSaid(w, r, adminScalesPath, res.Message, err)
}

func (s *Frontend) adminSleepSleeper(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	member, ok := parseSleepMember(r)
	if !ok {
		s.adminSaid(w, r, adminMatPath(id), "Choose an active member of the mat's household, or no sleeper.", nil)
		return
	}
	from, ok := sleepLocalTime(r.PostFormValue("from"), u)
	if !ok {
		s.adminSaid(w, r, adminMatPath(id), "Enter the start time in YYYY-MM-DD HH:MM or leave it empty.", nil)
		return
	}
	res, err := s.api.AdminSleepSleeper(r.Context(), id, apiclient.SleepSleeperForm{UserID: member, From: from})
	s.adminSaid(w, r, adminMatPath(id), res.Message, err)
}

func (s *Frontend) adminSleepClaim(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	from, to, msg := parseSleepWindowForm(r)
	if msg != "" {
		s.adminSaid(w, r, adminMatPath(id), msg, nil)
		return
	}
	member, ok := parseSleepMember(r)
	if !ok || member == 0 {
		s.adminSaid(w, r, adminMatPath(id), "Choose the person the nights belong to.", nil)
		return
	}
	res, err := s.api.AdminSleepClaim(r.Context(), id, apiclient.SleepUnassignedForm{From: from, To: to, ToUserID: member})
	s.adminSaid(w, r, adminMatPath(id), res.Message, err)
}

func (s *Frontend) adminSleepDeleteUnassigned(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	from, to, msg := parseSleepWindowForm(r)
	if msg != "" {
		s.adminSaid(w, r, adminMatPath(id), msg, nil)
		return
	}
	res, err := s.api.AdminSleepDeleteUnassigned(r.Context(), id, apiclient.SleepUnassignedForm{From: from, To: to})
	s.adminSaid(w, r, adminMatPath(id), res.Message, err)
}

func sleepMaintenanceStatus(state string, code int, bluetooth bool) string {
	switch state {
	case "queued":
		return "Queued; waiting for a secure check-in with the bed empty."
	case "pending":
		return "Waiting for confirmation from the mat."
	case "moved":
		return "The mat confirmed the Wi-Fi change."
	case "applied":
		return "The mat confirmed the new Bluetooth key."
	case "rolled_back":
		return fmt.Sprintf("The mat reported that the Wi-Fi change failed (code %d). DexaFix kept the previous network settings.", code)
	case "rejected":
		return fmt.Sprintf("Bluetooth key rotation failed (code %d). Try again or set up the mat again if Bluetooth still fails.", code)
	case "unknown":
		if bluetooth {
			return "Bluetooth key rotation expired without confirmation. DexaFix kept the previous key."
		}
		return "Wi-Fi change expired without confirmation. Check which network the mat is using."
	}
	return ""
}

func sleepMaintenanceForm(r *http.Request) apiclient.SleepMaintenanceForm {
	return apiclient.SleepMaintenanceForm{Action: r.PostFormValue("action"), SSID: r.PostFormValue("ssid"), Password: r.PostFormValue("password")}
}

func (s *Frontend) householdSleepMaintenance(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	return scaleChange(w, r, func(id int64) (apiclient.DeviceResult, error) {
		return s.api.HouseholdSleepMaintenance(r.Context(), u.ID, hid, id, sleepMaintenanceForm(r))
	})
}

func (s *Frontend) adminSleepMaintenance(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	res, err := s.api.AdminSleepMaintenance(r.Context(), id, sleepMaintenanceForm(r))
	s.adminSaid(w, r, adminMatPath(id), res.Message, err)
}
