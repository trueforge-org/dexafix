package estimate

import (
	"math"
	"sort"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// Outlier detection: a reading far from the other readings of its group around it (a guest on the
// scale, a reading of someone else) is left out, not averaged in. A reading is compared with the
// median of the readings of its own group within OutlierWindow, itself left out, and it is an
// outlier when it is further away than OutlierK times the spread of such differences in the group
// (1.4826 × the median absolute deviation, which one wild reading cannot move), and further than a
// floor that keeps a very steady series from calling normal noise an outlier.
const (
	// OutlierWindow is how far on each side of a reading its neighbours are looked for.
	OutlierWindow = 72 * time.Hour
	// OutlierMinNeighbours is how many neighbours a reading needs to be judged; with fewer it is kept.
	OutlierMinNeighbours = 3
	// OutlierK is the number of spreads away from the neighbours' median that makes an outlier.
	OutlierK = 5.0
	// OutlierFloorKg and OutlierFloorShare are the smallest differences that count: 3 kg of weight,
	// and 0.04 (4 points) of fat-free share of the weight.
	OutlierFloorKg    = 3.0
	OutlierFloorShare = 0.04
)

// madScale makes the median absolute deviation comparable to a standard deviation.
const madScale = 1.4826

// readingShare is a reading's fat-free share of its own weight, when it has both.
func readingShare(r *models.ScaleReading) (float64, bool) {
	if r.WeightKg == nil || *r.WeightKg <= 0 {
		return 0, false
	}
	ffm := scaleGet(r, ffmKey, nil)
	if ffm == nil {
		return 0, false
	}
	return *ffm / *r.WeightKg, true
}

// outlierFlags marks, for the readings of one group in time order, those far from their neighbours
// in the value val gives (ok false: the reading has none and is neither judged nor a neighbour).
func outlierFlags(rs []*models.ScaleReading, val func(*models.ScaleReading) (float64, bool), floor float64, flagged map[*models.ScaleReading]bool) {
	type point struct {
		r *models.ScaleReading
		v float64
	}
	var pts []point
	for _, r := range rs {
		if v, ok := val(r); ok {
			pts = append(pts, point{r, v})
		}
	}
	diffs := make([]float64, len(pts))
	judged := make([]bool, len(pts))
	lo, hi := 0, 0
	for i, p := range pts {
		for pts[lo].r.MeasuredAt.Before(p.r.MeasuredAt.Add(-OutlierWindow)) {
			lo++
		}
		for hi < len(pts) && !pts[hi].r.MeasuredAt.After(p.r.MeasuredAt.Add(OutlierWindow)) {
			hi++
		}
		if hi-lo-1 < OutlierMinNeighbours {
			continue
		}
		near := make([]float64, 0, hi-lo-1)
		for j := lo; j < hi; j++ {
			if j != i {
				near = append(near, pts[j].v)
			}
		}
		diffs[i], judged[i] = p.v-median(near), true
	}
	var abs []float64
	for i, ok := range judged {
		if ok {
			abs = append(abs, math.Abs(diffs[i]))
		}
	}
	if len(abs) == 0 {
		return
	}
	limit := math.Max(OutlierK*madScale*median(abs), floor)
	for i, ok := range judged {
		if ok && math.Abs(diffs[i]) > limit {
			flagged[pts[i].r] = true
		}
	}
}

// dropOutliers returns the readings without those far from the other readings of their group, in
// the weight or in the fat-free share of the weight. The input is not changed.
func dropOutliers(readings []models.ScaleReading) []models.ScaleReading {
	byGroup := map[group][]*models.ScaleReading{}
	for i := range readings {
		r := &readings[i]
		g := group{r.Method, r.AthleteMode}
		if g.method == "" {
			g.method = models.MethodScale
		}
		byGroup[g] = append(byGroup[g], r)
	}
	flagged := map[*models.ScaleReading]bool{}
	for _, rs := range byGroup {
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].MeasuredAt.Before(rs[j].MeasuredAt) })
		outlierFlags(rs, func(r *models.ScaleReading) (float64, bool) {
			if r.WeightKg == nil {
				return 0, false
			}
			return *r.WeightKg, true
		}, OutlierFloorKg, flagged)
		outlierFlags(rs, readingShare, OutlierFloorShare, flagged)
	}
	if len(flagged) == 0 {
		return readings
	}
	out := make([]models.ScaleReading, 0, len(readings)-len(flagged))
	for i := range readings {
		if !flagged[&readings[i]] {
			out = append(out, readings[i])
		}
	}
	return out
}
