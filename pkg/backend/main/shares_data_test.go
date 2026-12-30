package mainbackend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// secretText is in every free text of the seeded data: none of it is ever shared.
const secretText = "ZZSECRET"

// keyValue is the number of one value of the measurements, different for every key.
func keyValue() map[string]float64 {
	var keys []string
	for _, ks := range models.MeasurementSections {
		keys = append(keys, ks...)
	}
	keys = append(keys, "weight_kg", "fat_ratio_pct")
	slices.Sort(keys)
	out := map[string]float64{}
	for i, k := range slices.Compact(keys) {
		out[k] = 700001.5 + float64(i)*10
	}
	return out
}

const (
	recordingSample = 424242.5
	heartDayValue   = 191.0
	sleepHR         = 631 // tenths
)

func (r *shareRig) exec(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func f64(v float64) *float64 { return &v }

func scanAt(uid int64, day time.Time, weight float64) *models.DexaScan {
	return &models.DexaScan{
		UserID: uid, MeasuredAt: day, Facility: secretText + "-facility", Scanner: secretText + "-scanner", Notes: secretText + "-notes",
		Fasted: new(true), WeightKg: f64(weight), FatRatioPct: f64(21.25), FatMassKg: f64(16.5), FatFreeMassKg: f64(61.5),
		LeanMassKg: f64(58.25), BoneMassKg: f64(3.25), VisceralFatMassKg: f64(0.75), BMDGCm2: f64(1.15), TScore: f64(0.35), ZScore: f64(0.45),
		AndroidFatPct: f64(23.5), GynoidFatPct: f64(26.5),
	}
}

func reading(id string, at time.Time, weight float64) models.ScaleReading {
	return models.ScaleReading{
		MeasuredAt: at, Source: "withings", ExternalID: &id, Method: models.MethodScale, Notes: secretText + "-reading",
		WeightKg: f64(weight), FatRatioPct: f64(22.5), FatMassKg: f64(17.5), FatFreeMassKg: f64(60.5), MuscleMassKg: f64(57.5),
		HydrationKg: f64(44.5), BoneMassKg: f64(3.02), VisceralFatIndex: f64(5.5),
		Device: &models.DeviceRef{ID: secretText + "-device", Model: secretText + "-model"},
	}
}

func measurement(id, kind string, at time.Time, values map[string]float64) models.Measurement {
	return models.Measurement{
		MeasuredAt: at, Source: "withings", ExternalID: id, Method: models.MethodDevice, Kind: kind, Values: values,
		Device: &models.DeviceRef{ID: secretText + "-device", Model: secretText + "-model"}, Raw: json.RawMessage(`{"note":"` + secretText + `-raw"}`),
	}
}

// seedEverything gives the owner data of every kind, all recent.
func (r *shareRig) seedEverything(owner person) {
	t := r.t
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	today := now.Truncate(24 * time.Hour)
	r.exec(r.st.UpdateUserProfile(ctx, owner.ID, owner.Username, "Alex", "", owner.Email, f64(180)))
	var rs []models.ScaleReading
	for i := range 8 {
		rs = append(rs, reading(fmt.Sprint("r", i), today.AddDate(0, 0, -i).Add(8*time.Hour), 80+float64(i)/10))
	}
	_, err := r.st.UpsertScaleReadings(ctx, owner.ID, rs)
	r.exec(err)
	r.exec(r.st.CreateDexaScan(ctx, scanAt(owner.ID, today.AddDate(0, 0, -5), 79.875)))

	all := keyValue()
	bp := map[string]float64{"systolic_bp_mmhg": all["systolic_bp_mmhg"], "diastolic_bp_mmhg": all["diastolic_bp_mmhg"], "heart_pulse_bpm": all["heart_pulse_bpm"]}
	_, err = r.st.UpsertMeasurements(ctx, owner.ID, []models.Measurement{
		measurement("all", models.KindOther, now.Add(-3*time.Hour), all),
		measurement("bp", models.KindBloodPressure, now.Add(-4*time.Hour), bp),
	})
	r.exec(err)

	day := today.Format(dateLayout)
	_, err = r.st.UpsertSeries(ctx, owner.ID, []models.Series{
		{
			Source: "withings", Kind: models.SeriesECG, ExternalID: "e1", MeasuredAt: now.Add(-2 * time.Hour), SamplingHz: 300, Samples: []float64{recordingSample, 2},
			Values: map[string]float64{"ecg_afib_class": 1, "ecg_heart_rate_bpm": 66, "weight_kg": 800001.5},
			Device: &models.DeviceRef{ID: secretText + "-device", Model: secretText + "-model"},
		},
		{Source: "withings", Kind: models.SeriesHRIntraday, ExternalID: day, MeasuredAt: today, Points: []models.SeriesPoint{{T: today.Unix() + 5, V: heartDayValue}}},
	})
	r.exec(err)
	start := now.Truncate(time.Minute).Add(-20 * time.Hour)
	ms := make([]models.SleepMinute, 300)
	for i := range ms {
		ms[i] = models.SleepMinute{At: start.Add(time.Duration(i) * time.Minute).Unix(), Stage: new(1), HRTenths: new(sleepHR)}
	}
	_, err = r.b.body.c.PutSleep(ctx, bodyapi.DeviceRef(77), owner.ID, ms, nil)
	r.exec(err)
}

// raw is the answer of a route as it goes to the web process.
func (r *shareRig) raw(p person, path string) string {
	r.t.Helper()
	rep := r.send("192.0.2.10", "GET", fmt.Sprintf("/users/%d/%s", p.ID, path), nil, nil, sessionOf(p))
	if rep.Code != http.StatusOK {
		r.t.Fatalf("%s: %d %s", path, rep.Code, rep.body())
	}
	return rep.body()
}

func keysOf[V any](m map[string]V) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// THE test of this feature: each metric alone, over an owner who has data of every kind.
func TestEachMetricSharedAloneShowsThatMetricOnly(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")
	r.seedEverything(alex)
	id := r.shared(alex, sam, "weight_kg")
	all := keyValue()

	for _, m := range models.ShareMetrics {
		t.Run(m.Key, func(t *testing.T) {
			r.t = t
			r.exec(r.st.UpdateShare(context.Background(), alex.ID, id, []string{m.Key}, nil, nil))
			body := r.raw(sam, fmt.Sprintf("friends/%d", id))

			for _, bad := range []string{secretText, "facility", "scanner", "notes", "fasted", "device", "meta", `"raw"`, "taken_at", "athlete", "method", "calibration", "smoother", "height", "birth", `"sex"`} {
				if strings.Contains(body, bad) {
					t.Errorf("the answer holds %q:\n%.3000s", bad, body)
				}
			}
			var top map[string]json.RawMessage
			if err := json.Unmarshal([]byte(body), &top); err != nil {
				t.Fatal(err)
			}
			section := models.MeasurementSections[m.Key]
			want := []string{"share", "timezone"}
			switch {
			case m.Estimate:
				want = append(want, "days")
			case m.Key == models.ShareDexa:
				want = append(want, "scans")
			case m.Key == models.ShareSleepNights:
				want = append(want, "nights")
			case m.Key == models.ShareECG:
				want = append(want, "sections", "points", "ecgs")
			case m.Key == models.ShareDailyHeart:
				want = append(want, "sections", "points", "heart_day")
			default:
				want = append(want, "sections", "points")
			}
			slices.Sort(want)
			if got := keysOf(top); !slices.Equal(got, want) {
				t.Fatalf("parts %v, want %v\n%.2000s", got, want, body)
			}

			var d apiclient.FriendData
			if err := json.Unmarshal([]byte(body), &d); err != nil {
				t.Fatal(err)
			}
			for _, day := range d.Days {
				if got := keysOf(day.Values); !slices.Equal(got, []string{m.Key}) {
					t.Fatalf("day %v holds %v", day.Date, got)
				}
			}
			var days []struct {
				Values map[string]map[string]any `json:"values"`
			}
			if m.Estimate {
				if err := json.Unmarshal(top["days"], &days); err != nil {
					t.Fatal(err)
				}
			}
			for _, day := range days {
				for _, v := range day.Values {
					for _, k := range keysOf(v) {
						if k != "value" && k != "origin" && k != "sd" {
							t.Fatalf("a value holds %q", k)
						}
					}
				}
			}
			if m.Section {
				rows := d.Sections[m.Key]
				if len(d.Sections) != 1 || len(rows) == 0 {
					t.Fatalf("sections %v", keysOf(d.Sections))
				}
				for _, row := range rows {
					for k, v := range row.Values {
						if !slices.Contains(section, k) || v != all[k] {
							t.Errorf("row holds %s=%v", k, v)
						}
					}
				}
				if len(d.Points) == 0 {
					t.Error("no points")
				}
				for _, p := range d.Points {
					if !slices.Contains(section, p.Key) || p.V != all[p.Key] {
						t.Errorf("point %s=%v", p.Key, p.V)
					}
				}
			}
			// No number of a value that is not shared is anywhere.
			for k, v := range all {
				if !slices.Contains(section, k) && strings.Contains(body, strconv.FormatFloat(v, 'f', -1, 64)) {
					t.Errorf("the answer holds the value of %s", k)
				}
			}
			for name, c := range map[string]struct {
				number string
				shared bool
			}{
				"recording sample": {"424242", false},
				"recording weight": {"800001", false},
				"heart day":        {`"v":191`, m.Key == models.ShareDailyHeart},
				"sleep":            {"63.1", false}, // the heart rate of a night is not part of the nights
			} {
				if strings.Contains(body, c.number) != c.shared {
					t.Errorf("%s: shared %v\n%.2000s", name, c.shared, body)
				}
			}
			switch m.Key {
			case models.ShareDexa:
				if len(d.Scans) != 1 || *d.Scans[0].LeanMassKg != 58.25 || *d.Scans[0].GynoidFatPct != 26.5 {
					t.Errorf("scans %+v", d.Scans)
				}
			case models.ShareECG:
				if len(d.ECGs) != 1 || d.ECGs[0].Samples != nil || d.ECGs[0].N != 2 || len(d.ECGs[0].Values) != 2 {
					t.Errorf("ecgs %+v", d.ECGs)
				}
			case models.ShareSleepNights:
				if len(d.Nights) != 1 || d.Nights[0].DeviceRef != "" || d.Nights[0].Source != "Sleep mat" {
					t.Errorf("nights %+v", d.Nights)
				}
				if n := d.Nights[0]; n.HR != nil || n.RR != nil || n.RMSSD != nil || n.SDNN != nil || n.Movement != nil || n.AHI != nil || n.Breathing != nil ||
					n.SnoringMinutes != nil || n.AFib != nil || n.SleepScore.Components != nil || n.RecoveryScore.Components != nil {
					t.Errorf("a night says more than its times and scores: %+v", n)
				}
			}

			// The recording with its signal, for the ECG metric only.
			e, err := r.b.body.c.SeriesIDs(context.Background(), r.b.body.subject(alex.User), "withings", models.SeriesECG)
			if err != nil || len(e) != 1 {
				t.Fatal(e, err)
			}
			ss, _, err := r.b.body.Series(context.Background(), alex.User, bodyapi.Page{Kind: models.SeriesECG})
			r.exec(err)
			x, err := r.api.FriendECG(sam.ctx, sam.ID, id, ss[0].ID)
			if m.Key != models.ShareECG {
				wantShare(t, "recording", err, http.StatusNotFound)
				return
			}
			if err != nil || x.Samples[0] != recordingSample || len(x.Values) != 2 {
				t.Errorf("recording %+v %v", x, err)
			}
		})
	}
	r.t = t

	// The pulse of a blood pressure reading goes with it only when the heart rate is shared too.
	pulse := func(metrics ...string) (bp, hr []apiclient.FriendMeasurement) {
		r.exec(r.st.UpdateShare(context.Background(), alex.ID, id, metrics, nil, nil))
		d, err := r.api.Friend(sam.ctx, sam.ID, id, 0)
		r.exec(err)
		return d.Sections["blood-pressure"], d.Sections["heart-rate"]
	}
	bp, hr := pulse("blood-pressure", "heart-rate")
	found := false
	for _, row := range bp {
		if _, ok := row.Values["heart_pulse_bpm"]; ok {
			found = true
		}
	}
	if !found || len(hr) != 1 {
		t.Errorf("blood pressure %+v, heart rate %+v", bp, hr)
	}
	for _, row := range func() []apiclient.FriendMeasurement { b, _ := pulse("blood-pressure"); return b }() {
		if _, ok := row.Values["heart_pulse_bpm"]; ok {
			t.Error("the pulse went out without the heart rate being shared")
		}
	}

	// Everything together reads all parts.
	var every []string
	for _, m := range models.ShareMetrics {
		every = append(every, m.Key)
	}
	r.exec(r.st.UpdateShare(context.Background(), alex.ID, id, every, nil, nil))
	d, err := r.api.Friend(sam.ctx, sam.ID, id, 90)
	r.exec(err)
	if d.Down || len(d.Days) == 0 || len(d.Scans) == 0 || len(d.ECGs) == 0 || len(d.HeartDay) == 0 || len(d.Nights) == 0 || len(d.Sections) < 10 {
		t.Errorf("everything: down=%v days=%d scans=%d ecgs=%d heart=%d nights=%d sections=%d", d.Down, len(d.Days), len(d.Scans), len(d.ECGs), len(d.HeartDay), len(d.Nights), len(d.Sections))
	}
}

// Nothing from before the first shared day goes out, counted in the owner's time zone.
func TestNothingBeforeTheStartDateInTheOwnersTimeZone(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")
	ctx := context.Background()
	const zone = "Pacific/Auckland"
	r.exec(r.st.UpdateUserTimezone(ctx, alex.ID, zone))
	loc, err := time.LoadLocation(zone)
	r.exec(err)
	day := calendarDate(time.Now(), loc).AddDate(0, 0, -3)
	midnight := startOfDay(day, loc)
	before, after := midnight.Add(-time.Minute), midnight.Add(time.Minute)

	_, err = r.st.UpsertScaleReadings(ctx, alex.ID, []models.ScaleReading{reading("old", midnight.Add(-20*time.Hour), 91.5), reading("new", midnight.Add(9*time.Hour), 81.5)})
	r.exec(err)
	r.exec(r.st.CreateDexaScan(ctx, scanAt(alex.ID, day.AddDate(0, 0, -1), 91.25)))
	r.exec(r.st.CreateDexaScan(ctx, scanAt(alex.ID, day, 81.25)))
	_, err = r.st.UpsertMeasurements(ctx, alex.ID, []models.Measurement{
		measurement("b", models.KindTemperature, before, map[string]float64{"temperature_c": 91.125}),
		measurement("a", models.KindTemperature, after, map[string]float64{"temperature_c": 37.125}),
	})
	r.exec(err)
	_, err = r.st.UpsertSeries(ctx, alex.ID, []models.Series{
		{Source: "withings", Kind: models.SeriesECG, ExternalID: "b", MeasuredAt: before, SamplingHz: 300, Samples: []float64{1}},
		{Source: "withings", Kind: models.SeriesECG, ExternalID: "a", MeasuredAt: after, SamplingHz: 300, Samples: []float64{2}},
		{Source: "withings", Kind: models.SeriesHRIntraday, ExternalID: day.Format(dateLayout), MeasuredAt: midnight.Add(-2 * time.Hour),
			Points: []models.SeriesPoint{{T: before.Unix(), V: 191}, {T: after.Unix(), V: 61}}},
	})
	r.exec(err)
	var ms []models.SleepMinute
	for i := -240; i < 240; i++ {
		ms = append(ms, models.SleepMinute{At: midnight.Add(time.Duration(i) * time.Minute).Unix(), Stage: new(1), HRTenths: new(600)})
	}
	_, err = r.b.body.c.PutSleep(ctx, bodyapi.DeviceRef(77), alex.ID, ms, nil)
	r.exec(err)

	metrics := []string{"weight_kg", models.ShareDexa, "temperature", models.ShareECG, models.ShareDailyHeart, models.ShareSleepNights}
	id := r.create(alex, apiclient.ShareForm{Email: sam.Email, Metrics: metrics, Since: day.Format(dateLayout)})
	r.exec(r.api.AnswerShare(sam.ctx, sam.ID, id, apiclient.ShareAccept))
	d, err := r.api.Friend(sam.ctx, sam.ID, id, 0)
	r.exec(err)
	if d.Timezone != zone || len(d.Days) == 0 {
		t.Fatalf("%+v", d)
	}
	for _, x := range d.Days {
		if x.Date.Before(day) {
			t.Errorf("day %v", x.Date)
		}
	}
	if len(d.Scans) != 1 || *d.Scans[0].WeightKg != 81.25 {
		t.Errorf("scans %+v", d.Scans)
	}
	if rows := d.Sections["temperature"]; len(rows) != 1 || rows[0].Values["temperature_c"] != 37.125 {
		t.Errorf("rows %+v", rows)
	}
	for _, p := range d.Points {
		if p.T.Before(midnight) {
			t.Errorf("point %v", p)
		}
	}
	if len(d.ECGs) != 1 || !d.ECGs[0].At.Equal(after) {
		t.Errorf("ecgs %+v", d.ECGs)
	}
	if len(d.HeartDay) != 1 || d.HeartDay[0].V != 61 {
		t.Errorf("heart day %+v", d.HeartDay)
	}
	if len(d.Nights) != 1 || d.Nights[0].Start.Before(midnight) {
		t.Errorf("nights %+v", d.Nights)
	}
	ss, _, err := r.b.body.Series(ctx, alex.User, bodyapi.Page{Kind: models.SeriesECG})
	r.exec(err)
	for _, x := range ss {
		_, err := r.api.FriendECG(sam.ctx, sam.ID, id, x.ID)
		if x.MeasuredAt.Before(midnight) {
			wantShare(t, "old recording", err, http.StatusNotFound)
		} else if err != nil {
			t.Error(err)
		}
		// A heart-rate day is no recording.
	}
	hrs, _, err := r.b.body.Series(ctx, alex.User, bodyapi.Page{Kind: models.SeriesHRIntraday})
	r.exec(err)
	_, err = r.api.FriendECG(sam.ctx, sam.ID, id, hrs[0].ID)
	wantShare(t, "a day of heart rate as a recording", err, http.StatusNotFound)

	// days narrows further.
	d, err = r.api.Friend(sam.ctx, sam.ID, id, 1)
	r.exec(err)
	if len(d.Scans)+len(d.Sections)+len(d.ECGs) != 0 {
		t.Errorf("one day: %+v", d)
	}
}

// Rows are read over several pages until the table is full.
func TestAFriendsTablesAreBounded(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")
	id := r.shared(alex, sam, "temperature")
	var ms []models.Measurement
	for i := range apiclient.FriendRows + 10 {
		ms = append(ms, measurement(fmt.Sprint(i), models.KindTemperature, time.Now().Add(-time.Duration(i)*time.Hour), map[string]float64{"temperature_c": 36}))
	}
	// So many newer measurements of another kind of value that one page of the body service ends
	// before the table's rows begin.
	for i := range 600 {
		ms = append(ms, measurement(fmt.Sprint("w", i), models.KindScale, time.Now().Add(time.Duration(i)*time.Second-20*time.Minute), map[string]float64{"weight_kg": 70}))
	}
	ms[0].MeasuredAt = time.Now().Add(-30 * time.Minute)
	_, err := r.st.UpsertMeasurements(context.Background(), alex.ID, ms)
	r.exec(err)
	d, err := r.api.Friend(sam.ctx, sam.ID, id, 0)
	if err != nil || len(d.Sections["temperature"]) != apiclient.FriendRows {
		t.Fatalf("%d %v", len(d.Sections["temperature"]), err)
	}
}

func TestSharedNightsAreNewestFirst(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")
	id := r.shared(alex, sam, models.ShareSleepNights)
	var ms []models.SleepMinute
	for _, back := range []int{80, 20} {
		start := time.Now().UTC().Truncate(time.Minute).Add(-time.Duration(back) * time.Hour)
		for i := range 300 {
			ms = append(ms, models.SleepMinute{At: start.Add(time.Duration(i) * time.Minute).Unix(), Stage: new(1)})
		}
	}
	_, err := r.b.body.c.PutSleep(context.Background(), bodyapi.DeviceRef(77), alex.ID, ms, nil)
	r.exec(err)
	d, err := r.api.Friend(sam.ctx, sam.ID, id, 0)
	if err != nil || len(d.Nights) != 2 || !d.Nights[0].Start.After(d.Nights[1].Start) {
		t.Fatalf("%+v %v", d.Nights, err)
	}
	rep := r.send("192.0.2.10", "GET", fmt.Sprintf("/users/%d/friends/%d/ecg/x", sam.ID, id), nil, nil, sessionOf(sam))
	if rep.Code != http.StatusNotFound {
		t.Error(rep.Code)
	}
}

func TestStartOfDayWhereMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Date(2025, 9, 7, 0, 0, 0, 0, time.UTC)
	got := startOfDay(date, loc)
	if !calendarDate(got, loc).Equal(date) || calendarDate(got.Add(-time.Second), loc).Equal(date) {
		t.Errorf("%v", got)
	}
}
