package estimate

// The chain of formulas by which a Withings scale most likely gets from the water values to the
// numbers it reports (docs/developer/10-withings-algorithm.md), fitted on one user's own readings,
// separately for each scale and each version of its algorithm. Exact rules (fat mass = weight − FFM,
// muscle = FFM − bone, ...) are measured as they are; the other steps are straight lines in their
// inputs, fitted by least squares. Every rule gets its error against the rounding of the API and a
// graded likelihood. No DEXA scan and no offset is used, and users are never pooled.

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// The grades of a rule, from most to least likely to be what Withings does.
const (
	GradeNearCertain = "Near certain"
	GradeLikely      = "Likely"
	GradePlausible   = "Plausible"
	GradeSpeculative = "Speculative"
	GradeNotHolding  = "Does not hold"
)

var gradeOrder = []string{GradeNearCertain, GradeLikely, GradePlausible, GradeSpeculative}

// minRuleReadings is how many readings a rule needs before it is measured.
const minRuleReadings = 3

// WithingsRule is one step of the chain, measured on the readings of one scale and algorithm version.
// Errors are the reading minus what the rule gives, in the unit of the output.
type WithingsRule struct {
	Output     string  `json:"output"`  // "bone (kg)"
	Formula    string  `json:"formula"` // "0.046·FFM + 0.259", "W − FFM"
	Fitted     bool    `json:"fitted"`  // fitted by least squares; otherwise an exact rule
	Step       float64 `json:"step"`    // the rounding step of the output
	N          int     `json:"n"`
	Mean       float64 `json:"mean"`
	SD         float64 `json:"sd"`
	P95        float64 `json:"p95"` // 95 % of the errors are smaller than this
	Max        float64 `json:"max"`
	WithinStep float64 `json:"within_step"` // the share of errors within one rounding step, 0 to 1
	// HeldOut is the RMSE on the later half of the readings of a fit on the earlier half, and CV the
	// RMSE of a 5-fold cross validation. Both are nil for an exact rule and when there are too few
	// readings.
	HeldOut *float64 `json:"held_out,omitempty"`
	CV      *float64 `json:"cv,omitempty"`
	Grade   string   `json:"grade"`
}

// WithingsCombination is the chain for the readings of one scale with one version of its algorithm.
type WithingsCombination struct {
	Device   string         `json:"device,omitempty"`
	Algo     string         `json:"algo,omitempty"`
	Mode     string         `json:"mode,omitempty"` // as WithingsVariant.Mode
	Readings int            `json:"readings"`
	First    string         `json:"first"` // the day of the first reading, 2026-01-25
	Last     string         `json:"last"`
	Rules    []WithingsRule `json:"rules"`
}

// identitySpec is a rule that Withings seems to follow exactly: the error is measured as it is.
type identitySpec struct {
	output, formula string
	step            float64
	// terms is how many rounded numbers are in the error (the reading and those of the rule): the
	// rounding adds up to the noise floor of the rule.
	terms float64
	// err is the reading minus the rule, and whether the reading has the values for it.
	err func(p *WithingsPoint) (float64, bool)
	// offset: when the rule does not hold, also measure it with a constant added.
	offset bool
}

var identitySpecs = []identitySpec{
	{"fat mass (kg)", "W − FFM", 0.01, 3, func(p *WithingsPoint) (float64, bool) {
		return p.FMKg - (p.WeightKg - p.FFMKg), p.FMKg > 0 && p.FFMKg > 0 && p.WeightKg > 0
	}, false},
	{"fat %", "100 × fat mass / W", 0.1, 1, func(p *WithingsPoint) (float64, bool) {
		return p.FatPct - 100*p.FMKg/p.WeightKg, p.FatPct > 0 && p.FMKg > 0 && p.WeightKg > 0
	}, false},
	{"total water (kg)", "ECW + ICW", 0.01, 3, func(p *WithingsPoint) (float64, bool) {
		return p.TBWKg - (p.ECWKg + p.ICWKg), p.TBWKg > 0 && p.ECWKg > 0 && p.ICWKg > 0
	}, false},
	{"muscle (kg)", "FFM − bone", 0.01, 3, func(p *WithingsPoint) (float64, bool) {
		return p.MuscleKg - (p.FFMKg - p.BoneKg), p.MuscleKg > 0 && p.FFMKg > 0 && p.BoneKg > 0
	}, true},
	{"FFM (kg), from the segments", "the five FFM segments add up to FFM", 0.01, 6, func(p *WithingsPoint) (float64, bool) {
		return p.FFMKg - p.SegFFMKg, p.FFMKg > 0 && p.SegFFMKg > 0
	}, false},
	{"fat mass (kg), from the segments", "the five fat mass segments add up to fat mass", 0.01, 6, func(p *WithingsPoint) (float64, bool) {
		return p.FMKg - p.SegFMKg, p.FMKg > 0 && p.SegFMKg > 0
	}, false},
	{"muscle (kg), from the segments", "the five muscle segments add up to muscle", 0.01, 6, func(p *WithingsPoint) (float64, bool) {
		return p.MuscleKg - p.SegMuscleKg, p.MuscleKg > 0 && p.SegMuscleKg > 0
	}, false},
}

// fitSpec is a step that is a straight line in its inputs. The four with a resid name are also
// measured per month (WithingsResiduals); the two with era set cut the history into eras.
type fitSpec struct {
	id, output string
	step       float64
	y          func(p *WithingsPoint) float64
	inputs     func(rows []*WithingsPoint) []string
	// capped: the true rule needs an input that one person cannot show (the age, the height, the
	// sex), so the grade stops at Plausible.
	capped bool

	resid string  // the name of the monthly residual column; empty for none
	floor float64 // the smallest spread of that residual that is believed (the rounding)
	era   bool
	stat  func(r *WithingsResiduals) *Stat
}

func fixed(names ...string) func([]*WithingsPoint) []string {
	return func([]*WithingsPoint) []string { return names }
}

// metabolicAgeInputs are the BMR and the weight, and the age when every reading has it.
func metabolicAgeInputs(rows []*WithingsPoint) []string {
	for _, p := range rows {
		if p.MetabolicAge > 0 && p.BMR > 0 && p.WeightKg > 0 && p.AgeYears <= 0 {
			return []string{"bmr", "weight"}
		}
	}
	return []string{"bmr", "weight", "age"}
}

var fitSpecs = []fitSpec{
	{id: "ffm", output: "FFM (kg)", step: 0.01, y: ffmOf, inputs: ffmInputs,
		resid: "FFM fit (kg)", floor: 0.01, era: true, stat: func(r *WithingsResiduals) *Stat { return &r.FFM }},
	{id: "bone", output: "bone (kg)", step: 0.01, y: func(p *WithingsPoint) float64 { return p.BoneKg }, inputs: fixed("ffm"),
		resid: "bone line (kg)", floor: 0.003, era: true, stat: func(r *WithingsResiduals) *Stat { return &r.Bone }},
	{id: "bmr", output: "BMR (kcal)", step: 1, y: func(p *WithingsPoint) float64 { return p.BMR }, inputs: fixed("ffm", "fm"),
		resid: "BMR fit (kcal)", floor: 0.3, stat: func(r *WithingsResiduals) *Stat { return &r.BMR }},
	{id: "visceral", output: "visceral fat index", step: 0.1, y: func(p *WithingsPoint) float64 { return p.VisceralIndex }, inputs: fixed("fm"),
		resid: "visceral fit", floor: 0.03, stat: func(r *WithingsResiduals) *Stat { return &r.Visceral }},
	{id: "mage", output: "metabolic age (years)", step: 1, y: func(p *WithingsPoint) float64 { return p.MetabolicAge }, inputs: metabolicAgeInputs, capped: true},
}

// termLabels are the words of a formula for the terms of a fit.
var termLabels = map[string]string{"tbw": "TBW", "weight": "W", "ecw": "ECW", "icw": "ICW", "age": "age", "ffm": "FFM", "fm": "fat mass", "bmr": "BMR"}

// formulaText writes a fit as "4.578·ECW + 1.283·ICW − 0.4041·W − 23.31", the constant last.
func formulaText(f *WithingsFit) string {
	var b strings.Builder
	for i := 1; i < len(f.Terms); i++ {
		b.WriteString(signed(f.Coef[i], b.Len() == 0) + "·" + termLabels[f.Terms[i]])
	}
	b.WriteString(signed(f.Coef[0], b.Len() == 0))
	return b.String()
}

// signed is a number with four significant digits and its sign, for a formula: " + 0.046" or
// " − 23.31". The first term of a formula has no space and no plus.
func signed(v float64, first bool) string {
	text := strconv.FormatFloat(math.Abs(v), 'g', 4, 64)
	switch {
	case v < 0 && first:
		return "−" + text
	case v < 0:
		return " − " + text
	case first:
		return text
	}
	return " + " + text
}

// ruleOf measures the errors of a rule and grades it. terms is how many rounded numbers are in each
// error; held and cv are nil for an exact rule.
func ruleOf(output, formula string, step, terms float64, errs []float64, fitted, capped bool, held, cv *float64) WithingsRule {
	r := WithingsRule{Output: output, Formula: formula, Fitted: fitted, Step: step, N: len(errs), HeldOut: held, CV: cv}
	var a acc
	abs := make([]float64, len(errs))
	within := 0
	for i, e := range errs {
		a.add(e)
		abs[i] = math.Abs(e)
		if abs[i] <= step*(1+1e-9) {
			within++
		}
	}
	st := a.stat()
	sort.Float64s(abs)
	r.Mean, r.SD = st.Mean, st.SD
	r.P95 = abs[int(math.Ceil(0.95*float64(len(abs))))-1]
	r.Max = abs[len(abs)-1]
	r.WithinStep = float64(within) / float64(len(errs))

	// A formula is judged by how far it is from the readings, so a constant offset counts as error.
	rmse := math.Hypot(r.Mean, r.SD)
	heldErr, cvErr := rmse, rmse
	if held != nil {
		heldErr = *held
	}
	if cv != nil {
		cvErr = *cv
	}
	floor := step / math.Sqrt(12) * math.Sqrt(terms)
	grade := 3
	switch {
	case !fitted && r.WithinStep < 0.5:
		r.Grade = GradeNotHolding
		return r
	case rmse <= 1.5*floor && r.Max <= 2*step*(1+1e-9) && heldErr <= 1.5*floor:
		grade = 0
	case cvErr <= 5*floor && heldErr <= 5*floor:
		grade = 1
	case cvErr <= 35*floor && heldErr <= 70*floor:
		grade = 2
	}
	if capped && grade < 2 {
		grade = 2
	}
	r.Grade = gradeOrder[grade]
	return r
}

// identityRules measures an exact rule on the rows, and the same rule with a constant when it does
// not hold and the spec allows one. It returns nothing when too few rows have the values.
func identityRules(rows []*WithingsPoint, sp identitySpec) []WithingsRule {
	var errs []float64
	for _, p := range rows {
		if e, ok := sp.err(p); ok {
			errs = append(errs, e)
		}
	}
	if len(errs) < minRuleReadings {
		return nil
	}
	r := ruleOf(sp.output, sp.formula, sp.step, sp.terms, errs, false, false, nil, nil)
	out := []WithingsRule{r}
	if r.Grade == GradeNotHolding && sp.offset {
		shifted := make([]float64, len(errs))
		for i, e := range errs {
			shifted[i] = e - r.Mean
		}
		formula := sp.formula + " − " + strconv.FormatFloat(-r.Mean, 'f', 4, 64)
		if r.Mean > 0 {
			formula = sp.formula + " + " + strconv.FormatFloat(r.Mean, 'f', 4, 64)
		}
		out = append(out, ruleOf(sp.output, formula, sp.step, sp.terms, shifted, false, false, nil, nil))
	}
	return out
}

// rmseOf is the root mean square of the errors of predicting rows idx of d with f.
func rmseOf(d design, f *WithingsFit, idx []int) float64 {
	sum := 0.0
	for _, i := range idx {
		e := d.y[i] - d.predict(f, i)
		sum += e * e
	}
	return math.Sqrt(sum / float64(len(idx)))
}

// heldOut fits the earlier half of the readings and measures the later half. It is nil when the half
// is too small for the number of inputs.
func (d design) heldOut() *float64 {
	n := len(d.y)
	half := n / 2
	if n < 8 || half < len(d.names)+3 {
		return nil
	}
	var first, second []int
	for i := 0; i < n; i++ {
		if i < half {
			first = append(first, i)
		} else {
			second = append(second, i)
		}
	}
	v := rmseOf(d, d.take(first).fit(), second)
	return &v
}

// crossValidated cuts the readings into five groups (row i is in group i mod 5), predicts each from a
// fit on the other four and gives the RMSE of all predictions. It is nil when the four groups are too
// small for the number of inputs.
func (d design) crossValidated() *float64 {
	n := len(d.y)
	if n < 10 || n-(n+4)/5 < len(d.names)+3 {
		return nil
	}
	sum := 0.0
	for fold := 0; fold < 5; fold++ {
		var train, test []int
		for i := 0; i < n; i++ {
			if i%5 == fold {
				test = append(test, i)
			} else {
				train = append(train, i)
			}
		}
		e := rmseOf(d, d.take(train).fit(), test)
		sum += e * e * float64(len(test))
	}
	v := math.Sqrt(sum / float64(n))
	return &v
}

// fitRule fits one step on the rows. It returns false when there are too few readings.
func fitRule(rows []*WithingsPoint, sp fitSpec) (WithingsRule, *WithingsFit, bool) {
	d := newDesign(rows, sp.y, sp.inputs(rows))
	f := d.fit()
	if f == nil {
		return WithingsRule{}, nil, false
	}
	errs := make([]float64, len(d.y))
	for i := range errs {
		errs[i] = d.y[i] - d.predict(f, i)
	}
	return ruleOf(sp.output, formulaText(f), sp.step, 1, errs, true, sp.capped, d.heldOut(), d.crossValidated()), f, true
}

// variantKey names the combination of scale and algorithm version of a reading.
func variantKey(p *WithingsPoint) string { return p.Device + "|" + p.Algo + "|" + p.Mode() }

// buildChain measures the chain for every scale and algorithm version among the points. It also
// returns the fitted lines by combination and step id, for the monthly residuals.
func buildChain(points []WithingsPoint) ([]WithingsCombination, map[string]map[string]*WithingsFit) {
	groups := map[string][]*WithingsPoint{}
	var keys []string
	for i := range points {
		p := &points[i]
		k := variantKey(p)
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], p)
	}
	for _, k := range keys {
		g := groups[k]
		sort.SliceStable(g, func(i, j int) bool { return g[i].At.Before(g[j].At) })
	}
	sort.SliceStable(keys, func(i, j int) bool { return groups[keys[i]][0].At.Before(groups[keys[j]][0].At) })

	var out []WithingsCombination
	fits := map[string]map[string]*WithingsFit{}
	for _, k := range keys {
		rows := groups[k]
		c := WithingsCombination{
			Device: rows[0].Device, Algo: rows[0].Algo, Mode: rows[0].Mode(), Readings: len(rows),
			First: rows[0].At.UTC().Format("2006-01-02"), Last: rows[len(rows)-1].At.UTC().Format("2006-01-02"),
			Rules: []WithingsRule{},
		}
		for _, sp := range identitySpecs {
			c.Rules = append(c.Rules, identityRules(rows, sp)...)
		}
		fits[k] = map[string]*WithingsFit{}
		for _, sp := range fitSpecs {
			if r, f, ok := fitRule(rows, sp); ok {
				c.Rules = append(c.Rules, r)
				fits[k][sp.id] = f
			}
		}
		out = append(out, c)
	}
	return out, fits
}

// residualStats is how far the readings lie from the formulas fitted for their own scale and version.
func residualStats(pts []WithingsPoint, fits map[string]map[string]*WithingsFit) WithingsResiduals {
	var out WithingsResiduals
	for _, sp := range fitSpecs {
		if sp.resid == "" {
			continue
		}
		var a acc
		for i := range pts {
			p := &pts[i]
			f := fits[variantKey(p)][sp.id]
			if f == nil || sp.y(p) <= 0 {
				continue
			}
			if pred, ok := f.Predict(p); ok {
				a.add(sp.y(p) - pred)
			}
		}
		*sp.stat(&out) = a.stat()
	}
	return out
}
