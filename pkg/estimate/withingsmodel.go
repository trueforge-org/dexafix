package estimate

// The Withings model: a guess at how a Withings scale turns what it measures into body composition,
// month by month, so that a change of Withings' formulas shows up. It uses the scale's own readings
// only. It knows nothing about DEXA scans and does not correct anything; for that, see the
// calibration ideas in docs/developer/08-calibration-ideas.md.
//
// The scale measures weight and impedance. The API never gives the impedance, but it gives the water
// values (total, extracellular, intracellular), which come from it, and the values Withings
// calculates: fat-free mass (FFM), fat mass, bone and muscle mass, and on the Body Scan the basal
// metabolic rate (BMR), the visceral fat index and the metabolic age. The chain they most likely
// follow is in docs/developer/10-withings-algorithm.md; withingschain.go fits it for each scale and
// version of its algorithm. Per calendar month this file computes
//
//   - sums that should be zero (FM + FFM − weight, ...) and the input ratios, with mean and spread;
//   - how far the readings lie from the formulas of their own scale and version (bone, FFM, BMR,
//     visceral fat index), as mean and spread;
//   - a least-squares fit of FFM on the water values and the weight, with standard errors;
//   - the months in which a value stepped away from the month before, by more than its noise.
//
// The readings are those of ONE user. A scale's formulas depend on settings that the API does not
// show (athlete mode above all), so readings of different users must not be pooled: a user's own
// history is the unit, and a switch of mode shows up in it as a change of formula.
//
// Over all months it then finds eras: stretches in which the distance from the formulas (bone and FFM)
// holds still, separated by a formula change. A step that comes with a step in the inputs (total water / weight)
// is a change of body, not of formula, and does not start an era.

import (
	"math"
	"sort"
	"strconv"

	"github.com/trueforge-org/dexafix/pkg/models"
	"time"
)

// WithingsPoint is one Withings reading. A zero value means that it is missing.
type WithingsPoint struct {
	At       time.Time
	WeightKg float64
	TBWKg    float64 // total body water ("hydration")
	ECWKg    float64 // extracellular water
	ICWKg    float64 // intracellular water
	FFMKg    float64 // fat-free mass
	FMKg     float64 // fat mass
	BoneKg   float64
	MuscleKg float64
	// Body Scan only: fat %, BMR (kcal), visceral fat index and metabolic age (years).
	FatPct, BMR, VisceralIndex, MetabolicAge float64
	// The sums of the five segments (both arms, both legs, the trunk): fat-free mass, fat mass and
	// muscle. Zero unless all five are present.
	SegFFMKg, SegFMKg, SegMuscleKg float64
	HeightM                        float64
	AgeYears                       float64
	Sex                            float64 // 1 male, 2 female, 0 not known

	// Device is the model of the scale that took the reading and Algo the version of the algorithm
	// that calculated its body composition ("13.3.1.0"); both are empty when the import did not say.
	// FM is Withings' undocumented flag of the value, nil when it is absent. They do not enter the
	// fit: a change of Device or Algo is a known change of formula (see knownCuts).
	Device string
	Algo   string
	FM     *int
}

// WithingsPointFromValues builds a point from the values of a measurement, by the keys of
// pkg/models/measuretypes.go. The height, the age and the sex (1 male, 2 female, 0 not known) come
// from the user, not from the reading.
func WithingsPointFromValues(at time.Time, v map[string]float64, heightM, ageYears, sex float64) WithingsPoint {
	return WithingsPoint{
		At:       at,
		WeightKg: v["weight_kg"], TBWKg: v["hydration_kg"],
		ECWKg: v["extracellular_water_kg"], ICWKg: v["intracellular_water_kg"],
		FFMKg: v["fat_free_mass_kg"], FMKg: v["fat_mass_kg"],
		BoneKg: v["bone_mass_kg"], MuscleKg: v["muscle_mass_kg"],
		FatPct: v["fat_ratio_pct"], BMR: v["basal_metabolic_rate"],
		VisceralIndex: v["visceral_fat_index"], MetabolicAge: v["metabolic_age"],
		SegFFMKg: segmentSum(v, "fat_free_mass"), SegFMKg: segmentSum(v, "fat_mass"), SegMuscleKg: segmentSum(v, "muscle_mass"),
		HeightM: heightM, AgeYears: ageYears, Sex: sex,
	}
}

// segmentPositions are the five segments whose values add up to the whole body.
var segmentPositions = []string{"right_arm", "left_arm", "right_leg", "left_leg", "trunk"}

// segmentSum adds the five segments of a type ("fat_mass" gives fat_mass_trunk_kg, ...). It is 0 unless
// every segment has a value.
func segmentSum(v map[string]float64, typ string) float64 {
	sum := 0.0
	for _, pos := range segmentPositions {
		x := v[typ+"_"+pos+"_kg"]
		if x <= 0 {
			return 0
		}
		sum += x
	}
	return sum
}

// Stat is the mean and the standard deviation of a value, over N readings.
type Stat struct {
	N    int     `json:"n"`
	Mean float64 `json:"mean"`
	SD   float64 `json:"sd"`
}

// WithingsRatios are the relations that the data shows to be fixed, or nearly so. Each is a Stat over
// the readings that have both of its values.
type WithingsRatios struct {
	ECWTBW          Stat `json:"ecw_tbw"`          // extracellular / total water
	HydrationWeight Stat `json:"hydration_weight"` // total water / weight: the input side
	FatBalance      Stat `json:"fat_balance"`      // fat mass + fat-free mass − weight, in kg
	MuscleBalance   Stat `json:"muscle_balance"`   // muscle + bone − fat-free mass, in kg
	WaterBalance    Stat `json:"water_balance"`    // extracellular + intracellular − total water, in kg
}

// WithingsResiduals is how far a month's readings lie from the formulas that were fitted for their
// own scale and algorithm version (reading minus formula): the bone line, the FFM from the water, the
// BMR and the visceral fat index. A formula that holds still keeps these at zero.
type WithingsResiduals struct {
	Bone     Stat `json:"bone"`
	FFM      Stat `json:"ffm"`
	BMR      Stat `json:"bmr"`
	Visceral Stat `json:"visceral"`
}

// WithingsFit is a least-squares fit of FFM = Coef[0] + Coef[1]·Terms[1] + ...; Terms[0] is "const".
// A term that was constant or collinear in the data is left out.
type WithingsFit struct {
	N          int       `json:"n"`
	Terms      []string  `json:"terms"`
	Coef       []float64 `json:"coef"`
	SE         []float64 `json:"se"`
	ResidualSD float64   `json:"residual_sd"`
}

// WithingsVariant counts the readings of a month that one scale made with one version of its
// algorithm.
type WithingsVariant struct {
	Device string `json:"device,omitempty"`
	Algo   string `json:"algo,omitempty"`
	// Mode is the fat method when it is not the standard one: "athlete" or "standard_plus_5".
	Mode string `json:"mode,omitempty"`
	N    int    `json:"n"`
}

// WithingsMonth is one calendar month of readings.
type WithingsMonth struct {
	Month    string `json:"month"` // 2026-03
	Readings int    `json:"readings"`
	// Variants lists the scales and algorithm versions of the month's readings, most readings first,
	// and FM how many readings carry each value of the undocumented fm flag.
	Variants []WithingsVariant `json:"variants,omitempty"`
	FM       map[string]int    `json:"fm,omitempty"`
	Ratios   WithingsRatios    `json:"ratios"`
	// Residuals are measured against the formulas of each reading's own scale and version.
	Residuals WithingsResiduals `json:"residuals"`
	Fit       *WithingsFit      `json:"fit,omitempty"`
	Steps     []string          `json:"steps,omitempty"` // what moved beyond its noise since the month before
}

// WithingsBoundary is a month in which something stepped. Kind is "formula" when the inputs held
// still and "body" when they moved with it.
type WithingsBoundary struct {
	Month    string   `json:"month"`
	Kind     string   `json:"kind"`
	Evidence []string `json:"evidence"`
}

// WithingsEra is a stretch of months between two formula boundaries, with a fit of its own.
type WithingsEra struct {
	Start    string       `json:"start"`
	End      string       `json:"end"`
	Readings int          `json:"readings"`
	Evidence []string     `json:"evidence,omitempty"` // why this era starts; empty for the first
	Fit      *WithingsFit `json:"fit,omitempty"`
}

// WithingsModeFit is the fit of the readings of one fat method other than the one of Overall.
type WithingsModeFit struct {
	Mode     string       `json:"mode,omitempty"` // as WithingsVariant.Mode
	Readings int          `json:"readings"`
	Fit      *WithingsFit `json:"fit,omitempty"`
}

// WithingsModel is the result of FitWithingsModel.
type WithingsModel struct {
	Readings int `json:"readings"`
	// Overall, and the fit of each month and era, use the readings of one fat method only, the one
	// with most readings there: the methods have formulas of their own. Modes are the other methods'.
	Overall    *WithingsFit       `json:"overall,omitempty"`
	Modes      []WithingsModeFit  `json:"modes,omitempty"`
	Months     []WithingsMonth    `json:"months"`
	Boundaries []WithingsBoundary `json:"boundaries"`
	Eras       []WithingsEra      `json:"eras"`
	// Combinations are the formulas of the chain for each scale and algorithm version, in the order
	// in which they first appear (see withingschain.go).
	Combinations []WithingsCombination `json:"combinations"`
}

const (
	// minStepReadings is how many readings a month needs before a step in it is believed.
	minStepReadings = 5
	// stepSigma is how many combined standard errors a month has to move to count as a step.
	stepSigma = 4.0
	// minEraMonths is the shortest era; a single odd month is a step, not an era.
	minEraMonths = 2
)

// ratioSpec describes one ratio: its name, the smallest standard deviation it is believed to have
// (the rounding of the API's values), and how to get it from a reading and from the ratio set.
type ratioSpec struct {
	name  string
	floor float64
	of    func(p *WithingsPoint) (float64, bool)
	stat  func(r *WithingsRatios) *Stat
}

var ratioSpecs = []ratioSpec{
	{"ECW / total water", 0.001, func(p *WithingsPoint) (float64, bool) { return p.ECWKg / p.TBWKg, p.ECWKg > 0 && p.TBWKg > 0 },
		func(r *WithingsRatios) *Stat { return &r.ECWTBW }},
	{"total water / weight", 0.001, func(p *WithingsPoint) (float64, bool) { return p.TBWKg / p.WeightKg, p.TBWKg > 0 && p.WeightKg > 0 },
		func(r *WithingsRatios) *Stat { return &r.HydrationWeight }},
	{"FM + FFM − weight", 0.005, func(p *WithingsPoint) (float64, bool) {
		return p.FMKg + p.FFMKg - p.WeightKg, p.FMKg > 0 && p.FFMKg > 0 && p.WeightKg > 0
	},
		func(r *WithingsRatios) *Stat { return &r.FatBalance }},
	{"muscle + bone − FFM", 0.005, func(p *WithingsPoint) (float64, bool) {
		return p.MuscleKg + p.BoneKg - p.FFMKg, p.MuscleKg > 0 && p.BoneKg > 0 && p.FFMKg > 0
	},
		func(r *WithingsRatios) *Stat { return &r.MuscleBalance }},
	{"ECW + ICW − total water", 0.005, func(p *WithingsPoint) (float64, bool) {
		return p.ECWKg + p.ICWKg - p.TBWKg, p.ECWKg > 0 && p.ICWKg > 0 && p.TBWKg > 0
	},
		func(r *WithingsRatios) *Stat { return &r.WaterBalance }},
}

// specHydW is the index in ratioSpecs of the input side, total water / weight, that the eras use to
// tell a change of body from a change of formula.
const specHydW = 1

// acc is a running mean and variance (Welford).
type acc struct {
	n    int
	mean float64
	m2   float64
}

func (a *acc) add(x float64) {
	a.n++
	d := x - a.mean
	a.mean += d / float64(a.n)
	a.m2 += d * (x - a.mean)
}

func (a *acc) stat() Stat {
	s := Stat{N: a.n, Mean: a.mean}
	if a.n > 1 {
		s.SD = math.Sqrt(a.m2 / float64(a.n-1))
	}
	return s
}

func ratioStats(points []WithingsPoint) WithingsRatios {
	var out WithingsRatios
	for _, sp := range ratioSpecs {
		var a acc
		for i := range points {
			if v, ok := sp.of(&points[i]); ok {
				a.add(v)
			}
		}
		*sp.stat(&out) = a.stat()
	}
	return out
}

// se is the standard error of a Stat's mean, never below what the rounding of the values allows.
func (s Stat) se(floor float64) float64 {
	if s.N < 1 {
		return math.Inf(1)
	}
	return math.Max(s.SD, floor) / math.Sqrt(float64(s.N))
}

// stepped says whether b differs from a by more than stepSigma combined standard errors.
func stepped(a, b Stat, floor float64) bool {
	if a.N < minStepReadings || b.N < minStepReadings {
		return false
	}
	sea, seb := a.se(floor), b.se(floor)
	return math.Abs(b.Mean-a.Mean) > stepSigma*math.Hypot(sea, seb)
}

// columns are the inputs a fit can use, by name. A term of a fit that is not here cannot be predicted.
var columns = map[string]func(p *WithingsPoint) float64{
	"tbw":    func(p *WithingsPoint) float64 { return p.TBWKg },
	"weight": func(p *WithingsPoint) float64 { return p.WeightKg },
	"ecw":    func(p *WithingsPoint) float64 { return p.ECWKg },
	"icw":    func(p *WithingsPoint) float64 { return p.ICWKg },
	"age":    func(p *WithingsPoint) float64 { return p.AgeYears },
	"ffm":    func(p *WithingsPoint) float64 { return p.FFMKg },
	"fm":     func(p *WithingsPoint) float64 { return p.FMKg },
	"bmr":    func(p *WithingsPoint) float64 { return p.BMR },
}

func ffmOf(p *WithingsPoint) float64 { return p.FFMKg }

// ffmInputs are the inputs of the FFM fit: the two water values and the weight when every reading
// has them (a Body Scan), else the total water and the weight (a Body+).
func ffmInputs(rows []*WithingsPoint) []string {
	for _, p := range rows {
		if p.FFMKg > 0 && p.TBWKg > 0 && p.WeightKg > 0 && (p.ECWKg <= 0 || p.ICWKg <= 0) {
			return []string{"tbw", "weight"}
		}
	}
	return []string{"ecw", "icw", "weight"}
}

func pointers(points []WithingsPoint) []*WithingsPoint {
	out := make([]*WithingsPoint, len(points))
	for i := range points {
		out[i] = &points[i]
	}
	return out
}

// fitFFM fits FFM on the water values and the weight by ordinary least squares. The height, the age
// and the sex are no inputs: one person has one height and one sex, and an age is time. It returns
// nil when there are too few readings to say anything.
func fitFFM(points []WithingsPoint) *WithingsFit {
	rows := pointers(points)
	return newDesign(rows, ffmOf, ffmInputs(rows)).fit()
}

// design is the readings that have a value and every input, as the columns of a regression.
type design struct {
	names []string
	cols  [][]float64
	y     []float64
}

// newDesign keeps the rows with y and every named input above zero, in the order given.
func newDesign(rows []*WithingsPoint, y func(*WithingsPoint) float64, names []string) design {
	d := design{names: names, cols: make([][]float64, len(names))}
	for _, p := range rows {
		ok := y(p) > 0
		for _, n := range names {
			ok = ok && columns[n](p) > 0
		}
		if !ok {
			continue
		}
		d.y = append(d.y, y(p))
		for j, n := range names {
			d.cols[j] = append(d.cols[j], columns[n](p))
		}
	}
	return d
}

func (d design) fit() *WithingsFit { return olsFit(d.names, d.cols, d.y) }

// take is the design of the rows at idx.
func (d design) take(idx []int) design {
	out := design{names: d.names, cols: make([][]float64, len(d.cols))}
	for _, i := range idx {
		out.y = append(out.y, d.y[i])
		for j := range d.cols {
			out.cols[j] = append(out.cols[j], d.cols[j][i])
		}
	}
	return out
}

// predict is what the fit gives for row i of the design.
func (d design) predict(f *WithingsFit, i int) float64 {
	v := f.Coef[0]
	for t := 1; t < len(f.Terms); t++ {
		for j, n := range d.names {
			if n == f.Terms[t] {
				v += f.Coef[t] * d.cols[j][i]
			}
		}
	}
	return v
}

// olsFit regresses y on the columns, with an intercept. Columns that are constant or that the ones
// before them already explain (R² above 1 − 1e-8) are left out. It works on centred, scaled columns
// so that the weight in kg and the age in years do not spoil each other's numbers.
func olsFit(names []string, cols [][]float64, y []float64) *WithingsFit {
	n := len(y)
	if n < 4 {
		return nil
	}
	type kept struct {
		name       string
		mean, sd   float64
		scaled     []float64
		orthogonal []float64
	}
	var ks []kept
	var basis [][]float64 // orthonormal basis of the kept columns, for the collinearity check
	for j, col := range cols {
		var a acc
		for _, v := range col {
			a.add(v)
		}
		sd := a.stat().SD
		if sd <= 1e-9*(math.Abs(a.mean)+1) {
			continue
		}
		scaled := make([]float64, n)
		for i, v := range col {
			scaled[i] = (v - a.mean) / sd
		}
		resid := append([]float64(nil), scaled...)
		for _, b := range basis {
			dot := 0.0
			for i := range resid {
				dot += resid[i] * b[i]
			}
			for i := range resid {
				resid[i] -= dot * b[i]
			}
		}
		norm2, own := 0.0, 0.0
		for i := range resid {
			norm2 += resid[i] * resid[i]
			own += scaled[i] * scaled[i]
		}
		if norm2 < 1e-8*own {
			continue
		}
		norm := math.Sqrt(norm2)
		for i := range resid {
			resid[i] /= norm
		}
		basis = append(basis, resid)
		ks = append(ks, kept{name: names[j], mean: a.mean, sd: sd, scaled: scaled})
	}
	k := len(ks)
	if n < k+3 {
		return nil
	}
	var ya acc
	for _, v := range y {
		ya.add(v)
	}
	ybar := ya.mean
	// Normal equations on the scaled columns: (Z'Z) β = Z'(y − ȳ).
	a := make([][]float64, k)
	rhs := make([]float64, k)
	for r := range a {
		a[r] = make([]float64, 2*k)
		for c := 0; c < k; c++ {
			for i := 0; i < n; i++ {
				a[r][c] += ks[r].scaled[i] * ks[c].scaled[i]
			}
		}
		a[r][k+r] = 1
		for i := 0; i < n; i++ {
			rhs[r] += ks[r].scaled[i] * (y[i] - ybar)
		}
	}
	inv := invert(a, k)
	beta := make([]float64, k)
	for r := 0; r < k; r++ {
		for c := 0; c < k; c++ {
			beta[r] += inv[r][c] * rhs[c]
		}
	}
	rss := 0.0
	for i := 0; i < n; i++ {
		fit := ybar
		for j := 0; j < k; j++ {
			fit += beta[j] * ks[j].scaled[i]
		}
		rss += (y[i] - fit) * (y[i] - fit)
	}
	dof := float64(n - k - 1)
	s2 := rss / dof
	out := &WithingsFit{N: n, Terms: []string{"const"}, Coef: []float64{0}, SE: []float64{0}, ResidualSD: math.Sqrt(s2)}
	// Back to the original units: coef_j = β_j / sd_j, const = ȳ − Σ coef_j · mean_j.
	intercept := ybar
	for j := 0; j < k; j++ {
		c := beta[j] / ks[j].sd
		intercept -= c * ks[j].mean
		out.Terms = append(out.Terms, ks[j].name)
		out.Coef = append(out.Coef, c)
		out.SE = append(out.SE, math.Sqrt(s2*inv[j][j])/ks[j].sd)
	}
	out.Coef[0] = intercept
	// var(const) = s²/n + Σ_jl (mean_j/sd_j)(mean_l/sd_l) cov(β_j, β_l) in the scaled space.
	v := s2 / float64(n)
	for j := 0; j < k; j++ {
		for l := 0; l < k; l++ {
			v += (ks[j].mean / ks[j].sd) * (ks[l].mean / ks[l].sd) * s2 * inv[j][l]
		}
	}
	out.SE[0] = math.Sqrt(math.Max(v, 0))
	return out
}

// invert returns the inverse of the k×k matrix in the left half of a (which carries the identity in
// its right half), by Gauss–Jordan elimination with partial pivoting. The matrix is never singular:
// olsFit leaves out every column that the ones before it explain.
func invert(a [][]float64, k int) [][]float64 {
	for c := 0; c < k; c++ {
		p := c
		for r := c + 1; r < k; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[p][c]) {
				p = r
			}
		}
		a[c], a[p] = a[p], a[c]
		d := a[c][c]
		for j := range a[c] {
			a[c][j] /= d
		}
		for r := 0; r < k; r++ {
			if r == c || a[r][c] == 0 {
				continue
			}
			f := a[r][c]
			for j := range a[r] {
				a[r][j] -= f * a[c][j]
			}
		}
	}
	inv := make([][]float64, k)
	for r := range inv {
		inv[r] = a[r][k:]
	}
	return inv
}

// Predict is the FFM the fit gives for a reading. ok is false when the reading lacks a term.
func (f *WithingsFit) Predict(p *WithingsPoint) (float64, bool) {
	sum := f.Coef[0]
	for i := 1; i < len(f.Terms); i++ {
		var v float64
		if get, ok := columns[f.Terms[i]]; ok {
			v = get(p)
		}
		if v <= 0 {
			return 0, false
		}
		sum += f.Coef[i] * v
	}
	return sum, true
}

func fitSteps(a, b *WithingsFit) []string {
	if a == nil || b == nil {
		return nil
	}
	var out []string
	for i, t := range b.Terms {
		for j, u := range a.Terms {
			if t != u {
				continue
			}
			if math.Abs(b.Coef[i]-a.Coef[j]) > stepSigma*math.Hypot(b.SE[i], a.SE[j]) {
				out = append(out, "coefficient "+t)
			}
		}
	}
	return out
}

// FitWithingsModel computes the monthly table, the eras and the overall fit of one user's points.
func FitWithingsModel(points []WithingsPoint) WithingsModel {
	var out WithingsModel
	out.Months, out.Boundaries, out.Eras = []WithingsMonth{}, []WithingsBoundary{}, []WithingsEra{}
	out.Combinations = []WithingsCombination{}
	byMonth := map[string][]WithingsPoint{}
	var keys []string
	for _, p := range points {
		k := p.At.UTC().Format("2006-01")
		if _, ok := byMonth[k]; !ok {
			keys = append(keys, k)
		}
		byMonth[k] = append(byMonth[k], p)
	}
	sort.Strings(keys)
	out.Readings = len(points)
	if len(points) == 0 {
		return out
	}
	byMode := splitByMode(points)
	out.Overall = fitFFM(byMode[0])
	for _, pts := range byMode[1:] {
		out.Modes = append(out.Modes, WithingsModeFit{Mode: pts[0].Mode(), Readings: len(pts), Fit: fitFFM(pts)})
	}
	combinations, chainFits := buildChain(points)
	out.Combinations = combinations

	months := make([][]WithingsPoint, len(keys))
	stats := make([]WithingsRatios, len(keys))
	residuals := make([]WithingsResiduals, len(keys))
	fits := make([]*WithingsFit, len(keys))
	for i, k := range keys {
		months[i] = byMonth[k]
		stats[i] = ratioStats(months[i])
		residuals[i] = residualStats(months[i], chainFits)
		fits[i] = fitFFM(splitByMode(months[i])[0])
	}

	for i, k := range keys {
		m := WithingsMonth{Month: k, Readings: len(months[i])}
		m.Variants, m.FM = variantsOf(months[i])
		m.Ratios, m.Fit = stats[i], fits[i]
		m.Residuals = residuals[i]
		if i > 0 {
			for _, sp := range ratioSpecs {
				if stepped(*sp.stat(&stats[i-1]), *sp.stat(&stats[i]), sp.floor) {
					m.Steps = append(m.Steps, sp.name)
				}
			}
			for _, sp := range fitSpecs {
				if sp.resid != "" && stepped(*sp.stat(&residuals[i-1]), *sp.stat(&residuals[i]), sp.floor) {
					m.Steps = append(m.Steps, sp.resid)
				}
			}
			m.Steps = append(m.Steps, fitSteps(fits[i-1], fits[i])...)
		}
		out.Months = append(out.Months, m)
	}

	// Series for the eras: how far the readings lie from the bone line and from the FFM formula of
	// their own scale and version. They hold still while the formulas do.
	type series struct {
		name  string
		floor float64
		mean  []float64 // per month; NaN when the month has too few readings
		se    []float64
	}
	var all []*series
	for _, sp := range fitSpecs {
		if !sp.era {
			continue
		}
		s := &series{name: sp.resid, floor: sp.floor, mean: make([]float64, len(keys)), se: make([]float64, len(keys))}
		for i := range keys {
			s.mean[i] = math.NaN()
			if st := *sp.stat(&residuals[i]); st.N >= minStepReadings {
				s.mean[i], s.se[i] = st.Mean, st.se(sp.floor)
			}
		}
		all = append(all, s)
	}

	type cut struct {
		month  int
		name   string
		before float64
		after  float64
	}
	var cuts []cut
	for _, s := range all {
		var idx []int
		var x, w []float64
		for i := range keys {
			if !math.IsNaN(s.mean[i]) {
				idx = append(idx, i)
				x = append(x, s.mean[i])
				w = append(w, 1/(s.se[i]*s.se[i]))
			}
		}
		splits := segment(x, w)
		bounds := append(append([]int{0}, splits...), len(x))
		for b, at := range splits {
			cuts = append(cuts, cut{
				month: idx[at], name: s.name,
				before: weightedMean(x[bounds[b]:at], w[bounds[b]:at]),
				after:  weightedMean(x[at:bounds[b+2]], w[at:bounds[b+2]]),
			})
		}
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i].month < cuts[j].month })

	// Cuts of different series within a month of each other are one boundary.
	var groups [][]cut
	for _, c := range cuts {
		if n := len(groups); n > 0 && c.month-groups[n-1][len(groups[n-1])-1].month <= 1 {
			groups[n-1] = append(groups[n-1], c)
		} else {
			groups = append(groups, []cut{c})
		}
	}
	type boundary struct {
		at       int
		formula  bool
		known    bool // a change of scale or algorithm version, not only a step in the numbers
		evidence []string
	}
	var bs []boundary
	for gi, g := range groups {
		at := g[0].month
		end := len(keys)
		if gi+1 < len(groups) {
			end = groups[gi+1][0].month
		}
		start := 0
		if gi > 0 {
			start = groups[gi-1][0].month
		}
		var ev []string
		for _, c := range g {
			ev = append(ev, c.name+" "+fmtNum(c.before)+" → "+fmtNum(c.after))
		}
		// Did the inputs move with it? Compare total water / weight before and after.
		var before, after []WithingsPoint
		for i := start; i < at; i++ {
			before = append(before, months[i]...)
		}
		for i := at; i < end; i++ {
			after = append(after, months[i]...)
		}
		sp := ratioSpecs[specHydW]
		rb, ra := ratioStats(before), ratioStats(after)
		body := stepped(*sp.stat(&rb), *sp.stat(&ra), sp.floor)
		if body {
			ev = append(ev, "inputs changed too ("+sp.name+" "+fmtNum(sp.stat(&rb).Mean)+" → "+fmtNum(sp.stat(&ra).Mean)+"): a change of body")
		} else {
			ev = append(ev, "inputs unchanged")
		}
		bs = append(bs, boundary{at: at, formula: !body, evidence: ev})
	}

	// A change of scale or of its algorithm version is a change of formula whatever the numbers say.
	// It joins a boundary the numbers found within a month of it, or stands alone.
	var vs [][]WithingsVariant
	for i := range out.Months {
		vs = append(vs, out.Months[i].Variants)
	}
	for _, k := range knownCuts(vs) {
		joined := false
		for j := range bs {
			if d := bs[j].at - k.at; d >= -1 && d <= 1 {
				bs[j].known, bs[j].formula = true, true
				bs[j].evidence = append(k.evidence, bs[j].evidence...)
				joined = true
				break
			}
		}
		if !joined {
			bs = append(bs, boundary{at: k.at, formula: true, known: true, evidence: k.evidence})
		}
	}
	sort.SliceStable(bs, func(i, j int) bool { return bs[i].at < bs[j].at })
	for _, b := range bs {
		kind := "formula"
		if !b.formula {
			kind = "body"
		}
		out.Boundaries = append(out.Boundaries, WithingsBoundary{Month: keys[b.at], Kind: kind, Evidence: b.evidence})
	}

	// Eras are cut at the formula boundaries. A cut that would leave an era shorter than
	// minEraMonths is dropped.
	starts := []int{0}
	evidence := map[int][]string{}
	for _, b := range bs {
		shortest := minEraMonths
		if b.known {
			shortest = 1 // the cause is known, so a short era is still an era
		}
		if b.formula && b.at-starts[len(starts)-1] >= shortest && len(keys)-b.at >= shortest {
			starts = append(starts, b.at)
			evidence[b.at] = b.evidence
		}
	}
	for e, s := range starts {
		end := len(keys)
		if e+1 < len(starts) {
			end = starts[e+1]
		}
		var pts []WithingsPoint
		for i := s; i < end; i++ {
			pts = append(pts, months[i]...)
		}
		out.Eras = append(out.Eras, WithingsEra{Start: keys[s], End: keys[end-1], Readings: len(pts), Evidence: evidence[s], Fit: fitFFM(splitByMode(pts)[0])})
	}
	return out
}

func weightedMean(x, w []float64) float64 {
	var sw, swx float64
	for i := range x {
		sw += w[i]
		swx += w[i] * x[i]
	}
	return swx / sw
}

// fmtNum prints a number with the digits that matter for these ratios.
func fmtNum(v float64) string { return strconv.FormatFloat(math.Round(v*1e4)/1e4, 'f', -1, 64) }

// segment finds the points where the weighted mean of x steps, by binary segmentation: a segment is
// split where that lowers the weighted sum of squares the most, as long as it lowers it by more than
// a BIC-style penalty. w are the weights, 1 / (standard error)². It returns the indexes where a new
// segment starts, in order.
func segment(x, w []float64) []int {
	m := len(x)
	if m < 2*minEraMonths {
		return nil
	}
	sw, swx, swxx := make([]float64, m+1), make([]float64, m+1), make([]float64, m+1)
	for i := range x {
		sw[i+1] = sw[i] + w[i]
		swx[i+1] = swx[i] + w[i]*x[i]
		swxx[i+1] = swxx[i] + w[i]*x[i]*x[i]
	}
	cost := func(lo, hi int) float64 {
		a, b, c := sw[hi]-sw[lo], swx[hi]-swx[lo], swxx[hi]-swxx[lo]
		return c - b*b/a
	}
	penalty := 9 + 2*math.Log(float64(m))
	var out []int
	var rec func(lo, hi int)
	rec = func(lo, hi int) {
		if hi-lo < 2*minEraMonths {
			return
		}
		best, bestGain := -1, 0.0
		whole := cost(lo, hi)
		for k := lo + minEraMonths; k <= hi-minEraMonths; k++ {
			if g := whole - cost(lo, k) - cost(k, hi); g > bestGain {
				best, bestGain = k, g
			}
		}
		if best < 0 || bestGain <= penalty {
			return
		}
		rec(lo, best)
		out = append(out, best)
		rec(best, hi)
	}
	rec(0, m)
	return out
}

// variantsOf counts a month's readings by scale and algorithm version, and by value of the fm flag.
// Readings from before the import kept this information have neither and are left out.
func variantsOf(pts []WithingsPoint) ([]WithingsVariant, map[string]int) {
	var out []WithingsVariant
	var fm map[string]int
	for _, p := range pts {
		if p.FM != nil {
			if fm == nil {
				fm = map[string]int{}
			}
			fm[strconv.Itoa(*p.FM)]++
		}
		if p.Device == "" && p.Algo == "" && p.Mode() == "" {
			continue
		}
		found := false
		for i := range out {
			if out[i].Device == p.Device && out[i].Algo == p.Algo && out[i].Mode == p.Mode() {
				out[i].N++
				found = true
				break
			}
		}
		if !found {
			out = append(out, WithingsVariant{Device: p.Device, Algo: p.Algo, Mode: p.Mode(), N: 1})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Device+"|"+out[i].Algo+"|"+out[i].Mode < out[j].Device+"|"+out[j].Algo+"|"+out[j].Mode
	})
	return out, fm
}

// knownCut is a month in which the scale or its algorithm version changed, with the words for it.
type knownCut struct {
	at       int
	evidence []string
}

// knownCuts finds the months in which the variant with most readings differs from the one of the
// last month that had any: the month a new scale or a new version took over. Months without
// variants (older readings) are skipped, so a gap does not hide a change.
func knownCuts(months [][]WithingsVariant) []knownCut {
	var cuts []knownCut
	var last *WithingsVariant
	for i, vs := range months {
		if len(vs) == 0 {
			continue
		}
		top := vs[0]
		if last != nil && (top.Device != last.Device || top.Algo != last.Algo || top.Mode != last.Mode) {
			var ev []string
			if top.Device != last.Device {
				ev = append(ev, "scale "+orUnknown(last.Device)+" → "+orUnknown(top.Device))
			}
			if top.Algo != last.Algo {
				ev = append(ev, "algorithm "+orUnknown(last.Algo)+" → "+orUnknown(top.Algo))
			}
			if top.Mode != last.Mode {
				ev = append(ev, "fat method "+modeName(last.Mode)+" → "+modeName(top.Mode))
			}
			cuts = append(cuts, knownCut{at: i, evidence: ev})
		}
		last = &top
	}
	return cuts
}

// Mode is the fat method of a point when it is not the standard one, else "": a reading without a
// known fm counts as standard.
func (p *WithingsPoint) Mode() string {
	if p.FM != nil {
		if m := models.FatMethodOf(*p.FM); m == models.FatMethodAthlete || m == models.FatMethodStandardPlus5 {
			return string(m)
		}
	}
	return ""
}

func modeName(mode string) string {
	if mode == "" {
		return "standard"
	}
	return mode
}

// splitByMode splits points by fat method, the method with most points first (standard before
// athlete before plus 5 when equal). There is always at least one part.
func splitByMode(points []WithingsPoint) [][]WithingsPoint {
	by := map[string][]WithingsPoint{}
	for _, p := range points {
		by[p.Mode()] = append(by[p.Mode()], p)
	}
	out := [][]WithingsPoint{}
	for _, m := range []string{"", string(models.FatMethodAthlete), string(models.FatMethodStandardPlus5)} {
		if len(by[m]) > 0 {
			out = append(out, by[m])
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	if len(out) == 0 {
		out = append(out, nil)
	}
	return out
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}
