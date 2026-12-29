package sleepnight

import (
	"math"
	"time"
)

// The names of the parts of the scores.
const (
	ComponentDuration    = "duration"
	ComponentDepth       = "depth"
	ComponentContinuity  = "continuity"
	ComponentTimeToSleep = "time_to_sleep"

	ComponentVariability  = "variability"
	ComponentHeartSettles = "heart_settling"
	ComponentBreathing    = "breathing"
	ComponentRestfulness  = "restfulness"
)

// Why a score has no value.
const (
	ReasonNotNight  = "not a night"
	ReasonThinData  = "not enough data"
	minCoverage     = 0.8
	fullSleep       = 450 * time.Minute
	fullDepth       = 180 * time.Minute
	minVariability  = 30 // minutes with RMSSD
	minHeartMinutes = 60 // minutes with a heart rate while asleep
	heartWindow     = 30 // minutes averaged for heart settling
)

// Component is one part of a score, from 0 to 100.
type Component struct {
	Name   string
	Value  float64
	Weight int
}

// Score is a number from 0 to 100 made of components. Value is nil when there is none, and Reason
// then says why. It is DexaFix's own summary of a night and not a medical measure.
type Score struct {
	Value      *int
	Reason     string
	Components []Component
}

func clamp(v float64) float64 { return math.Max(0, math.Min(100, v)) }

// scorable says why a session gets no score, or "".
func scorable(s *Session) string {
	if s.Kind != KindNight {
		return ReasonNotNight
	}
	if float64(s.InBed+s.OutOfBed) < minCoverage*float64(s.End.Sub(s.Start)) {
		return ReasonThinData
	}
	return ""
}

// combine is the weighted mean of the components there are.
func combine(parts []Component) Score {
	sum, weight := 0.0, 0
	for _, p := range parts {
		sum += p.Value * float64(p.Weight)
		weight += p.Weight
	}
	return Score{Value: new(int(math.Round(sum / float64(weight)))), Components: parts}
}

func sleepScore(s *Session) Score {
	if why := scorable(s); why != "" {
		return Score{Reason: why}
	}
	parts := []Component{
		{ComponentDuration, clamp(100 * float64(s.Asleep) / float64(fullSleep)), 40},
		{ComponentDepth, clamp(100 * float64(s.Deep+s.REM) / float64(fullDepth)), 20},
		{ComponentContinuity, clamp(100 - 8*float64(s.Interruptions) - s.AwakeAfterOnset.Minutes()), 25},
	}
	if s.TimeToSleep != nil {
		// Full up to 20 minutes, nothing from 60.
		parts = append(parts, Component{ComponentTimeToSleep, clamp(100 - 2.5*(s.TimeToSleep.Minutes()-20)), 15})
	}
	return combine(parts)
}

func recoveryScore(s *Session, ms []Minute) Score {
	if why := scorable(s); why != "" {
		return Score{Reason: why}
	}
	var parts []Component
	if s.RMSSD != nil && s.RMSSD.Minutes >= minVariability {
		// 15 ms or less is 0, 70 ms or more is 100.
		parts = append(parts, Component{ComponentVariability, clamp(100 * (s.RMSSD.Avg - 15) / 55), 35})
	}
	if drop, ok := heartDrop(ms); ok {
		// A drop of 10 percent or more is 100.
		parts = append(parts, Component{ComponentHeartSettles, clamp(10 * drop), 30})
	}
	if len(parts) == 0 {
		return Score{Reason: ReasonThinData}
	}
	if s.AHI != nil {
		snoring := 0.0
		if s.SnoringTime != nil {
			snoring = 100 * float64(*s.SnoringTime) / float64(s.InBed)
		}
		parts = append(parts, Component{ComponentBreathing, clamp(100 - 4*s.AHI.Avg - snoring), 20})
	}
	disturbed := float64(s.Awake+s.OutOfBed) / float64(s.InBed+s.OutOfBed)
	parts = append(parts, Component{ComponentRestfulness, clamp(100 - 300*disturbed), 15})
	return combine(parts)
}

// heartDrop is by how many percent the calmest stretch asleep lies below the heart rate at the
// start of the session.
func heartDrop(ms []Minute) (float64, bool) {
	var first, asleep []float64
	for _, m := range ms {
		v, ok := heartRate(m)
		if !ok || !m.occupied() {
			continue
		}
		if len(first) < heartWindow {
			first = append(first, v)
		}
		if m.asleep() {
			asleep = append(asleep, v)
		}
	}
	if len(asleep) < minHeartMinutes {
		return 0, false
	}
	start := 0.0
	for _, v := range first {
		start += v
	}
	start /= float64(len(first))
	sum, low := 0.0, math.Inf(1)
	for i, v := range asleep {
		sum += v
		if i >= heartWindow {
			sum -= asleep[i-heartWindow]
		}
		if i >= heartWindow-1 {
			low = math.Min(low, sum/heartWindow)
		}
	}
	return 100 * (start - low) / start, true
}
