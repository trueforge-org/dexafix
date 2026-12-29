// Package sleepnight turns the minutes of a sleep mat into nights, scores and a bed state.
//
// It is pure: no I/O, no clock of its own and only the standard library. The meaning of the stage
// codes, the value ranges and both scores are assumptions that were not verified on a mat; they are
// described in docs/developer/39-wsm02-sleep-analysis.md. Nothing here is a diagnosis.
package sleepnight

import (
	"slices"
	"time"
)

// The stage codes of a minute.
const (
	StageAwake = 0
	StageLight = 1
	StageDeep  = 2
	StageREM   = 3
	StageEmpty = 15 // nobody on the mat
)

// Minute is one minute as a mat reports it. A nil field was not sent. Values are as sent, negative
// ones too.
type Minute struct {
	Time time.Time

	Stage, StillAwake *int
	// HR and RR are in tenths of beats and breaths per minute.
	HR, RR *int
	// RMSSD and SDNN are heart rate variability in milliseconds.
	RMSSD, SDNN, HRVQuality *int
	// Snoring is positive for a minute with snoring.
	Snoring              *int
	BreathingProbability *int
	AHI                  *int
	// AFib is a probability from 0 to 100.
	AFib     *int
	Movement *int
	Pressure *int
}

// InBed derives from the stage whether somebody was on the mat. It is not known without a stage
// or with a stage code this package does not know.
func (m Minute) InBed() (inBed, known bool) {
	if m.Stage == nil {
		return false, false
	}
	switch *m.Stage {
	case StageAwake, StageLight, StageDeep, StageREM:
		return true, true
	case StageEmpty:
		return false, true
	}
	return false, false
}

func (m Minute) occupied() bool {
	in, _ := m.InBed()
	return in
}

func (m Minute) asleep() bool {
	return m.occupied() && *m.Stage != StageAwake
}

// timeline returns the minutes with a known stage, ordered, at whole minutes and one per minute:
// of two rows for the same minute the later one in the input wins.
func timeline(minutes []Minute) []Minute {
	out := make([]Minute, 0, len(minutes))
	for _, m := range minutes {
		if _, known := m.InBed(); known {
			m.Time = m.Time.Truncate(time.Minute)
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(a, b Minute) int { return a.Time.Compare(b.Time) })
	n := 0
	for _, m := range out {
		if n > 0 && out[n-1].Time.Equal(m.Time) {
			out[n-1] = m
			continue
		}
		out[n] = m
		n++
	}
	return out[:n]
}
