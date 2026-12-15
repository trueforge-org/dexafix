package estimate

import (
	"math"
	"sort"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// Covariates of the scale's error (an option, off by default).
//
// A scale's fat-free share of the weight moves with what the body did before the reading: food and
// drink, exercise, the day, the water split. For each group with enough readings, the share of a
// reading minus the mean share of the group's readings around it is explained with a small ridge
// regression (Huber loss, so a wild reading does not steer it) on
//
//   - the hour of the day (two harmonics),
//   - weekend or not,
//   - the hydration fraction (hydration over weight) against the person's median,
//   - the share of the water outside the cells (extracellular over total water) against its median,
//     when an extracellular water value was stored with the reading.
//
// Every reading is then moved to the conditions of a reference morning reading: its fat-free mass
// becomes weight × (share − (f(x) − f(x_ref))). It is a correction of the conditions the reading was
// taken in, not of the level of the scale: the level is still DEXA's to say.
const (
	// CovariateMinReadings is how many readings of a group (with a weight and a fat-free mass) it
	// takes to fit; with fewer the readings are left as they are.
	CovariateMinReadings = 60
	// covariateLambda is the ridge penalty on the standardised features.
	covariateLambda = 20.0
	// covariateIterations is the number of reweighting rounds of the Huber fit.
	covariateIterations = 8
	// huberK is the Huber threshold in spreads of the residuals.
	huberK = 1.345
	// huberFloor is the smallest Huber threshold: a share that is 0.2 points off is no outlier, even
	// when the other readings fit almost exactly.
	huberFloor = 0.002
)

const featureCount = 7

// covariateFeatures are the features of a reading: the raw values, centred on the group's median
// for the two water ones. hydration and ecwShare are zero when unknown.
func covariateFeatures(at time.Time, loc *time.Location, hydration, ecwShare float64) [featureCount]float64 {
	if loc == nil {
		loc = time.UTC
	}
	l := at.In(loc)
	hour := float64(l.Hour()) + float64(l.Minute())/60
	angle := 2 * math.Pi * hour / 24
	weekend := 0.0
	if l.Weekday() == time.Saturday || l.Weekday() == time.Sunday {
		weekend = 1
	}
	return [featureCount]float64{math.Sin(angle), math.Cos(angle), math.Sin(2 * angle), math.Cos(2 * angle), weekend, hydration, ecwShare}
}

// solve solves the linear system a·x = b by Gaussian elimination with partial pivoting. The ridge
// penalty on the diagonal keeps the systems it is used for positive definite, so none is singular.
func solve(a [][]float64, b []float64) []float64 {
	n := len(b)
	for c := 0; c < n; c++ {
		p := c
		for r := c + 1; r < n; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[p][c]) {
				p = r
			}
		}
		a[c], a[p], b[c], b[p] = a[p], a[c], b[p], b[c]
		for r := c + 1; r < n; r++ {
			m := a[r][c] / a[c][c]
			for k := c; k < n; k++ {
				a[r][k] -= m * a[c][k]
			}
			b[r] -= m * b[c]
		}
	}
	x := make([]float64, n)
	for r := n - 1; r >= 0; r-- {
		s := b[r]
		for k := r + 1; k < n; k++ {
			s -= a[r][k] * x[k]
		}
		x[r] = s / a[r][r]
	}
	return x
}

// covObs is one reading of a group in the fit.
type covObs struct {
	idx   int // index in the readings
	at    time.Time
	share float64
	w     float64
	feat  [featureCount]float64
	y     float64
	fit   bool // has enough neighbours to be part of the fit
}

// adjustForCovariates returns the readings with the fat-free mass of those in a group with enough
// readings moved to the conditions of a reference morning reading. water holds the extracellular
// water by the moment of the reading. The input is not changed.
func adjustForCovariates(readings []models.ScaleReading, water map[int64]float64, loc *time.Location) []models.ScaleReading {
	byGroup := map[group][]int{}
	for i := range readings {
		r := &readings[i]
		if _, ok := readingShare(r); !ok {
			continue
		}
		g := group{r.Method, r.AthleteMode}
		if g.method == "" {
			g.method = models.MethodScale
		}
		byGroup[g] = append(byGroup[g], i)
	}
	var out []models.ScaleReading
	for _, idx := range byGroup {
		if len(idx) < CovariateMinReadings {
			continue
		}
		if out == nil {
			out = append([]models.ScaleReading(nil), readings...)
		}
		adjustGroup(out, idx, water, loc)
	}
	if out == nil {
		return readings
	}
	return out
}

// adjustGroup fits and applies the correction to the readings idx (of one group) of out.
func adjustGroup(out []models.ScaleReading, idx []int, water map[int64]float64, loc *time.Location) {
	if loc == nil {
		loc = time.UTC
	}
	sort.SliceStable(idx, func(i, j int) bool { return out[idx[i]].MeasuredAt.Before(out[idx[j]].MeasuredAt) })
	obs := make([]covObs, len(idx))
	var hyd, ecw []float64
	hydOf := func(r *models.ScaleReading) (float64, bool) {
		if r.HydrationKg == nil || r.WeightKg == nil || *r.WeightKg <= 0 {
			return 0, false
		}
		return *r.HydrationKg / *r.WeightKg, true
	}
	ecwOf := func(r *models.ScaleReading) (float64, bool) {
		e, ok := water[r.MeasuredAt.Unix()]
		if !ok || r.HydrationKg == nil || *r.HydrationKg <= 0 {
			return 0, false
		}
		return e / *r.HydrationKg, true
	}
	for _, i := range idx {
		r := &out[i]
		if v, ok := hydOf(r); ok {
			hyd = append(hyd, v)
		}
		if v, ok := ecwOf(r); ok {
			ecw = append(ecw, v)
		}
	}
	medHyd, medECW := 0.0, 0.0
	if len(hyd) > 0 {
		medHyd = median(append([]float64(nil), hyd...))
	}
	if len(ecw) > 0 {
		medECW = median(append([]float64(nil), ecw...))
	}
	featuresOf := func(r *models.ScaleReading) [featureCount]float64 {
		h, e := 0.0, 0.0
		if v, ok := hydOf(r); ok {
			h = v - medHyd
		}
		if v, ok := ecwOf(r); ok {
			e = v - medECW
		}
		return covariateFeatures(r.MeasuredAt, loc, h, e)
	}
	for k, i := range idx {
		r := &out[i]
		s, _ := readingShare(r)
		obs[k] = covObs{idx: i, at: r.MeasuredAt, share: s, w: 1, feat: featuresOf(r)}
	}
	// target: the share against the mean share of the neighbours within OutlierWindow
	lo, hi := 0, 0
	for k := range obs {
		for obs[lo].at.Before(obs[k].at.Add(-OutlierWindow)) {
			lo++
		}
		for hi < len(obs) && !obs[hi].at.After(obs[k].at.Add(OutlierWindow)) {
			hi++
		}
		if hi-lo-1 < OutlierMinNeighbours {
			continue
		}
		near := make([]float64, 0, hi-lo-1)
		for j := lo; j < hi; j++ {
			if j != k {
				near = append(near, obs[j].share)
			}
		}
		// the mean of the neighbours that are not far from their median, so that one wild reading
		// does not move the target of the readings around it
		m := median(append([]float64(nil), near...))
		sum, n := 0.0, 0
		for _, v := range near {
			if math.Abs(v-m) <= OutlierFloorShare {
				sum += v
				n++
			}
		}
		obs[k].y, obs[k].fit = obs[k].share-sum/float64(n), true
	}
	var fitted []*covObs
	for k := range obs {
		if obs[k].fit {
			fitted = append(fitted, &obs[k])
		}
	}
	if len(fitted) < CovariateMinReadings {
		return
	}
	// standardise the features of the fitted readings
	var mean, sd [featureCount]float64
	for _, o := range fitted {
		for f := range mean {
			mean[f] += o.feat[f] / float64(len(fitted))
		}
	}
	for _, o := range fitted {
		for f := range sd {
			sd[f] += (o.feat[f] - mean[f]) * (o.feat[f] - mean[f]) / float64(len(fitted))
		}
	}
	for f := range sd {
		sd[f] = math.Sqrt(sd[f])
	}
	std := func(x [featureCount]float64) (z [featureCount]float64) {
		for f := range z {
			if sd[f] > 1e-9 {
				z[f] = (x[f] - mean[f]) / sd[f]
			}
		}
		return z
	}
	beta, icpt := make([]float64, featureCount), 0.0
	for it := 0; it < covariateIterations; it++ {
		// weighted ridge on centred data: the intercept is the weighted mean of the residual
		a := make([][]float64, featureCount)
		for f := range a {
			a[f] = make([]float64, featureCount)
			a[f][f] = covariateLambda
		}
		b := make([]float64, featureCount)
		sw, sy := 0.0, 0.0
		for _, o := range fitted {
			sw += o.w
			sy += o.w * o.y
		}
		icpt = sy / sw
		for _, o := range fitted {
			z := std(o.feat)
			for f := 0; f < featureCount; f++ {
				for g := 0; g < featureCount; g++ {
					a[f][g] += o.w * z[f] * z[g]
				}
				b[f] += o.w * z[f] * (o.y - icpt)
			}
		}
		beta = solve(a, b)
		// Huber weights from the residuals
		abs := make([]float64, len(fitted))
		for k, o := range fitted {
			z := std(o.feat)
			p := icpt
			for f := range z {
				p += beta[f] * z[f]
			}
			abs[k] = math.Abs(o.y - p)
		}
		c := huberK * madScale * median(append([]float64(nil), abs...)) // median sorts: keep abs in step with fitted
		c = math.Max(c, huberFloor)
		for k, o := range fitted {
			o.w = 1
			if abs[k] > c {
				o.w = c / abs[k]
			}
		}
	}
	// the reference: the median hour of the morning readings, a weekday, the median water split
	// (the first reading at or after MorningHour of each local day: what the estimates use, see
	// pickMorning)
	var mornings []float64
	firstOfDay := map[time.Time]time.Time{}
	for _, o := range obs {
		l := o.at.In(loc)
		if l.Hour() < MorningHour {
			continue
		}
		if first, ok := firstOfDay[localDay(o.at, loc)]; !ok || o.at.Before(first) {
			firstOfDay[localDay(o.at, loc)] = o.at
		}
	}
	for _, at := range firstOfDay {
		l := at.In(loc)
		mornings = append(mornings, float64(l.Hour())+float64(l.Minute())/60)
	}
	refHour := 7.0
	if len(mornings) > 0 {
		refHour = median(mornings)
	}
	angle := 2 * math.Pi * refHour / 24
	ref := std([featureCount]float64{math.Sin(angle), math.Cos(angle), math.Sin(2 * angle), math.Cos(2 * angle), 0, 0, 0})
	pred := func(z [featureCount]float64) float64 {
		p := 0.0
		for f := range z {
			p += beta[f] * z[f]
		}
		return p
	}
	base := pred(ref)
	for _, o := range obs {
		r := &out[o.idx]
		adj := o.share - (pred(std(o.feat)) - base)
		ffm := *r.WeightKg * adj
		r.FatFreeMassKg = &ffm
	}
}

// waterByTime maps the moment of a measurement to its extracellular water.
func waterByTime(ms []models.Measurement) map[int64]float64 {
	out := map[int64]float64{}
	for i := range ms {
		if v, ok := ms[i].Values["extracellular_water_kg"]; ok {
			out[ms[i].MeasuredAt.Unix()] = v
		}
	}
	return out
}
