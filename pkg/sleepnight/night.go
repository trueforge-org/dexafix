package sleepnight

import "time"

// The limits that cut a stream of minutes into sessions.
const (
	// stayBreak is the longest time without an occupied minute that always stays in one session.
	stayBreak = 30 * time.Minute
	// returnBreak is the longest break after which a part without sleep still belongs to the
	// session around it.
	returnBreak = 45 * time.Minute
	// joinBreak and joinSpan limit which longer breaks are bridged.
	joinBreak = 3 * time.Hour
	joinSpan  = 14 * time.Hour
	// mainSleep is the sleep after which a session is over at the next break above stayBreak, so
	// that a later nap stays a nap.
	mainSleep = 4 * time.Hour
	// nightSleep is the sleep that makes a session a night and not a nap.
	nightSleep = 3 * time.Hour
	// onsetRun is the number of minutes asleep in a row that marks falling asleep.
	onsetRun = 10
	// maxUnknownLead is how much of the time before falling asleep or after waking up may be
	// missing before the duration is not reported.
	maxUnknownLead = 5 * time.Minute
)

// Kind says what a session was.
type Kind string

// The kinds of session.
const (
	KindNight Kind = "night" // at least three hours asleep
	KindNap   Kind = "nap"   // some sleep, less than a night
	KindRest  Kind = "rest"  // in bed, never asleep
)

// Session is one stay on the mat, with its breaks.
type Session struct {
	Kind Kind
	// Start is the first occupied minute, End the end of the last one.
	Start, End time.Time

	// InBed is Awake plus Asleep. OutOfBed is empty-mat time between Start and End, Unknown the
	// time without data.
	InBed, Asleep, Awake, OutOfBed, Unknown time.Duration
	Light, Deep, REM                        time.Duration

	// SleepOnset and FinalWake are nil for a session without sleep.
	SleepOnset, FinalWake *time.Time
	// TimeToSleep runs from Start to SleepOnset, TimeToWakeUp from FinalWake to End. Each is nil
	// without sleep or when too much of it is missing.
	TimeToSleep, TimeToWakeUp *time.Duration
	// Interruptions counts the times awake or out of bed between falling asleep and FinalWake.
	Interruptions int
	// AwakeAfterOnset is the time awake or out of bed between falling asleep and FinalWake.
	AwakeAfterOnset time.Duration

	// HR is in beats per minute, RR in breaths per minute, RMSSD and SDNN in milliseconds. Each
	// is nil when no minute had a value in range.
	HR, RR, RMSSD, SDNN *Stats
	Movement            *Stats
	// SnoringTime is nil when no minute said anything about snoring.
	SnoringTime *time.Duration
	// AHI and Breathing are the mat's values as sent; negative ones count as missing.
	AHI, Breathing *Stats
	// AFib is nil when no minute asleep had a value from 0 to 100.
	AFib *AFib

	SleepScore, RecoveryScore Score
}

// Sessions cuts minutes into sessions, oldest first. The input may be in any order.
func Sessions(minutes []Minute) []Session {
	all := timeline(minutes)
	var parts []span
	for i, m := range all {
		if !m.occupied() {
			continue
		}
		if n := len(parts); n > 0 && m.Time.Sub(all[parts[n-1].last].Time.Add(time.Minute)) <= stayBreak {
			parts[n-1].last = i
		} else {
			parts = append(parts, span{first: i, last: i})
		}
		if m.asleep() {
			parts[len(parts)-1].asleep += time.Minute
		}
	}
	var joined []span
	for _, p := range parts {
		if n := len(joined); n > 0 && joins(all, joined[n-1], p) {
			joined[n-1].last = p.last
			joined[n-1].asleep += p.asleep
			continue
		}
		joined = append(joined, p)
	}
	var out []Session
	for _, p := range joined {
		out = append(out, analyse(all[p.first:p.last+1]))
	}
	return out
}

// span is a run of the timeline that starts and ends with an occupied minute.
type span struct {
	first, last int
	asleep      time.Duration
}

func joins(all []Minute, a, b span) bool {
	brk := all[b.first].Time.Sub(all[a.last].Time.Add(time.Minute))
	length := all[b.last].Time.Add(time.Minute).Sub(all[a.first].Time)
	if brk > joinBreak || length > joinSpan || a.asleep >= mainSleep {
		return false
	}
	return brk <= returnBreak || a.asleep > 0 && b.asleep > 0
}

func analyse(ms []Minute) Session {
	s := Session{Start: ms[0].Time, End: ms[len(ms)-1].Time.Add(time.Minute)}
	for _, m := range ms {
		if !m.occupied() {
			s.OutOfBed += time.Minute
			continue
		}
		s.InBed += time.Minute
		switch *m.Stage {
		case StageAwake:
			s.Awake += time.Minute
		case StageLight:
			s.Light += time.Minute
		case StageDeep:
			s.Deep += time.Minute
		default:
			s.REM += time.Minute
		}
	}
	s.Asleep = s.Light + s.Deep + s.REM
	s.Unknown = s.End.Sub(s.Start) - s.InBed - s.OutOfBed
	switch {
	case s.Asleep >= nightSleep:
		s.Kind = KindNight
	case s.Asleep > 0:
		s.Kind = KindNap
	default:
		s.Kind = KindRest
	}
	if s.Asleep > 0 {
		s.sleepTimes(ms)
	}
	s.vitals(ms)
	s.SleepScore = sleepScore(&s)
	s.RecoveryScore = recoveryScore(&s, ms)
	return s
}

func (s *Session) sleepTimes(ms []Minute) {
	onset, last := onsetIndex(ms), 0
	for i, m := range ms {
		if m.asleep() {
			last = i
		}
	}
	s.SleepOnset = new(ms[onset].Time)
	s.FinalWake = new(ms[last].Time.Add(time.Minute))
	s.TimeToSleep = knownStretch(s.Start, *s.SleepOnset, onset)
	s.TimeToWakeUp = knownStretch(*s.FinalWake, s.End, len(ms)-1-last)
	interrupted := false
	for _, m := range ms[onset : last+1] {
		if m.asleep() {
			interrupted = false
			continue
		}
		s.AwakeAfterOnset += time.Minute
		if !interrupted {
			s.Interruptions++
			interrupted = true
		}
	}
}

// onsetIndex is the first minute of the first onsetRun minutes asleep in a row, or the first
// minute asleep when no run is that long. ms must hold a minute asleep.
func onsetIndex(ms []Minute) int {
	first, start, run := -1, 0, 0
	for i, m := range ms {
		if !m.asleep() {
			run = 0
			continue
		}
		if first < 0 {
			first = i
		}
		if run == 0 || m.Time.Sub(ms[i-1].Time) != time.Minute {
			start, run = i, 0
		}
		if run++; run == onsetRun {
			return start
		}
	}
	return first
}

// knownStretch is the length of from..to, or nil when too little of it has data.
func knownStretch(from, to time.Time, rows int) *time.Duration {
	d := to.Sub(from)
	if d-time.Duration(rows)*time.Minute > maxUnknownLead {
		return nil
	}
	return &d
}
