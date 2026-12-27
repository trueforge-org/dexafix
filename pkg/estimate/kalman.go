package estimate

// The Kalman smoother (calibration idea 7, docs/developer/11-kalman-smoother.md).
//
// It is how the one value DEXA calibrates, the fat-free mass, is estimated. Pure maths, no I/O.
//
// The model works on the fat-free share s = fat-free mass / weight, because the weight is precise
// and stays the basis; the smoother never touches it. Per day the state is
//
//	x = [ s, b_1 … b_k ]   (the body's true share, and the bias of each scale group)
//
// and moves as a random walk: s with variance q_s per day, every bias with q_b per day. What is seen:
//
//	scale reading of group g:  y = s + b_g + noise(r_g)
//	DEXA scan:                 y = s + noise(r_dexa)
//
// so the scans are what pin the biases down, and without a scan every bias stays 0 and the result is
// the smoothed scale. A Kalman filter goes forward over the days, a Rauch–Tung–Striebel pass goes
// back, and the expectation-maximisation (EM) algorithm fits q_s, q_b and every r_g to the user's own
// data, pulled towards defaults by a prior so that a short history keeps them.

import (
	"math"
	"sort"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The defaults of the smoother and the strength of the prior around them. Every variance is in units
// of the share: 0.01 is one point of body fat %.
const (
	smootherScaleNoise = 0.0045 // sd of a scale reading's day-to-day noise: 0.45 points of body fat %, measured on a real export
	smootherDexaNoise  = 0.01   // sd of a scan's error: about 1 point of body fat %; fixed, a user has too few scans to fit it
	smootherShareDrift = 0.0015 // sd per day of the body's true share
	smootherBiasDrift  = 0.0003 // sd per day of a scale's bias: about 0.6 points of body fat % in a year
	smootherPriorShare = 0.1    // sd of the share before the first observation: nothing is known
	smootherPriorBias  = 0.05   // sd of a bias before the first scan
	smootherNoiseDays  = 30.0   // the prior on a noise variance weighs as much as this many days of readings
	smootherShareDays  = 10.0   // ... on the drift of the share, which the scans show only a few times, so it must not outweigh them
	smootherBiasDays   = 365.0  // ... on the drift of a bias, which only the scans show
	smootherMaxCycles  = 20     // at most this many cycles of accelerated EM (three rounds each)
	smootherTolerance  = 0.01   // EM stops when a round improves the log-likelihood by less than this: the likelihood is nearly flat there
)

// SmootherGroup is what the smoother learned about one scale (a method with an athlete mode).
type SmootherGroup struct {
	Method      string `json:"method"`
	AthleteMode bool   `json:"athlete_mode"`
	FatPlus5    bool   `json:"fat_plus5,omitempty"`
	// Readings is how many daily readings of the group went in.
	Readings int `json:"readings"`
	// Noise is the standard deviation of its day-to-day noise, as a share (0.01 is a point of body fat %).
	Noise float64 `json:"noise"`
	// Bias is what the group's readings are above the truth in fat-free share, on the last day, and
	// BiasSD its standard deviation. A scale that reads body fat 2.7 points too low has a bias of +0.027.
	Bias   float64 `json:"bias"`
	BiasSD float64 `json:"bias_sd"`
}

// SmootherFit is what the smoother found for a user, returned next to the estimates.
type SmootherFit struct {
	// Iterations is how many EM rounds ran.
	Iterations int `json:"iterations"`
	// Scans is how many DEXA scans were observations.
	Scans int `json:"scans"`
	// ShareDrift and BiasDrift are the standard deviations per day of the body's true share and of a
	// scale's bias, DexaNoise the fixed standard deviation of a scan; all as a share.
	ShareDrift float64         `json:"share_drift"`
	BiasDrift  float64         `json:"bias_drift"`
	DexaNoise  float64         `json:"dexa_noise"`
	Groups     []SmootherGroup `json:"groups"`
	// ForbesStrength is the weight of the Forbes prior the user's own data settled on (0 to 1); set only
	// when the prior was on.
	ForbesStrength *float64 `json:"forbes_strength,omitempty"`
}

// shareObs is one observation of the share on a day of the grid.
type shareObs struct {
	day int
	y   float64
	ri  int     // index of its noise variance: the group, or the number of groups for a scan
	bi  int     // index of the bias state it contains
	hb  float64 // 1 when it contains that bias (a scale reading), 0 for a scan
}

// shareFilter holds the observations and what the filter and the smoother computed.
type shareFilter struct {
	n, days int
	byDay   [][]shareObs
	x0, p0  []float64
	// Per day: the predicted and the filtered state (mean x, covariance p), the smoothed one, and the
	// gain c of the backward pass.
	xp, xf, xs []float64
	pp, pf, ps []float64
	cc         []float64
	// The Forbes prior (forbes.go): nil for the plain smoother. lambda is its strength, lambda0 what it is
	// pulled towards, q0 the share's drift variance of the last filter run, and sumDz and sumZZ what the
	// last expectations call found for the update of lambda.
	fb           *forbesTerms
	lambda       float64
	q0           float64
	sumDz, sumZZ float64
}

// trans is the transition of the share into day t: s_t = a·s_t-1 + u.
func (f *shareFilter) trans(t int) (a, u float64) {
	if f.fb == nil {
		return 1, 0
	}
	g := f.fb.g[t]
	return 1 - f.lambda*g, f.lambda * g * f.fb.f[t]
}

func newShareFilter(obs []shareObs, k, days int, mean0 float64) *shareFilter {
	n := 1 + k
	f := &shareFilter{n: n, days: days, byDay: make([][]shareObs, days), x0: make([]float64, n), p0: make([]float64, n*n)}
	for _, o := range obs {
		f.byDay[o.day] = append(f.byDay[o.day], o)
	}
	f.x0[0] = mean0
	f.p0[0] = smootherPriorShare * smootherPriorShare
	for i := 1; i < n; i++ {
		f.p0[i*n+i] = smootherPriorBias * smootherPriorBias
	}
	f.xp, f.xf, f.xs = make([]float64, days*n), make([]float64, days*n), make([]float64, days*n)
	f.pp, f.pf, f.ps = make([]float64, days*n*n), make([]float64, days*n*n), make([]float64, days*n*n)
	f.cc = make([]float64, days*n*n)
	return f
}

// filter runs the Kalman filter forward with the process variances q (one per state) and the noise
// variances r. Observations of one day are applied one after the other, which needs no matrix
// inverse. It returns the log-likelihood of the observations.
func (f *shareFilter) filter(q, r []float64) float64 {
	n, nn := f.n, f.n*f.n
	x := append([]float64(nil), f.x0...)
	p := append([]float64(nil), f.p0...)
	hp := make([]float64, n)
	ll := 0.0
	f.q0 = q[0]
	for t := 0; t < f.days; t++ {
		if t > 0 {
			if f.fb != nil {
				a, u := f.trans(t)
				x[0] = a*x[0] + u
				for j := 1; j < n; j++ {
					p[j] *= a
					p[j*n] *= a
				}
				p[0] *= a * a
			}
			for i := 0; i < n; i++ {
				p[i*n+i] += q[i]
			}
		}
		copy(f.xp[t*n:], x)
		copy(f.pp[t*nn:], p)
		for _, o := range f.byDay[t] {
			// H = e_0 + hb·e_bi, so hp = H·P (P is symmetric, so it is also P·Hᵀ).
			for j := 0; j < n; j++ {
				hp[j] = p[j] + o.hb*p[o.bi*n+j]
			}
			s := hp[0] + o.hb*hp[o.bi] + r[o.ri]
			v := o.y - x[0] - o.hb*x[o.bi]
			for i := 0; i < n; i++ {
				x[i] += hp[i] / s * v
				for j := 0; j < n; j++ {
					p[i*n+j] -= hp[i] * hp[j] / s
				}
			}
			ll -= 0.5 * (math.Log(2*math.Pi*s) + v*v/s)
		}
		copy(f.xf[t*n:], x)
		copy(f.pf[t*nn:], p)
	}
	return ll
}

// smooth is the Rauch–Tung–Striebel pass back over the days filter went through: the state of
// each day given all observations, before and after it.
func (f *shareFilter) smooth() {
	n, nn := f.n, f.n*f.n
	last := f.days - 1
	copy(f.xs[last*n:], f.xf[last*n:(last+1)*n])
	copy(f.ps[last*nn:], f.pf[last*nn:(last+1)*nn])
	d, e, g := make([]float64, nn), make([]float64, nn), make([]float64, nn)
	dx := make([]float64, n)
	for t := last - 1; t >= 0; t-- {
		pfT := f.pf[t*nn : (t+1)*nn]
		ppN := f.pp[(t+1)*nn : (t+2)*nn]
		psN := f.ps[(t+1)*nn : (t+2)*nn]
		c := f.cc[t*nn : (t+1)*nn]
		pfF := pfT // P_t|t · Fᵀ, with F the identity but for the share's a
		if f.fb != nil {
			a, _ := f.trans(t + 1)
			pfF = append([]float64(nil), pfT...)
			for i := 0; i < n; i++ {
				pfF[i*n] *= a
			}
		}
		matMul(pfF, inverseSPD(ppN, n), c, n)
		for i := 0; i < n; i++ {
			dx[i] = f.xs[(t+1)*n+i] - f.xp[(t+1)*n+i]
		}
		for i := 0; i < n; i++ {
			s := f.xf[t*n+i]
			for j := 0; j < n; j++ {
				s += c[i*n+j] * dx[j]
			}
			f.xs[t*n+i] = s
		}
		for i := range d {
			d[i] = psN[i] - ppN[i]
		}
		matMul(c, d, e, n)
		matMulT(e, c, g, n)
		for i := range g {
			f.ps[t*nn+i] = pfT[i] + g[i]
		}
	}
}

// expectations are the sums EM needs, from the smoothed states: the expected squared step of the
// share, the same summed over the biases, and per noise variance the expected squared residual and
// the number of observations.
func (f *shareFilter) expectations(k int) (stepShare, stepBias float64, resid []float64, count []float64) {
	n, nn := f.n, f.n*f.n
	f.sumDz, f.sumZZ = 0, 0
	for t := 1; t < f.days; t++ {
		c := f.cc[(t-1)*nn : t*nn]
		ps, psPrev := f.ps[t*nn:(t+1)*nn], f.ps[(t-1)*nn:t*nn]
		var lag0 float64
		for i := 0; i < n; i++ {
			lag := 0.0 // the (i,i) entry of Cov(x_t, x_t-1 | all) = Ps_t · Cᵀ
			for j := 0; j < n; j++ {
				lag += ps[i*n+j] * c[i*n+j]
			}
			a, u := 1.0, 0.0
			if i == 0 {
				a, u = f.trans(t)
				lag0 = lag
			}
			step := f.xs[t*n+i] - a*f.xs[(t-1)*n+i] - u
			e := step*step + ps[i*n+i] + a*a*psPrev[i*n+i] - 2*a*lag
			if i == 0 {
				stepShare += e
			} else {
				stepBias += e
			}
		}
		if f.fb != nil && f.fb.g[t] != 0 {
			// The share's step is λ·z + w with z = g·(f − s_t-1), linear in the latent s_t-1: the update of λ
			// is a weighted regression of the expected step on z.
			g, alpha := f.fb.g[t], f.fb.g[t]*f.fb.f[t]
			m0, v0, m1 := f.xs[(t-1)*n], psPrev[0], f.xs[t*n]
			ess, es0 := m1*m0+lag0, m0*m0+v0 // E[s_t·s_t-1], E[s_t-1²]
			w := 1 / f.q0
			f.sumDz += w * (alpha*(m1-m0) - g*(ess-es0))
			f.sumZZ += w * (alpha*alpha - 2*alpha*g*m0 + g*g*es0)
		}
	}
	resid, count = make([]float64, k+1), make([]float64, k+1)
	for t := 0; t < f.days; t++ {
		ps := f.ps[t*nn : (t+1)*nn]
		for _, o := range f.byDay[t] {
			v := o.y - f.xs[t*n] - o.hb*f.xs[t*n+o.bi]
			variance := ps[0] + 2*o.hb*ps[o.bi] + o.hb*ps[o.bi*n+o.bi]
			resid[o.ri] += v*v + variance
			count[o.ri]++
		}
	}
	return stepShare, stepBias, resid, count
}

// shareFit is the smoother's answer for every day of the grid.
type shareFit struct {
	mean, sd   []float64 // the share per day and its standard deviation
	bias       []float64 // per group, on the last day
	biasSD     []float64
	noise      []float64 // per group: sd of a reading's noise
	count      []float64 // per group: readings
	shareDrift float64
	biasDrift  float64
	iterations int
	lambda     float64 // the strength of the Forbes prior, 0 without it
}

// variances turns the parameters theta = [share drift, bias drift, noise of group 0 … k-1] (all
// variances) into the process variance of each state and the noise variance of each kind of
// observation (the last one is the scans', which is fixed).
func (f *shareFilter) variances(theta []float64, k int) (q, r []float64) {
	q = make([]float64, f.n)
	q[0] = theta[0]
	for i := 1; i < f.n; i++ {
		q[i] = theta[1]
	}
	r = append(append([]float64(nil), theta[2:2+k]...), smootherDexaNoise*smootherDexaNoise)
	return q, r
}

// run filters and smooths with theta and returns the log-likelihood.
func (f *shareFilter) run(theta []float64, k int) float64 {
	q, r := f.variances(theta, k)
	ll := f.filter(q, r)
	f.smooth()
	return ll
}

// emStep is one round of EM: it runs with theta and returns the parameters that the smoothed states
// ask for, and the log-likelihood of theta. Every M-step is the mean of the expected squared steps
// or residuals with the default added as if it had been seen for the prior's number of days, so a
// parameter without evidence keeps its default and is never zero.
func (f *shareFilter) emStep(theta []float64, k int) (next []float64, ll float64) {
	ll = f.run(theta, k)
	stepShare, stepBias, resid, count := f.expectations(k)
	steps := float64(f.days - 1)
	next = make([]float64, len(theta))
	next[0] = (smootherShareDays*smootherShareDrift*smootherShareDrift + stepShare) / (smootherShareDays + steps)
	if f.fb != nil {
		f.lambda = min(max((forbesPriorWeight*forbesPriorStrength+f.sumDz)/(forbesPriorWeight+f.sumZZ), 0), 1)
	}
	next[1] = (smootherBiasDays*smootherBiasDrift*smootherBiasDrift + stepBias/float64(max(k, 1))) / (smootherBiasDays + steps)
	for g := 0; g < k; g++ {
		next[2+g] = (smootherNoiseDays*smootherScaleNoise*smootherScaleNoise + resid[g]) / (smootherNoiseDays + count[g])
	}
	return next, ll
}

// squarem extrapolates along the last two EM steps (Varadhan and Roland, 2008), in the logarithm of
// the parameters, which keeps them positive. EM alone is slow here: most of the share is only seen
// through the few scans, so the likelihood is nearly flat along a ridge, and the extrapolation takes
// the steps of many rounds at once. The step length is bounded, and the caller keeps the result only
// when it is not worse than what EM got to.
func squarem(t0, t1, t2 []float64) []float64 {
	var rr, vv float64
	r, v := make([]float64, len(t0)), make([]float64, len(t0))
	for i := range t0 {
		r[i] = math.Log(t1[i]) - math.Log(t0[i])
		v[i] = math.Log(t2[i]) - math.Log(t1[i]) - r[i]
		rr += r[i] * r[i]
		vv += v[i] * v[i]
	}
	alpha := min(max(-math.Sqrt(rr)/max(math.Sqrt(vv), 1e-300), -50), -1)
	out := make([]float64, len(t0))
	for i := range t0 {
		x := math.Log(t0[i]) - 2*alpha*r[i] + alpha*alpha*v[i]
		out[i] = math.Exp(min(max(x, math.Log(1e-14)), 0)) // a variance of a share is far below 1
	}
	return out
}

// fitShare fits the model to obs (k groups, a grid of days; mean0 is the prior mean of the share) with
// accelerated EM, and smooths with the result.
func fitShare(obs []shareObs, k, days int, mean0 float64) shareFit {
	return fitShareAt(obs, k, days, mean0, nil, nil)
}

// fitShareWith is fitShare with the Forbes prior of plan (nil: none). The prior is linearised at the
// share of a plain fit, and again at the share of each fit that comes out of that (forbesPasses).
func fitShareWith(obs []shareObs, k, days int, mean0 float64, plan *forbesPlan) shareFit {
	fit := fitShareAt(obs, k, days, mean0, nil, nil)
	if plan == nil {
		return fit
	}
	for pass := 0; pass < forbesPasses; pass++ {
		fit = fitShareAt(obs, k, days, mean0, plan, &fit)
	}
	return fit
}

// fitShareAt is one fit; with a plan, the Forbes terms are worked out at the share of at.
func fitShareAt(obs []shareObs, k, days int, mean0 float64, plan *forbesPlan, at *shareFit) shareFit {
	n := 1 + k
	f := newShareFilter(obs, k, days, mean0)
	if plan != nil {
		f.fb = buildForbesTerms(plan.wbar, at.mean)
		f.lambda = forbesPriorStrength
	}
	theta := make([]float64, 2+k)
	theta[0], theta[1] = smootherShareDrift*smootherShareDrift, smootherBiasDrift*smootherBiasDrift
	for g := 0; g < k; g++ {
		theta[2+g] = smootherScaleNoise * smootherScaleNoise
	}
	iterations := 0
	for cycle := 0; cycle < smootherMaxCycles; cycle++ {
		t1, ll0 := f.emStep(theta, k)
		t2, ll1 := f.emStep(t1, k)
		t3, ll3 := f.emStep(squarem(theta, t1, t2), k)
		iterations += 3
		// The extrapolated step counts when it is at least as good as the first EM step; the gain of the
		// cycle is judged on the whole cycle, since one plain EM step is tiny along the ridge even far
		// from the best parameters.
		var gain float64
		theta, gain = t2, ll1-ll0
		if ll3 >= ll1 {
			theta, gain = t3, ll3-ll0
		}
		if gain < smootherTolerance {
			break
		}
	}
	f.run(theta, k)
	out := shareFit{
		mean: make([]float64, days), sd: make([]float64, days), bias: make([]float64, k), biasSD: make([]float64, k),
		noise: make([]float64, k), count: make([]float64, k), shareDrift: math.Sqrt(theta[0]), biasDrift: math.Sqrt(theta[1]), iterations: iterations,
	}
	if f.fb != nil {
		out.lambda = f.lambda
	}
	nn := n * n
	for t := 0; t < days; t++ {
		out.mean[t] = f.xs[t*n]
		out.sd[t] = math.Sqrt(max(f.ps[t*nn], 0))
	}
	last := days - 1
	for g := 0; g < k; g++ {
		out.bias[g] = f.xs[last*n+1+g]
		out.biasSD[g] = math.Sqrt(max(f.ps[last*nn+(1+g)*n+1+g], 0))
		out.noise[g] = math.Sqrt(theta[2+g])
	}
	for _, o := range obs {
		if o.ri < k {
			out.count[o.ri]++
		}
	}
	return out
}

// matMul sets out = a·b for n×n matrices in row-major order.
func matMul(a, b, out []float64, n int) {
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			s := 0.0
			for k := 0; k < n; k++ {
				s += a[i*n+k] * b[k*n+j]
			}
			out[i*n+j] = s
		}
	}
}

// matMulT sets out = a·bᵀ.
func matMulT(a, b, out []float64, n int) {
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			s := 0.0
			for k := 0; k < n; k++ {
				s += a[i*n+k] * b[j*n+k]
			}
			out[i*n+j] = s
		}
	}
}

// inverseSPD is the inverse of the symmetric positive definite n×n matrix a, by a Cholesky
// factorisation. The covariances it is used for are positive definite by construction (a
// covariance plus a positive process variance); a pivot that rounding made zero or negative is
// lifted to a tiny number instead of failing.
func inverseSPD(a []float64, n int) []float64 {
	l := make([]float64, n*n)
	for i := 0; i < n; i++ {
		for j := 0; j <= i; j++ {
			s := a[i*n+j]
			for k := 0; k < j; k++ {
				s -= l[i*n+k] * l[j*n+k]
			}
			if i == j {
				l[i*n+i] = math.Sqrt(max(s, 1e-18))
			} else {
				l[i*n+j] = s / l[j*n+j]
			}
		}
	}
	inv := make([]float64, n*n)
	y := make([]float64, n)
	for c := 0; c < n; c++ {
		for i := 0; i < n; i++ { // L·y = e_c
			s := 0.0
			if i == c {
				s = 1
			}
			for k := 0; k < i; k++ {
				s -= l[i*n+k] * y[k]
			}
			y[i] = s / l[i*n+i]
		}
		for i := n - 1; i >= 0; i-- { // Lᵀ·x = y
			s := y[i]
			for k := i + 1; k < n; k++ {
				s -= l[k*n+i] * inv[k*n+c]
			}
			inv[i*n+c] = s / l[i*n+i]
		}
	}
	return inv
}

// posteriorKeys are the values of a scan day that the smoother's estimate replaces: the fat-free
// mass and what is calculated from it. The scan's own value is kept as Value.Scan.
var posteriorKeys = map[string]bool{ffmKey: true, "fat_mass_kg": true, "fat_ratio_pct": true, "lean_mass_kg": true}

// shareInputs is what the smoother is built from; Compute has all of it.
type shareInputs struct {
	ffm, weight map[time.Time]map[group]float64  // the daily fat-free mass and weight per group
	dayWeight   map[time.Time]*float64           // the weight of each day, for a reading without one
	scans       map[time.Time]map[string]float64 // the DEXA values per scan day
	takenAt     map[time.Time]time.Time          // the moment of a scan day's scan, when it has one
	readings    []models.ScaleReading            // for the pairing of a scan with the nearest reading
	loc         *time.Location                   // the user's time zone
	today       time.Time                        // the last day of the series, or zero
	weights     map[time.Time]float64            // the weight of each day, for the Forbes prior
	forbes      bool                             // add the Forbes prior
}

// shareSmoother is the fitted model.
type shareSmoother struct {
	first    time.Time
	fit      shareFit
	info     SmootherFit
	scanDays []time.Time
	// owned is the scan days whose values the smoother's estimate replaces: those with a series of
	// fat-free mass (a scan far from any reading changes nothing about the days around it).
	owned map[time.Time]bool
}

// at is the smoothed share on day d and its standard deviation.
func (s *shareSmoother) at(d time.Time) (mean, sd float64, ok bool) {
	if d.Before(s.first) {
		return 0, 0, false
	}
	i := int(d.Sub(s.first) / dayDur)
	if i >= len(s.fit.mean) {
		return 0, 0, false
	}
	return s.fit.mean[i], s.fit.sd[i], true
}

// takes reports whether the smoother's value replaces the scan's of key on day d. Safe on nil.
func (s *shareSmoother) takes(d time.Time, key string) bool {
	return s != nil && s.owned[d] && posteriorKeys[key]
}

// claim marks the scan days that lie inside the fat-free mass series.
func (s *shareSmoother) claim(ffm *series) {
	if s == nil {
		return
	}
	for _, d := range s.scanDays {
		if _, ok := ffm.at(d); ok {
			s.owned[d] = true
		}
	}
}

// ffmValue replaces v, a day's fat-free mass from the (uncorrected) series, with the smoother's share
// times the day's weight; v is kept when the day has no share or weight.
func (s *shareSmoother) ffmValue(v Value, d time.Time, weight Value, haveWeight bool) Value {
	share, sd, ok := s.at(d)
	if !ok || !haveWeight {
		return v
	}
	v.V = share * weight.V
	band := sd * weight.V
	v.SD = &band
	v.Corrected = s.info.Scans > 0
	return v
}

// markScan labels the values of an owned scan day that the smoother replaced: they stay a DEXA day,
// and carry the scan's own value.
func (s *shareSmoother) markScan(vals map[string]Value, d time.Time, scan map[string]float64) {
	if s == nil || !s.owned[d] {
		return
	}
	for key := range posteriorKeys {
		if sv, ok := scan[key]; ok {
			if v, have := vals[key]; have {
				scanValue := sv
				v.Origin, v.Scan = OriginDexa, &scanValue
				vals[key] = v
			}
		}
	}
}

// summary is what the fit returns with the estimates; nil without a smoother.
func (s *shareSmoother) summary() *SmootherFit {
	if s == nil {
		return nil
	}
	f := s.info
	return &f
}

// smoothShare collects the observations of the fat-free share, fits the model and returns it; nil
// when there is no observation to go on.
func smoothShare(in shareInputs) *shareSmoother {
	type raw struct {
		day  time.Time
		g    group
		y    float64
		scan bool
	}
	var raws []raw
	for d, byGroup := range in.ffm {
		for g, ffm := range byGroup {
			w, haveW := in.weight[d][g]
			if m := in.dayWeight[d]; !haveW && m != nil {
				w, haveW = *m, true
			}
			if at, ok := in.takenAt[d]; ok { // the reading nearest to the scan, as in the factor's pairing
				if p, ok := nearestReading(in.readings, g, at, in.dayWeight, in.loc); ok {
					ffm = p.ffm
					if p.haveWeight {
						w, haveW = p.weight, true
					}
				}
			}
			if haveW && w > 0 && ffm > 0 {
				raws = append(raws, raw{day: d, g: g, y: ffm / w})
			}
		}
	}
	for d, v := range in.scans {
		target, ok := dexaFFM(v)
		if !ok {
			continue
		}
		w, haveW := dexaWeight(v, target)
		if m := in.dayWeight[d]; !haveW && m != nil {
			w, haveW = *m, true
		}
		if haveW && w > 0 {
			raws = append(raws, raw{day: d, y: target / w, scan: true})
		}
	}
	if len(raws) == 0 {
		return nil
	}
	// The grid runs from the first observation to the last, or today. Observations later than
	// tomorrow and further back than MaxSeriesDays are left out, as in buildSeries.
	last := raws[0].day
	for _, o := range raws {
		if o.day.After(last) {
			last = o.day
		}
	}
	hi := last
	if !in.today.IsZero() {
		hi = in.today.Add(dayDur)
	}
	kept := raws[:0]
	last = time.Time{}
	for _, o := range raws {
		if !o.day.After(hi) {
			kept = append(kept, o)
			if o.day.After(last) {
				last = o.day
			}
		}
	}
	end := last
	if in.today.After(end) {
		end = in.today
	}
	lo := end.Add(-(MaxSeriesDays - 1) * dayDur)
	raws, kept = kept, kept[:0]
	for _, o := range raws {
		if !o.day.Before(lo) {
			kept = append(kept, o)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	raws = kept
	first := raws[0].day
	for _, o := range raws {
		if o.day.Before(first) {
			first = o.day
		}
	}
	days := int(end.Sub(first)/dayDur) + 1

	// The groups, in a fixed order, so that the result does not depend on the order of a map.
	var groups []group
	seen := map[group]bool{}
	for _, o := range raws {
		if !o.scan && !seen[o.g] {
			seen[o.g] = true
			groups = append(groups, o.g)
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].method != groups[j].method {
			return groups[i].method < groups[j].method
		}
		return groups[i].before(groups[j])
	})
	index := make(map[group]int, len(groups))
	for i, g := range groups {
		index[g] = i
	}
	k := len(groups)
	obs := make([]shareObs, 0, len(raws))
	scanDays := map[time.Time]bool{}
	scans := 0
	for _, o := range raws {
		so := shareObs{day: int(o.day.Sub(first) / dayDur), y: o.y, ri: k}
		if o.scan {
			scans++
			scanDays[o.day] = true
		} else {
			so.ri = index[o.g]
			so.bi, so.hb = so.ri+1, 1
		}
		obs = append(obs, so)
	}
	sort.Slice(obs, func(i, j int) bool { // a day has at most one observation of a kind
		return obs[i].day < obs[j].day || (obs[i].day == obs[j].day && obs[i].ri < obs[j].ri)
	})
	mean0, n0 := 0.0, 0.0
	for _, o := range obs {
		if o.day == obs[0].day {
			mean0 += o.y
			n0++
		}
	}
	var plan *forbesPlan
	if in.forbes && len(in.weights) > 0 {
		plan = &forbesPlan{wbar: weightTrendSeries(in.weights, first, days)}
	}
	fit := fitShareWith(obs, k, days, mean0/n0, plan)

	s := &shareSmoother{first: first, fit: fit, owned: map[time.Time]bool{}}
	for d := range scanDays {
		s.scanDays = append(s.scanDays, d)
	}
	sort.Slice(s.scanDays, func(i, j int) bool { return s.scanDays[i].Before(s.scanDays[j]) })
	s.info = SmootherFit{
		Iterations: fit.iterations, Scans: scans,
		ShareDrift: fit.shareDrift, BiasDrift: fit.biasDrift, DexaNoise: smootherDexaNoise,
		Groups: make([]SmootherGroup, k),
	}
	if plan != nil {
		strength := fit.lambda
		s.info.ForbesStrength = &strength
	}
	for i, g := range groups {
		s.info.Groups[i] = SmootherGroup{
			Method: g.method, AthleteMode: g.athlete, FatPlus5: g.plus5, Readings: int(fit.count[i]),
			Noise: fit.noise[i], Bias: fit.bias[i], BiasSD: fit.biasSD[i],
		}
	}
	return s
}
