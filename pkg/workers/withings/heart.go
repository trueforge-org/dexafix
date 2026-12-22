package withings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The heart data that does not come from getmeas: the ECG list and signals (Heart v2), the daily
// activity summary, the sleep summary and the heart rate through a day. Each is an extra, like the
// skin conductance: a failure only costs what it would have added, and the family is then left out of
// ImportResult.Families so that a day import does not delete what it could not see.

// The families of measurements an import can hold, the part of an external id before the colon (an
// id without a colon is the family "meas", the getmeas groups).
const (
	FamilyMeas     = models.FamilyMeas
	FamilyECG      = models.FamilyECG
	FamilyActivity = models.FamilyActivity
	FamilySleep    = models.FamilySleep
)

// ScopeActivity is the Withings scope that the activity, sleep and intraday calls need.
const ScopeActivity = "user.activity"

// Options of the import kind, set by an administrator on the workers page.
const (
	OptionRequestDelay = "request_delay_ms"
	OptionMaxECG       = "max_ecg_signals"
	OptionIntradayDays = "intraday_days"
)

// Defaults of those options.
const (
	DefaultRequestDelay = 300 * time.Millisecond
	DefaultMaxECG       = 100
	DefaultIntradayDays = 90
)

const (
	// ymdChunkDays is how many days one activity or sleep call covers: Withings allows 200.
	ymdChunkDays = 190
	// historyYears is how far back an import without a start looks for activity and sleep.
	historyYears = 10
	// maxExtraPages bounds the pages of one extra call.
	maxExtraPages = 200
)

// extras is what the heart calls found.
type extras struct {
	measurements []models.Measurement
	series       []models.Series
	families     []string
}

// extraOptions are the administrator's settings for the extra calls.
type extraOptions struct {
	delay        time.Duration
	maxECG       int
	intradayDays int
	known        map[string]bool // ids of the ECG signals the backend already holds
	zone         *time.Location
	hasActivity  bool // the connection was allowed the activity scope
}

// hasScope reports whether a scope string (comma or space separated) holds scope.
func hasScope(scopes, scope string) bool {
	for _, s := range strings.FieldsFunc(scopes, func(r rune) bool { return r == ',' || r == ' ' }) {
		if s == scope {
			return true
		}
	}
	return false
}

// pause waits for d or the end of the context.
func pause(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// fetchExtras runs the heart calls in [start, end] (zero times are open ends). A failed call leaves
// its family out; only a canceled context is an error.
func (w *Worker) fetchExtras(ctx context.Context, accessToken string, start, end time.Time, o extraOptions) (extras, error) {
	var x extras
	run := func(family string, call func() error) error {
		err := call()
		switch {
		case err == nil:
			if family != "" {
				x.families = append(x.families, family)
			}
		case ctx.Err() != nil:
			return err
		}
		return nil
	}
	if err := run(FamilyECG, func() error { return w.getECG(ctx, accessToken, start, end, o, &x) }); err != nil {
		return x, err
	}
	if !o.hasActivity {
		return x, nil
	}
	if err := run(FamilyActivity, func() error { return w.getActivity(ctx, accessToken, start, end, o, &x) }); err != nil {
		return x, err
	}
	if err := run(FamilySleep, func() error { return w.getSleep(ctx, accessToken, start, end, o, &x) }); err != nil {
		return x, err
	}
	if err := run("", func() error { return w.getIntraday(ctx, accessToken, start, end, o, &x) }); err != nil {
		return x, err
	}
	return x, nil
}

// ---- ECG: Heart v2 ----

type heartItem struct {
	DeviceID  string `json:"deviceid"`
	Timestamp int64  `json:"timestamp"`
	HeartRate *int   `json:"heart_rate"`
	ECG       *struct {
		SignalID int64 `json:"signalid"`
		Afib     *int  `json:"afib"`
	} `json:"ecg"`
	Raw json.RawMessage `json:"-"`
}

type heartListBody struct {
	Series []json.RawMessage `json:"series"`
	More   bool              `json:"more"`
	Offset int               `json:"offset"`
}

type heartSignalBody struct {
	Signal       []float64 `json:"signal"`
	SamplingHz   float64   `json:"sampling_frequency"`
	WearPosition *int      `json:"wearposition"`
}

// getECG lists the ECGs in [start, end] and fetches the signal of those the backend does not have
// yet, newest first, up to the administrator's cap.
func (w *Worker) getECG(ctx context.Context, accessToken string, start, end time.Time, o extraOptions, x *extras) error {
	var items []heartItem
	offset := 0
	for page := 0; ; page++ {
		if page >= maxExtraPages {
			return errors.New("withings heart list: too many pages")
		}
		form := url.Values{"action": {"list"}}
		setRange(form, "startdate", "enddate", start, end)
		if offset > 0 {
			form.Set("offset", strconv.Itoa(offset))
		}
		var b heartListBody
		if err := w.callRetry(ctx, "/v2/heart", accessToken, form, &b); err != nil {
			return err
		}
		for _, raw := range b.Series {
			var it heartItem
			if json.Unmarshal(raw, &it) != nil || it.Timestamp <= 0 {
				continue
			}
			it.Raw = compactRaw(raw)
			items = append(items, it)
		}
		if !b.More || len(items) > maxMeasureGroups {
			break
		}
		offset = b.Offset
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Timestamp > items[j].Timestamp })
	fetched := 0
	for _, it := range items {
		if it.ECG == nil || it.ECG.SignalID == 0 {
			continue
		}
		id := strconv.FormatInt(it.ECG.SignalID, 10)
		vals := map[string]float64{}
		if it.ECG.Afib != nil {
			vals["ecg_afib_class"] = float64(*it.ECG.Afib)
		}
		if it.HeartRate != nil && *it.HeartRate > 0 {
			vals["ecg_heart_rate_bpm"] = float64(*it.HeartRate)
		}
		if len(vals) > 0 {
			m := models.Measurement{
				MeasuredAt: time.Unix(it.Timestamp, 0).UTC(), Source: Provider, Method: models.MethodDevice,
				ExternalID: FamilyECG + ":" + id, Values: vals, Raw: it.Raw,
			}
			if it.DeviceID != "" {
				m.Device = &models.DeviceRef{ID: it.DeviceID}
			}
			x.measurements = append(x.measurements, m)
		}
		if o.known[id] || fetched >= o.maxECG {
			continue
		}
		fetched++
		if err := pause(ctx, o.delay); err != nil {
			return err
		}
		var sig heartSignalBody
		form := url.Values{"action": {"get"}, "signalid": {id}}
		if err := w.callRetry(ctx, "/v2/heart", accessToken, form, &sig); err != nil {
			if done := ctx.Err(); done != nil {
				// A refusal that arrived as the job ended: the end of the job is what is told.
				return fmt.Errorf("%w: %w", done, err)
			}
			continue // one signal that cannot be fetched is tried again with the next import
		}
		if len(sig.Signal) == 0 || len(sig.Signal) > models.MaxECGSamples || sig.SamplingHz <= 0 {
			continue
		}
		x.series = append(x.series, models.Series{
			Source: Provider, Kind: models.SeriesECG, ExternalID: id, MeasuredAt: time.Unix(it.Timestamp, 0).UTC(),
			SamplingHz: sig.SamplingHz, WearPosition: sig.WearPosition, Samples: sig.Signal, Values: vals,
		})
	}
	return nil
}

// ---- activity and sleep: by calendar day ----

type activityBody struct {
	Activities []json.RawMessage `json:"activities"`
	More       bool              `json:"more"`
	Offset     int               `json:"offset"`
}

type activityItem struct {
	Date     string   `json:"date"`
	Timezone string   `json:"timezone"`
	Average  *float64 `json:"hr_average"`
	Min      *float64 `json:"hr_min"`
	Max      *float64 `json:"hr_max"`
	Zone0    *float64 `json:"hr_zone_0"`
	Zone1    *float64 `json:"hr_zone_1"`
	Zone2    *float64 `json:"hr_zone_2"`
	Zone3    *float64 `json:"hr_zone_3"`
}

// ymdChunks splits [start, end] into spans of at most ymdChunkDays, as dates in zone. A zero start
// is historyYears back, a zero end is now.
func (w *Worker) ymdChunks(start, end time.Time, zone *time.Location) [][2]string {
	if end.IsZero() {
		end = w.now()
	}
	if start.IsZero() {
		start = end.AddDate(-historyYears, 0, 0)
	}
	first, last := start.In(zone), end.In(zone)
	// Days start at noon, so an end before noon would drop its own day.
	last = time.Date(last.Year(), last.Month(), last.Day(), 12, 0, 0, 0, zone)
	var out [][2]string
	for d := time.Date(first.Year(), first.Month(), first.Day(), 12, 0, 0, 0, zone); !d.After(last); {
		to := d.AddDate(0, 0, ymdChunkDays-1)
		if to.After(last) {
			to = last
		}
		out = append(out, [2]string{d.Format(dateLayout), to.Format(dateLayout)})
		d = to.AddDate(0, 0, 1)
	}
	return out
}

const dateLayout = "2006-01-02"

// getActivity fetches the daily heart rate summary of every day in [start, end].
func (w *Worker) getActivity(ctx context.Context, accessToken string, start, end time.Time, o extraOptions, x *extras) error {
	var found []models.Measurement
	for _, span := range w.ymdChunks(start, end, o.zone) {
		offset := 0
		for page := 0; ; page++ {
			if page >= maxExtraPages {
				return errors.New("withings getactivity: too many pages")
			}
			form := url.Values{
				"action": {"getactivity"}, "startdateymd": {span[0]}, "enddateymd": {span[1]},
				"data_fields": {"hr_average,hr_min,hr_max,hr_zone_0,hr_zone_1,hr_zone_2,hr_zone_3"},
			}
			if offset > 0 {
				form.Set("offset", strconv.Itoa(offset))
			}
			var b activityBody
			if err := w.callRetry(ctx, "/v2/measure", accessToken, form, &b); err != nil {
				return err
			}
			for _, raw := range b.Activities {
				if m, ok := mapActivity(raw, o.zone); ok {
					found = append(found, m)
				}
			}
			if !b.More {
				break
			}
			offset = b.Offset
		}
		if err := pause(ctx, o.delay); err != nil {
			return err
		}
	}
	x.measurements = append(x.measurements, found...)
	return nil
}

// rate is the value of a heart or breathing rate: a missing or zero one is no measurement.
func rate(v *float64) (float64, bool) {
	if v == nil || *v <= 0 {
		return 0, false
	}
	return math.Round(*v*10) / 10, true
}

func mapActivity(raw json.RawMessage, zone *time.Location) (models.Measurement, bool) {
	var it activityItem
	if json.Unmarshal(raw, &it) != nil {
		return models.Measurement{}, false
	}
	loc := zone
	if l, err := time.LoadLocation(it.Timezone); err == nil && it.Timezone != "" {
		loc = l
	}
	day, err := time.ParseInLocation(dateLayout, it.Date, loc)
	if err != nil {
		return models.Measurement{}, false
	}
	vals := map[string]float64{}
	for key, v := range map[string]*float64{"activity_hr_average_bpm": it.Average, "activity_hr_min_bpm": it.Min, "activity_hr_max_bpm": it.Max} {
		if r, ok := rate(v); ok {
			vals[key] = r
		}
	}
	for i, v := range []*float64{it.Zone0, it.Zone1, it.Zone2, it.Zone3} {
		if v != nil && *v >= 0 && *v <= 86400 {
			vals["activity_hr_zone_"+strconv.Itoa(i)+"_s"] = math.Round(*v)
		}
	}
	if len(vals) == 0 {
		return models.Measurement{}, false
	}
	return models.Measurement{
		MeasuredAt: time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, loc).UTC(), Source: Provider, Method: models.MethodDevice,
		ExternalID: FamilyActivity + ":" + it.Date, Values: vals, Timezone: it.Timezone, Raw: compactRaw(raw),
	}, true
}

type sleepBody struct {
	Series []json.RawMessage `json:"series"`
	More   bool              `json:"more"`
	Offset int               `json:"offset"`
}

type sleepItem struct {
	ID       int64  `json:"id"`
	Timezone string `json:"timezone"`
	End      int64  `json:"enddate"`
	Data     struct {
		HRAverage *float64 `json:"hr_average"`
		HRMin     *float64 `json:"hr_min"`
		HRMax     *float64 `json:"hr_max"`
		RRAverage *float64 `json:"rr_average"`
		RRMin     *float64 `json:"rr_min"`
		RRMax     *float64 `json:"rr_max"`
	} `json:"data"`
}

// getSleep fetches the summary of every night in [start, end].
func (w *Worker) getSleep(ctx context.Context, accessToken string, start, end time.Time, o extraOptions, x *extras) error {
	var found []models.Measurement
	for _, span := range w.ymdChunks(start, end, o.zone) {
		offset := 0
		for page := 0; ; page++ {
			if page >= maxExtraPages {
				return errors.New("withings sleep getsummary: too many pages")
			}
			form := url.Values{
				"action": {"getsummary"}, "startdateymd": {span[0]}, "enddateymd": {span[1]},
				"data_fields": {"hr_average,hr_min,hr_max,rr_average,rr_min,rr_max"},
			}
			if offset > 0 {
				form.Set("offset", strconv.Itoa(offset))
			}
			var b sleepBody
			if err := w.callRetry(ctx, "/v2/sleep", accessToken, form, &b); err != nil {
				return err
			}
			for _, raw := range b.Series {
				if m, ok := mapSleep(raw); ok {
					found = append(found, m)
				}
			}
			if !b.More {
				break
			}
			offset = b.Offset
		}
		if err := pause(ctx, o.delay); err != nil {
			return err
		}
	}
	x.measurements = append(x.measurements, found...)
	return nil
}

func mapSleep(raw json.RawMessage) (models.Measurement, bool) {
	var it sleepItem
	if json.Unmarshal(raw, &it) != nil || it.ID == 0 || it.End <= 0 {
		return models.Measurement{}, false
	}
	vals := map[string]float64{}
	for key, v := range map[string]*float64{
		"sleep_hr_average_bpm": it.Data.HRAverage, "sleep_hr_min_bpm": it.Data.HRMin, "sleep_hr_max_bpm": it.Data.HRMax,
		"sleep_rr_average": it.Data.RRAverage, "sleep_rr_min": it.Data.RRMin, "sleep_rr_max": it.Data.RRMax,
	} {
		if r, ok := rate(v); ok {
			vals[key] = r
		}
	}
	if len(vals) == 0 {
		return models.Measurement{}, false
	}
	return models.Measurement{
		MeasuredAt: time.Unix(it.End, 0).UTC(), Source: Provider, Method: models.MethodDevice,
		ExternalID: FamilySleep + ":" + strconv.FormatInt(it.ID, 10), Values: vals, Timezone: it.Timezone, Raw: compactRaw(raw),
	}, true
}

// ---- intraday heart rate ----

type intradayBody struct {
	Series map[string]struct {
		HeartRate *float64 `json:"heart_rate"`
	} `json:"series"`
}

// getIntraday fetches the heart rate through each day in [start, end], one call per day (Withings
// allows at most 24 hours), at most the administrator's number of days back from end.
func (w *Worker) getIntraday(ctx context.Context, accessToken string, start, end time.Time, o extraOptions, x *extras) error {
	if o.intradayDays <= 0 {
		return nil
	}
	if end.IsZero() {
		end = w.now()
	}
	last := end.In(o.zone)
	firstDay := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, o.zone).AddDate(0, 0, -(o.intradayDays - 1))
	if !start.IsZero() {
		if s := start.In(o.zone); time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, o.zone).After(firstDay) {
			firstDay = time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, o.zone)
		}
	}
	for day := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, o.zone); !day.Before(firstDay); day = day.AddDate(0, 0, -1) {
		next := day.AddDate(0, 0, 1)
		form := url.Values{
			"action": {"getintradayactivity"}, "data_fields": {"heart_rate"},
			"startdate": {strconv.FormatInt(day.Unix(), 10)}, "enddate": {strconv.FormatInt(next.Add(-time.Second).Unix(), 10)},
		}
		var b intradayBody
		if err := w.callRetry(ctx, "/v2/measure", accessToken, form, &b); err != nil {
			return err
		}
		if s, ok := mapIntraday(b, day); ok {
			x.series = append(x.series, s)
		}
		if err := pause(ctx, o.delay); err != nil {
			return err
		}
	}
	return nil
}

// mapIntraday turns the answer for one day into a series: points in time order, averaged in equal
// groups when there are more than models.MaxIntradayPoints.
func mapIntraday(b intradayBody, day time.Time) (models.Series, bool) {
	pts := make([]models.SeriesPoint, 0, len(b.Series))
	for ts, v := range b.Series {
		t, err := strconv.ParseInt(ts, 10, 64)
		if err != nil || v.HeartRate == nil || *v.HeartRate <= 0 || *v.HeartRate > 400 {
			continue
		}
		pts = append(pts, models.SeriesPoint{T: t, V: *v.HeartRate})
	}
	if len(pts) == 0 {
		return models.Series{}, false
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].T < pts[j].T })
	if n := len(pts); n > models.MaxIntradayPoints {
		size := (n + models.MaxIntradayPoints - 1) / models.MaxIntradayPoints
		var out []models.SeriesPoint
		for i := 0; i < n; i += size {
			group := pts[i:min(i+size, n)]
			sum := 0.0
			for _, p := range group {
				sum += p.V
			}
			out = append(out, models.SeriesPoint{T: group[0].T, V: math.Round(sum/float64(len(group))*10) / 10})
		}
		pts = out
	}
	return models.Series{
		Source: Provider, Kind: models.SeriesHRIntraday, ExternalID: day.Format(dateLayout), MeasuredAt: day.UTC(), Points: pts,
	}, true
}

// ---- helpers ----

// setRange sets a start and an end as Unix times, leaving out a zero one.
func setRange(form url.Values, startKey, endKey string, start, end time.Time) {
	if !start.IsZero() {
		form.Set(startKey, strconv.FormatInt(start.Unix(), 10))
	}
	if !end.IsZero() {
		form.Set(endKey, strconv.FormatInt(end.Unix(), 10))
	}
}

// compactRaw returns raw compacted, or nil when it is larger than models.MaxMeasurementRaw.
func compactRaw(raw json.RawMessage) json.RawMessage { return rawGroup(raw) }
