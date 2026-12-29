package sleepnight

import "time"

// The ranges a value must lie in to be used.
const (
	minHRTenths, maxHRTenths = 350, 1500
	minRRTenths, maxRRTenths = 60, 400
	minHRV, maxHRV           = 5, 250
	maxAFib                  = 100
	// afibHigh is the probability from which a minute counts as high.
	afibHigh = 50
)

// Stats summarises the minutes that had a usable value.
type Stats struct {
	Min, Avg, Max float64
	Minutes       int
}

// AFib summarises the probability the mat sends for minutes asleep. It is a number from a mat,
// not a finding about a person.
type AFib struct {
	Max     int
	High    time.Duration // time at 50 or more
	Covered time.Duration // time asleep with a value
}

type collector struct {
	min, max, sum float64
	n             int
}

func (c *collector) add(v float64) {
	if c.n == 0 || v < c.min {
		c.min = v
	}
	if c.n == 0 || v > c.max {
		c.max = v
	}
	c.sum += v
	c.n++
}

func (c *collector) stats() *Stats {
	if c.n == 0 {
		return nil
	}
	return &Stats{Min: c.min, Avg: c.sum / float64(c.n), Max: c.max, Minutes: c.n}
}

func within(v *int, lo, hi int) bool { return v != nil && *v >= lo && *v <= hi }

func heartRate(m Minute) (float64, bool) {
	if !within(m.HR, minHRTenths, maxHRTenths) {
		return 0, false
	}
	return float64(*m.HR) / 10, true
}

func (s *Session) vitals(ms []Minute) {
	var hr, rr, rmssd, sdnn, movement, ahi, breathing collector
	var snoring time.Duration
	var snoringKnown bool
	var afib AFib
	for _, m := range ms {
		if !m.occupied() {
			continue
		}
		if v, ok := heartRate(m); ok {
			hr.add(v)
		}
		if within(m.RR, minRRTenths, maxRRTenths) {
			rr.add(float64(*m.RR) / 10)
		}
		// A quality of zero or less says the variability of this minute is not usable.
		if m.HRVQuality == nil || *m.HRVQuality > 0 {
			if within(m.RMSSD, minHRV, maxHRV) {
				rmssd.add(float64(*m.RMSSD))
			}
			if within(m.SDNN, minHRV, maxHRV) {
				sdnn.add(float64(*m.SDNN))
			}
		}
		if m.Movement != nil && *m.Movement >= 0 {
			movement.add(float64(*m.Movement))
		}
		if m.AHI != nil && *m.AHI >= 0 {
			ahi.add(float64(*m.AHI))
		}
		if m.BreathingProbability != nil && *m.BreathingProbability >= 0 {
			breathing.add(float64(*m.BreathingProbability))
		}
		if m.Snoring != nil && *m.Snoring >= 0 {
			snoringKnown = true
			if *m.Snoring > 0 {
				snoring += time.Minute
			}
		}
		if m.asleep() && within(m.AFib, 0, maxAFib) {
			afib.Covered += time.Minute
			afib.Max = max(afib.Max, *m.AFib)
			if *m.AFib >= afibHigh {
				afib.High += time.Minute
			}
		}
	}
	s.HR, s.RR, s.RMSSD, s.SDNN = hr.stats(), rr.stats(), rmssd.stats(), sdnn.stats()
	s.Movement, s.AHI, s.Breathing = movement.stats(), ahi.stats(), breathing.stats()
	if snoringKnown {
		s.SnoringTime = &snoring
	}
	if afib.Covered > 0 {
		s.AFib = &afib
	}
}
