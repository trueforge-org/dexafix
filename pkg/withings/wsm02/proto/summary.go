package matproto

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

// object decodes a JSON object with typed, optional members. A member of the wrong type makes it
// bad; an absent or null one stays nil.
type object struct {
	m   map[string]json.RawMessage
	bad bool
}

func parseObject(data string) (*object, json.RawMessage, error) {
	if len(data) > MaxBody {
		return nil, nil, ErrTooLarge
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &m); err != nil || m == nil {
		return nil, nil, invalid("not a JSON object")
	}
	return &object{m: m}, json.RawMessage(data), nil
}

func (o *object) raw(key string) (json.RawMessage, bool) {
	raw, ok := o.m[key]
	if !ok {
		return nil, false
	}
	raw = bytes.TrimSpace(raw)
	if string(raw) == "null" {
		return nil, false
	}
	return raw, true
}

func (o *object) number(key string) *float64 {
	raw, ok := o.raw(key)
	if !ok {
		return nil
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil {
		o.bad = true
		return nil
	}
	return &f
}

func (o *object) whole(key string) *int64 {
	f := o.number(key)
	if f == nil {
		return nil
	}
	if *f != math.Trunc(*f) || math.Abs(*f) > 1<<53 {
		o.bad = true
		return nil
	}
	return new(int64(*f))
}

func (o *object) flag(key string) *bool {
	raw, ok := o.raw(key)
	if !ok {
		return nil
	}
	switch string(raw) {
	case "true":
		return new(true)
	case "false":
		return new(false)
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil || f != 0 && f != 1 {
		o.bad = true
		return nil
	}
	return new(f == 1)
}

// times reports whether every time there is can be believed, and at least one is there.
func times(now time.Time, ts ...*int64) bool {
	some := false
	for _, t := range ts {
		if t != nil {
			if !TrustedTime(*t, now) {
				return false
			}
			some = true
		}
	}
	return some
}

// Summary is the night summary of /maint type 1. The unit of each value is not established.
type Summary struct {
	StartDate, EndDate                            *int64
	Awake, SleepLight, SleepDeep, SleepREM        *int64
	DurationToBedOut, Completed, MicMuted         *int64
	InProgress, SnoringEpisodes                   *int64
	SDANN, SDNN, SDNN1, SDNN5, RMSSD              *int64
	ApneaMedicalResult                            *float64
	ApneaMedicalStatus, AHIAsleepSum, AHIAwakeSum *int64
	Trusted                                       bool
	// Raw is the object as sent, for what is not named here.
	Raw json.RawMessage
}

// ParseSummary reads the "data" of a summary upload.
func ParseSummary(data string, now time.Time) (Summary, error) {
	o, raw, err := parseObject(data)
	if err != nil {
		return Summary{}, err
	}
	s := Summary{
		StartDate: o.whole("startdate"), EndDate: o.whole("enddate"), Awake: o.whole("awake"),
		SleepLight: o.whole("sleep_light"), SleepDeep: o.whole("sleep_deep"), SleepREM: o.whole("sleep_rem"),
		DurationToBedOut: o.whole("durationtobedout"), Completed: o.whole("completed"), MicMuted: o.whole("mic_muted"),
		InProgress: o.whole("in_progress"), SnoringEpisodes: o.whole("snoring_episodes"),
		SDANN: o.whole("sdann"), SDNN: o.whole("sdnn"), SDNN1: o.whole("sdnn_1"), SDNN5: o.whole("sdnn_5"),
		RMSSD: o.whole("rmssd"), ApneaMedicalResult: o.number("apnea_medical_result"),
		ApneaMedicalStatus: o.whole("apnea_medical_status"), AHIAsleepSum: o.whole("ahi_asleep_sum"),
		AHIAwakeSum: o.whole("ahi_awake_sum"), Raw: raw,
	}
	if o.bad {
		return Summary{}, invalid("summary member")
	}
	s.Trusted = times(now, s.StartDate, s.EndDate)
	return s, nil
}

// ActivityData is the JSON object of an activity upload, or the same fields sent as a form.
type ActivityData struct {
	WakeupDuration, LightSleepDuration, REMSleepDuration *int64
	DeepSleepDuration, WakeupCount, DurationToWakeup     *int64
	DurationToSleep, Snoring, SnoringEpisodeCount        *int64
	MvtActiveDuration                                    *int64
	HRAverage, HRMin, HRMax, RRAverage, RRMin, RRMax     *float64
	BreathingEventProbability, ApneaHypopneaIndex        *float64
	MvtScoreAvg, RMSSDStartAvg, RMSSDEndAvg              *float64
	ApneaActivated                                       *bool
	// Raw is the object as sent; nil when the fields came as a form.
	Raw json.RawMessage
}

// Activity is a /v2/activity request.
type Activity struct {
	Update bool
	// ActivityID names the activity of an update; it is the id our reply to the store gave.
	ActivityID                            string
	UserID, Model, Subcategory            *int64
	StartDate, EndDate                    *int64
	Completed, InProgress, SnoringEnabled *int64
	Trusted                               bool
	// Data is nil when the request carries none of the activity fields.
	Data *ActivityData
	// DebugData is "debug_data" when it is valid JSON.
	DebugData json.RawMessage
}

const maxActivityID = 64

// ParseActivity reads the form of /v2/activity (r.Kind is KindActivityStore or KindActivityUpdate).
// Which field carries the JSON object is not known: "data", "night_events" or else the first value
// that looks like one; the same fields sent directly as form values are read too.
func ParseActivity(r *Request, now time.Time) (Activity, error) {
	f := r.Form
	a := Activity{Update: r.Kind == KindActivityUpdate, ActivityID: f.Get("activityid")}
	if len(a.ActivityID) > maxActivityID || a.Update && a.ActivityID == "" {
		return Activity{}, invalid("activityid")
	}
	for key, dst := range map[string]**int64{
		"userid": &a.UserID, "model": &a.Model, "subcategory": &a.Subcategory, "startdate": &a.StartDate,
		"enddate": &a.EndDate, "completed": &a.Completed, "inprogress": &a.InProgress, "snoring_enabled": &a.SnoringEnabled,
	} {
		v, err := optInt(f, key)
		if err != nil {
			return Activity{}, err
		}
		*dst = v
	}
	a.Trusted = times(now, a.StartDate, a.EndDate)
	if d := f.Get("debug_data"); json.Valid([]byte(d)) {
		a.DebugData = json.RawMessage(d)
	}
	for _, key := range append([]string{"data", "night_events"}, f.Keys()...) {
		v := strings.TrimSpace(f.Get(key))
		if key == "debug_data" || !strings.HasPrefix(v, "{") {
			continue
		}
		data, err := parseActivityData(v)
		if err != nil {
			return Activity{}, err
		}
		a.Data = data
		break
	}
	if a.Data == nil {
		data, err := activityForm(f)
		if err != nil {
			return Activity{}, err
		}
		a.Data = data
	}
	return a, nil
}

func parseActivityData(data string) (*ActivityData, error) {
	o, raw, err := parseObject(data)
	if err != nil {
		return nil, err
	}
	d := &ActivityData{
		WakeupDuration: o.whole("wakeupduration"), LightSleepDuration: o.whole("lightsleepduration"),
		REMSleepDuration: o.whole("remsleepduration"), DeepSleepDuration: o.whole("deepsleepduration"),
		WakeupCount: o.whole("wakeupcount"), DurationToWakeup: o.whole("durationtowakeup"),
		DurationToSleep: o.whole("durationtosleep"), Snoring: o.whole("snoring"),
		SnoringEpisodeCount: o.whole("snoringepisodecount"), MvtActiveDuration: o.whole("mvt_active_duration"),
		HRAverage: o.number("hr_average"), HRMin: o.number("hr_min"), HRMax: o.number("hr_max"),
		RRAverage: o.number("rr_average"), RRMin: o.number("rr_min"), RRMax: o.number("rr_max"),
		BreathingEventProbability: o.number("breathing_event_probability"),
		ApneaHypopneaIndex:        o.number("apnea_hypopnea_index"),
		MvtScoreAvg:               o.number("mvt_score_avg"), RMSSDStartAvg: o.number("rmssd_start_avg"),
		RMSSDEndAvg: o.number("rmssd_end_avg"), ApneaActivated: o.flag("apnea_activated"), Raw: raw,
	}
	if o.bad {
		return nil, invalid("activity member")
	}
	return d, nil
}

var activityWhole = []string{
	"wakeupduration", "lightsleepduration", "remsleepduration", "deepsleepduration", "wakeupcount",
	"durationtowakeup", "durationtosleep", "snoring", "snoringepisodecount", "mvt_active_duration",
}

var activityNumbers = []string{
	"hr_average", "hr_min", "hr_max", "rr_average", "rr_min", "rr_max", "breathing_event_probability",
	"apnea_hypopnea_index", "mvt_score_avg", "rmssd_start_avg", "rmssd_end_avg",
}

// activityForm reads the activity fields sent directly in the form.
func activityForm(f scaleproto.Form) (*ActivityData, error) {
	d := &ActivityData{}
	set := false
	setWhole := func(dst **int64, key string) error {
		v, err := optInt(f, key)
		if err != nil {
			return err
		}
		if v != nil {
			set = true
		}
		*dst = v
		return nil
	}
	setNumber := func(dst **float64, key string) error {
		s := f.Get(key)
		if s == "" {
			return nil
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return invalid(key)
		}
		*dst = &v
		set = true
		return nil
	}
	wholeDst := []**int64{
		&d.WakeupDuration, &d.LightSleepDuration, &d.REMSleepDuration, &d.DeepSleepDuration, &d.WakeupCount,
		&d.DurationToWakeup, &d.DurationToSleep, &d.Snoring, &d.SnoringEpisodeCount, &d.MvtActiveDuration,
	}
	for i, key := range activityWhole {
		if err := setWhole(wholeDst[i], key); err != nil {
			return nil, err
		}
	}
	numberDst := []**float64{
		&d.HRAverage, &d.HRMin, &d.HRMax, &d.RRAverage, &d.RRMin, &d.RRMax, &d.BreathingEventProbability,
		&d.ApneaHypopneaIndex, &d.MvtScoreAvg, &d.RMSSDStartAvg, &d.RMSSDEndAvg,
	}
	for i, key := range activityNumbers {
		if err := setNumber(numberDst[i], key); err != nil {
			return nil, err
		}
	}
	if s := f.Get("apnea_activated"); s != "" {
		set = true
		switch s {
		case "true", "1":
			d.ApneaActivated = new(true)
		case "false", "0":
			d.ApneaActivated = new(false)
		default:
			return nil, invalid("apnea_activated")
		}
	}
	if !set {
		return nil, nil
	}
	return d, nil
}

// Event types the firmware and OpenThings' builds use.
const (
	EventInBed    = 74
	EventOutOfBed = 75
	EventAsleep   = 76
	EventAwake    = 77
)

// Event is a /v2/event action=fire request.
type Event struct {
	Type, Time  int64
	Trusted     bool
	UserID, TTL *int64
	// Data is the "data" object or value, "{}" when absent.
	Data json.RawMessage
}

// ParseEvent reads the form of /v2/event.
func ParseEvent(r *Request, now time.Time) (Event, error) {
	f := r.Form
	typ, err1 := optInt(f, "type")
	at, err2 := optInt(f, "epoch")
	user, err3 := optInt(f, "userid")
	ttl, err4 := optInt(f, "ttl_app")
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || typ == nil || at == nil ||
		*typ < 0 || *typ > 255 || *at < 0 || *at > math.MaxUint32 {
		return Event{}, invalid("event")
	}
	data := f.Get("data")
	if data == "" {
		data = "{}"
	}
	if len(data) > MaxBody || !json.Valid([]byte(data)) {
		return Event{}, invalid("event data")
	}
	return Event{Type: *typ, Time: *at, Trusted: TrustedTime(*at, now), UserID: user, TTL: ttl, Data: json.RawMessage(data)}, nil
}
