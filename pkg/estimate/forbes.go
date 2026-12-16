package estimate

// The Forbes prior (calibration idea 8, docs/developer/08-calibration-ideas.md), an optional addition to the
// Kalman smoother (Options.Forbes).
//
// Without it the smoother's prediction for the share s = fat-free mass / weight is "it stays": a weight
// change is assumed to be lean in proportion to s, about 80 %. Forbes' rule says that a small change of
// weight splits as dFFM/dW = C/(C+FM), C = 10.4 kg, so about 35 to 55 % is lean. With a weight trend W
// and a strength λ in [0, 1] (0 is the plain smoother, 1 is the full rule) the share moves by
//
//	s_t = s_t-1 + λ·g_t·(f_t − s_t-1) + w,    g_t = (W_t − W_t-1)/W_t,  f_t the Forbes fraction
//
// which is linear in the state: a_t = 1 − λ·g_t on the share and a control u_t = λ·g_t·f_t. The fraction f_t
// is taken at the share of a first fit and then of the fit before it (two passes), so that the filter stays
// linear and EM monotone. λ is fitted per user by EM, pulled towards forbesPriorStrength by a prior (every
// user is fitted on their own data, nothing is pooled), so a person whose scans show that the lean mass held
// on a cut gets a small λ and the plain smoother. The weight change comes from a centred 28-day average: a
// day's weight carries water that moves with a few days' memory, and a prior fed with it only adds noise.

import (
	"math"
	"time"
)

const (
	forbesC             = 10.4 // kg: the constant of Forbes' rule in the body weight model of Chow and Hall
	forbesPriorStrength = 0.5  // the λ a user starts from and is pulled towards: the rule's weight should be modest
	forbesPriorWeight   = 2.0  // the prior of λ, in units of the data's own information (roughly a year of steady weight change)
	forbesPasses        = 2    // how often the linearisation point is moved to the share the last fit found
	forbesTrendHalf     = 14   // the weight trend is the average of the readings within this many days of a day ...
	forbesTrendMin      = 5    // ... when there are at least this many
)

// forbesPlan is what fitShare needs: the weight trend on its grid of days.
type forbesPlan struct{ wbar []float64 }

// forbesTerms are the per-day terms of the transition into day t (index 0 is unused).
type forbesTerms struct {
	g []float64 // the relative weight change
	f []float64 // the Forbes fraction
}

// buildForbesTerms works the terms out from the share of the last fit (per day) and the weight trend. A day
// without a weight trend gets no weight change, so the plain smoother's transition.
func buildForbesTerms(wbar, mean []float64) *forbesTerms {
	days := len(mean)
	ft := &forbesTerms{g: make([]float64, days), f: make([]float64, days)}
	for t := 1; t < days; t++ {
		w0, w1 := wbar[t-1], wbar[t]
		if !(w0 > 0 && w1 > 0) { // also false for NaN
			continue
		}
		ft.g[t] = (w1 - w0) / w1
		ft.f[t] = forbesC / (forbesC + max((1-mean[t-1])*w0, 0))
	}
	return ft
}

// weightTrendSeries is the weight trend on a grid of days from first: the centred 28-day average, with the
// gaps filled by a straight line and the ends held. It is all NaN when there is no weight.
func weightTrendSeries(weights map[time.Time]float64, first time.Time, days int) []float64 {
	y := make([]float64, days)
	for i := range y {
		y[i] = math.NaN()
		if w, ok := weights[first.Add(time.Duration(i)*dayDur)]; ok && w > 0 {
			y[i] = w
		}
	}
	avg := make([]float64, days)
	for i := range y {
		sum, n := 0.0, 0
		for j := max(i-forbesTrendHalf, 0); j <= min(i+forbesTrendHalf, days-1); j++ {
			if !math.IsNaN(y[j]) {
				sum += y[j]
				n++
			}
		}
		avg[i] = math.NaN()
		if n >= forbesTrendMin {
			avg[i] = sum / float64(n)
		}
	}
	return fillGaps(avg)
}

// fillGaps replaces NaN by a straight line between the neighbours, and holds the ends.
func fillGaps(y []float64) []float64 {
	out := append([]float64(nil), y...)
	prev := -1
	for i := range out {
		if math.IsNaN(out[i]) {
			continue
		}
		if prev == -1 {
			for j := 0; j < i; j++ {
				out[j] = out[i]
			}
		} else {
			for j := prev + 1; j < i; j++ {
				out[j] = out[prev] + (out[i]-out[prev])*float64(j-prev)/float64(i-prev)
			}
		}
		prev = i
	}
	for j := prev + 1; prev >= 0 && j < len(out); j++ {
		out[j] = out[prev]
	}
	return out
}
