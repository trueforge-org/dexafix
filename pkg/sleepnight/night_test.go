package sleepnight

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 3, 1, 22, 0, 0, 0, time.UTC)

// night builds synthetic minutes. gap is time without data.
type night struct {
	at time.Time
	ms []Minute
}

func build() *night { return &night{at: t0} }

func (n *night) add(minutes, stage int, edit ...func(*Minute)) *night {
	for range minutes {
		m := Minute{Time: n.at, Stage: new(stage)}
		for _, e := range edit {
			e(&m)
		}
		n.ms = append(n.ms, m)
		n.at = n.at.Add(time.Minute)
	}
	return n
}

func (n *night) gap(minutes int) *night {
	n.at = n.at.Add(time.Duration(minutes) * time.Minute)
	return n
}

func mins(n int) time.Duration { return time.Duration(n) * time.Minute }

func vitals(hr, rmssd int) func(*Minute) {
	return func(m *Minute) {
		m.HR, m.RR, m.RMSSD, m.SDNN, m.HRVQuality = new(hr), new(140), new(rmssd), new(60), new(1)
		m.Snoring, m.AHI, m.BreathingProbability, m.AFib, m.Movement = new(0), new(2), new(10), new(5), new(3)
	}
}

func TestInBedIsDerivedFromTheStage(t *testing.T) {
	for name, c := range map[string]struct {
		stage        *int
		inBed, known bool
	}{
		"none": {nil, false, false}, "awake": {new(0), true, true}, "rem": {new(3), true, true},
		"empty": {new(15), false, true}, "unknown code": {new(7), false, false},
	} {
		in, known := Minute{Stage: c.stage}.InBed()
		if in != c.inBed || known != c.known {
			t.Errorf("%s: got %v %v", name, in, known)
		}
	}
}

func TestSessionsAreCut(t *testing.T) {
	type want struct {
		kind   Kind
		asleep time.Duration
	}
	for name, c := range map[string]struct {
		n    *night
		want []want
	}{
		"nothing":                       {build(), nil},
		"only an empty mat":             {build().add(100, 15), nil},
		"rows without a usable stage":   {build().add(10, 9), nil},
		"rest":                          {build().add(40, 0), []want{{KindRest, 0}}},
		"nap":                           {build().add(30, 1), []want{{KindNap, mins(30)}}},
		"night":                         {build().add(200, 1).add(60, 15), []want{{KindNight, mins(200)}}},
		"short break stays one":         {build().add(100, 1).add(30, 15).add(100, 2), []want{{KindNight, mins(200)}}},
		"longer break is bridged":       {build().add(100, 1).gap(120).add(100, 2), []want{{KindNight, mins(200)}}},
		"very long break splits":        {build().add(100, 1).gap(181).add(100, 2), []want{{KindNap, mins(100)}, {KindNap, mins(100)}}},
		"nap after a full night":        {build().add(250, 1).add(31, 15).add(30, 1), []want{{KindNight, mins(250)}, {KindNap, mins(30)}}},
		"evening sit-down stays apart":  {build().add(20, 0).gap(60).add(200, 1), []want{{KindRest, 0}, {KindNight, mins(200)}}},
		"quick return without sleep":    {build().add(100, 1).add(40, 15).add(5, 0), []want{{KindNap, mins(100)}}},
		"too long together stays apart": {build().add(200, 0).add(200, 1).gap(170).add(300, 1), []want{{KindNight, mins(200)}, {KindNight, mins(300)}}},
	} {
		var got []want
		for _, s := range Sessions(c.n.ms) {
			got = append(got, want{s.Kind, s.Asleep})
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestANightIsAddedUp(t *testing.T) {
	n := build().
		add(10, 0).add(3, 1).add(5, 0). // a short doze is not falling asleep
		add(120, 1).add(4, 0).add(100, 2).add(6, 15).add(110, 3).add(7, 0).gap(3).add(2, 15).add(1, 0).
		add(60, 1).add(12, 0).add(50, 15)
	got := Sessions(n.ms)
	if len(got) != 1 {
		t.Fatalf("sessions: %d", len(got))
	}
	s := got[0]
	if !s.Start.Equal(t0) || !s.End.Equal(t0.Add(mins(443))) {
		t.Errorf("span: %v %v", s.Start, s.End)
	}
	durations := []time.Duration{s.InBed, s.Asleep, s.Awake, s.OutOfBed, s.Unknown, s.Light, s.Deep, s.REM, s.AwakeAfterOnset}
	want := []time.Duration{mins(432), mins(393), mins(39), mins(8), mins(3), mins(183), mins(100), mins(110), mins(20)}
	if !slices.Equal(durations, want) {
		t.Errorf("durations: %v, want %v", durations, want)
	}
	if !s.SleepOnset.Equal(t0.Add(mins(18))) || !s.FinalWake.Equal(t0.Add(mins(431))) {
		t.Errorf("onset %v wake %v", s.SleepOnset, s.FinalWake)
	}
	if *s.TimeToSleep != mins(18) || *s.TimeToWakeUp != mins(12) || s.Interruptions != 3 {
		t.Errorf("to sleep %v, to wake up %v, interruptions %d", *s.TimeToSleep, *s.TimeToWakeUp, s.Interruptions)
	}
}

func TestFallingAsleepWithoutALongRun(t *testing.T) {
	// Nine minutes, a gap, nine minutes: no run of ten, so the first minute asleep counts.
	s := Sessions(build().add(4, 0).add(9, 1).gap(1).add(9, 1).ms)[0]
	if *s.TimeToSleep != mins(4) {
		t.Errorf("time to sleep %v", *s.TimeToSleep)
	}
}

func TestDurationsWithMissingDataAreNotReported(t *testing.T) {
	s := Sessions(build().add(1, 0).gap(20).add(200, 1).gap(20).add(1, 0).ms)[0]
	if s.TimeToSleep != nil || s.TimeToWakeUp != nil {
		t.Errorf("got %v %v", s.TimeToSleep, s.TimeToWakeUp)
	}
	if s.Unknown != mins(40) || s.Awake != mins(2) {
		t.Errorf("unknown %v awake %v: a gap is not time awake", s.Unknown, s.Awake)
	}
}

func TestOrderAndRepeatedRowsDoNotMatter(t *testing.T) {
	n := build().add(200, 1, vitals(600, 40))
	want := Sessions(n.ms)
	mixed := slices.Clone(n.ms)
	slices.Reverse(mixed)
	// An earlier row of a minute is replaced by the later one, whatever its seconds.
	mixed = append([]Minute{{Time: t0.Add(30 * time.Second), Stage: new(0)}}, mixed...)
	if got := Sessions(mixed); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestVitalsUseOnlyValuesInRange(t *testing.T) {
	n := build().
		add(1, 1, vitals(500, 20)).
		add(1, 2, vitals(700, 40)).
		add(1, 1, vitals(349, 4), func(m *Minute) {
			m.RR, m.SDNN, m.Snoring, m.AHI, m.BreathingProbability, m.AFib, m.Movement =
				new(59), new(251), new(1), new(-1), new(-2), new(-1), new(-1)
		}).
		add(1, 1, vitals(1501, 90), func(m *Minute) { m.HRVQuality, m.AFib = new(0), new(101) }).
		add(1, 0, func(m *Minute) { m.RMSSD, m.AFib, m.Snoring = new(30), new(99), new(-1) }).
		add(1, 1, func(m *Minute) { m.AFib = new(50) }).
		add(1, 15, vitals(600, 100))
	n.add(1, 1)
	s := Sessions(n.ms)[0]
	for name, c := range map[string]struct {
		got  *Stats
		want Stats
	}{
		"hr": {s.HR, Stats{50, 60, 70, 2}}, "rr": {s.RR, Stats{14, 14, 14, 3}},
		"rmssd": {s.RMSSD, Stats{20, 30, 40, 3}}, "sdnn": {s.SDNN, Stats{60, 60, 60, 2}},
		"movement": {s.Movement, Stats{3, 3, 3, 3}}, "ahi": {s.AHI, Stats{2, 2, 2, 3}},
		"breathing": {s.Breathing, Stats{10, 10, 10, 3}},
	} {
		if c.got == nil || *c.got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, c.got, c.want)
		}
	}
	if *s.SnoringTime != mins(1) {
		t.Errorf("snoring %v", *s.SnoringTime)
	}
	if want := (AFib{Max: 50, High: mins(1), Covered: mins(3)}); *s.AFib != want {
		t.Errorf("afib %+v", *s.AFib)
	}
}

func TestMissingVitalsAreNil(t *testing.T) {
	s := Sessions(build().add(10, 1).ms)[0]
	if s.HR != nil || s.RR != nil || s.RMSSD != nil || s.SDNN != nil || s.Movement != nil ||
		s.AHI != nil || s.Breathing != nil || s.AFib != nil || s.SnoringTime != nil {
		t.Errorf("got %+v", s)
	}
}

func components(s Score) map[string]float64 {
	out := map[string]float64{}
	for _, c := range s.Components {
		out[c.Name] = math.Round(c.Value*10) / 10
	}
	return out
}

func TestScores(t *testing.T) {
	snore := func(m *Minute) { m.Snoring = new(1) }
	// 450 minutes in bed: 10 awake, then 440 asleep with 90 deep and 90 REM.
	full := build().
		add(10, 0, vitals(600, 37)).
		add(100, 1, vitals(600, 37)).
		add(90, 2, vitals(540, 37)).
		add(90, 3, vitals(600, 37)).
		add(160, 1, vitals(600, 37), snore)
	s := Sessions(full.ms)[0]
	// Start 60, calmest 54: a drop of 10 percent. Snoring 160 of 450 minutes.
	sleep := map[string]float64{"duration": 97.8, "depth": 100, "continuity": 100, "time_to_sleep": 100}
	rec := map[string]float64{"variability": 40, "heart_settling": 100, "breathing": 56.4, "restfulness": 93.3}
	if got := components(s.SleepScore); !reflect.DeepEqual(got, sleep) || *s.SleepScore.Value != 99 {
		t.Errorf("sleep %v %v", *s.SleepScore.Value, got)
	}
	if got := components(s.RecoveryScore); !reflect.DeepEqual(got, rec) || *s.RecoveryScore.Value != 69 {
		t.Errorf("recovery %v %v", *s.RecoveryScore.Value, got)
	}
}

func TestPartsWithoutDataAreLeftOut(t *testing.T) {
	// A gap before falling asleep, variability only and no breathing values.
	s := Sessions(build().add(1, 0).gap(10).add(200, 1, func(m *Minute) { m.RMSSD = new(70) }).ms)[0]
	if _, ok := components(s.SleepScore)["time_to_sleep"]; ok || s.SleepScore.Value == nil {
		t.Errorf("sleep %+v", s.SleepScore)
	}
	got := components(s.RecoveryScore)
	if len(got) != 2 || got["variability"] != 100 {
		t.Errorf("recovery %v", got)
	}
	// Breathing without any snoring value.
	s = Sessions(build().add(200, 1, func(m *Minute) { m.RMSSD, m.AHI = new(70), new(5) }).ms)[0]
	if got := components(s.RecoveryScore)["breathing"]; got != 80 {
		t.Errorf("breathing %v", got)
	}
}

func TestNoScoreWhenTheDataIsTooThin(t *testing.T) {
	for name, c := range map[string]struct {
		n               *night
		sleep, recovery string
	}{
		"nap":              {build().add(60, 1), ReasonNotNight, ReasonNotNight},
		"mostly missing":   {build().add(100, 1).gap(100).add(100, 1), ReasonThinData, ReasonThinData},
		"no heart signals": {build().add(200, 1), "", ReasonThinData},
	} {
		s := Sessions(c.n.ms)[0]
		if s.SleepScore.Reason != c.sleep || s.RecoveryScore.Reason != c.recovery {
			t.Errorf("%s: %q %q", name, s.SleepScore.Reason, s.RecoveryScore.Reason)
		}
		if (s.SleepScore.Value == nil) != (c.sleep != "") || s.RecoveryScore.Value != nil {
			t.Errorf("%s: values %v %v", name, s.SleepScore.Value, s.RecoveryScore.Value)
		}
	}
}

func TestCurrentState(t *testing.T) {
	awakeFlag := func(m *Minute) { m.StillAwake = new(1) }
	for name, c := range map[string]struct {
		n     *night
		after int // minutes from the end of the data to now
		state State
		since int // minutes from t0
	}{
		"no data":               {build(), 0, StateUnknown, -1},
		"empty":                 {build().add(10, 1).add(3, 15), 0, StateAway, 10},
		"empty and stale":       {build().add(3, 15), 25, StateUnknown, -1},
		"awake":                 {build().add(10, 1).add(2, 0), 0, StateAwake, 10},
		"just dropped off":      {build().add(10, 0).add(4, 1), 0, StateFallingAsleep, 10},
		"asleep":                {build().add(10, 0).add(5, 1).add(5, 2), 30, StateAsleep, 10},
		"asleep and stale":      {build().add(20, 1), 45, StateUnknown, -1},
		"still flagged awake":   {build().add(10, 1, awakeFlag), 0, StateFallingAsleep, 0},
		"a gap restarts a run":  {build().add(10, 1).gap(1).add(2, 1), 0, StateFallingAsleep, 11},
		"future rows are noise": {build().add(10, 0).gap(60).add(1, 15), -61, StateAwake, 0},
		"only future rows":      {build().gap(60).add(1, 1), -61, StateUnknown, -1},
	} {
		got := CurrentState(c.n.ms, c.n.at.Add(mins(c.after)))
		want := BedState{State: c.state}
		if c.since >= 0 {
			want.Since = t0.Add(mins(c.since))
		}
		if got != want {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
}
