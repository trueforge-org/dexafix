package frontend

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

// Everything the pages do with the units a user chose: values arrive and leave in kg and cm and are
// converted only here, where a person reads or types them.

// The stored unit the pages convert, and the one field that may be shown in stone.
const (
	kgUnit    = "kg"
	weightKey = "weight_kg"
)

func weightUnit(u models.User) units.Weight { return units.ParseWeight(u.WeightUnit) }

func heightUnit(u models.User) units.Height { return units.ParseHeight(u.HeightUnit) }

// unitOf is the unit a column or an input of key is shown in, given its stored unit.
func unitOf(key, unit string, w units.Weight) string {
	switch {
	case unit != kgUnit:
		return unit
	case key == weightKey:
		return string(w)
	}
	return string(w.Mass())
}

// fieldsIn are the fields with the units they are shown in.
func fieldsIn(fields []field, w units.Weight) []field {
	out := make([]field, len(fields))
	for i, f := range fields {
		f.Unit = unitOf(f.Key, f.Unit, w)
		out[i] = f
	}
	return out
}

// massText writes a stored mass in kg: the body weight as units.Weight.Body does, any other mass in
// the unit of the masses with the given decimals.
func massText(key string, kg float64, decimals int, w units.Weight) string {
	if key == weightKey {
		return w.Body(kg, decimals)
	}
	return strconv.FormatFloat(w.FromKg(kg), 'f', decimals, 64)
}

// weighInWeight is the weight of a weigh-in with one decimal, or nothing.
func weighInWeight(v *float64, u models.User) string {
	if v == nil {
		return ""
	}
	return weightUnit(u).Body(*v, 1)
}

// ---- typing ----

// parseUnits are the units a form was drawn in, which is what was typed; kg when it says nothing.
func parseUnits(r *http.Request) units.Weight { return units.ParseWeight(r.PostFormValue("units")) }

// typedNumber reads the input name of a form. Empty is no value.
func typedNumber(raw, label string) (*float64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	v, err := units.ParseNumber(raw)
	switch {
	case errors.Is(err, units.ErrSeparators):
		return nil, fmt.Errorf("%s: type the number without thousands separators.", label)
	case err != nil || v < -1000 || v > 10000:
		return nil, fmt.Errorf("%s is not a valid number.", label)
	}
	return &v, nil
}

var errStone = errors.New("Weight: type whole stones, and the pounds in the second field.")

// stoneWeight joins the two inputs of a weight in stone, in kg; an empty part counts as 0 and two
// empty ones are no value.
func stoneWeight(stRaw, lbRaw, label string) (*float64, error) {
	st, err := typedNumber(stRaw, label)
	if err != nil {
		return nil, err
	}
	lb, err := typedNumber(lbRaw, label)
	if err != nil || (st == nil && lb == nil) {
		return nil, err
	}
	var s, p float64
	if st != nil {
		s = *st
	}
	if lb != nil {
		p = *lb
	}
	if s < 0 || p < 0 || s != math.Trunc(s) {
		return nil, errStone
	}
	kg := units.JoinStone(s, p)
	return &kg, nil
}

// typedMass reads the input of a mass field of a form drawn in w, in kg.
func typedMass(r *http.Request, f field, w units.Weight) (*float64, error) {
	if f.Key == weightKey && w == units.Stone {
		return stoneWeight(r.PostFormValue("weight_st"), r.PostFormValue("weight_lb"), f.Label)
	}
	v, err := typedNumber(r.PostFormValue(f.Key), f.Label)
	if v != nil && f.Unit == kgUnit {
		kg := w.ToKg(*v)
		v = &kg
	}
	return v, err
}

// ---- heights ----

// heightInputs is how the height of a user is offered for editing. Shown is what the inputs hold,
// so that a height nobody touched keeps the stored number (see typedHeight).
type heightInputs struct {
	Unit, Cm, Ft, In, Shown string
}

func heightForm(u models.User) heightInputs {
	h := heightInputs{Unit: string(heightUnit(u))}
	if u.HeightCm == nil {
		return h
	}
	if heightUnit(u) == units.FootInch {
		ft, in := units.SplitFeet(*u.HeightCm)
		h.Ft, h.In = strconv.Itoa(ft), strconv.FormatFloat(in, 'f', -1, 64)
		h.Shown = h.Ft + "|" + h.In
		return h
	}
	h.Cm = strconv.FormatFloat(math.Round(*u.HeightCm*10)/10, 'f', -1, 64)
	h.Shown = h.Cm
	return h
}

var errHeight = errors.New("Height: type whole feet, and the inches in the second field.")

// typedHeight is the height of the profile form in cm, as the backend takes it; empty is no height.
// An input that still holds what was shown keeps the stored number, so that saving the form does not
// move the height by the rounding of the display.
func typedHeight(r *http.Request, u models.User) (string, error) {
	shown := r.PostFormValue("height_shown")
	stored := func() string { return strconv.FormatFloat(*u.HeightCm, 'f', -1, 64) }
	if units.ParseHeight(r.PostFormValue("height_units")) != units.FootInch {
		raw := strings.TrimSpace(r.PostFormValue("height_cm"))
		if raw != "" && raw == shown && u.HeightCm != nil {
			return stored(), nil
		}
		if _, err := units.ParseNumber(raw); errors.Is(err, units.ErrSeparators) {
			return "", errors.New("Height: type the number without thousands separators.")
		}
		return raw, nil // the backend checks it
	}
	ftRaw, inRaw := strings.TrimSpace(r.PostFormValue("height_ft")), strings.TrimSpace(r.PostFormValue("height_in"))
	if shown != "" && ftRaw+"|"+inRaw == shown && u.HeightCm != nil {
		return stored(), nil
	}
	ft, err := typedNumber(ftRaw, "Height")
	if err != nil {
		return "", err
	}
	in, err := typedNumber(inRaw, "Height")
	if err != nil || (ft == nil && in == nil) {
		return "", err
	}
	var f, i float64
	if ft != nil {
		f = *ft
	}
	if in != nil {
		i = *in
	}
	if f < 0 || i < 0 || f != math.Trunc(f) {
		return "", errHeight
	}
	return strconv.FormatFloat(units.JoinFeet(f, i), 'f', -1, 64), nil
}

// ---- messages that name a limit ----

// sayLimit words a refusal that names a limit in the units the person typed in; any other message is
// left as the backend wrote it.
func sayLimit(e *apiclient.Error, fields []field, w units.Weight, h units.Height) string {
	switch {
	case e.MessageID == apiclient.MessageHeightRange && h == units.FootInch && len(e.Args) == 2:
		lo, hi, ok := limits(e.Args[0], e.Args[1])
		if ok {
			return fmt.Sprintf("Height must be between %s and %s.", units.Feet(lo), units.Feet(hi))
		}
	case e.MessageID == apiclient.MessageValueRange && w.Mass() == units.Pound && len(e.Args) == 3:
		lo, hi, ok := limits(e.Args[1], e.Args[2])
		for _, f := range fields {
			if ok && f.Key == e.Args[0] && f.Unit == kgUnit {
				// Rounded inwards, so that the limits as written are accepted.
				lo, hi = w.ToKg(math.Ceil(w.FromKg(lo)*10)/10), w.ToKg(math.Floor(w.FromKg(hi)*10)/10)
				say := func(kg float64) string {
					return strings.TrimSpace(massText(f.Key, kg, 1, w) + " " + unitAfter(f.Key, w))
				}
				return fmt.Sprintf("%s must be between %s and %s.", f.Label, say(lo), say(hi))
			}
		}
	}
	return e.Message
}

func limits(lo, hi string) (float64, float64, bool) {
	a, errA := strconv.ParseFloat(lo, 64)
	b, errB := strconv.ParseFloat(hi, 64)
	return a, b, errA == nil && errB == nil
}

// unitAfter is the unit to write after massText.
func unitAfter(key string, w units.Weight) string {
	if key == weightKey {
		return w.BodyUnit()
	}
	return string(w.Mass())
}

// ---- estimates ----

// estimateFields are the fields of the estimates with the units they are shown in.
func estimateFields(w units.Weight) []estimate.Field {
	out := make([]estimate.Field, len(estimate.Fields))
	for i, f := range estimate.Fields {
		f.Unit = unitOf(f.Key, f.Unit, w)
		out[i] = f
	}
	return out
}

// daysIn are the days with their masses converted to the unit the charts draw (w.Mass(), so that the
// axes have round numbers). The stored result is not changed.
func daysIn(days []estimate.DayEstimate, w units.Weight) []estimate.DayEstimate {
	if w.Mass() == units.Kilogram {
		return days
	}
	mass := map[string]bool{}
	for _, f := range estimate.Fields {
		mass[f.Key] = f.Unit == kgUnit
	}
	convert := func(p *float64) *float64 {
		if p == nil {
			return nil
		}
		v := w.FromKg(*p)
		return &v
	}
	out := make([]estimate.DayEstimate, len(days))
	for i, d := range days {
		values := make(map[string]estimate.Value, len(d.Values))
		for k, v := range d.Values {
			if mass[k] {
				v.V, v.SD, v.Raw, v.Scan = w.FromKg(v.V), convert(v.SD), convert(v.Raw), convert(v.Scan)
			}
			values[k] = v
		}
		d.Values = values
		out[i] = d
	}
	return out
}

// valueText writes a value of an estimate that daysIn converted.
type valueText func(float64) string

// textFor writes the values of key that need their units said with them, a weight in stone; nil for
// every other value, which is a number with its unit beside it.
func textFor(key string, w units.Weight) valueText {
	if key != weightKey || w != units.Stone {
		return nil
	}
	return func(lb float64) string { return w.Body(units.Pound.ToKg(lb), 1) }
}

// cellText is textFor for the daily table, where a weight in pounds has one decimal too.
func cellText(key string, w units.Weight) valueText {
	if key == weightKey && w == units.Pound {
		return func(lb float64) string { return strconv.FormatFloat(lb, 'f', 1, 64) }
	}
	return textFor(key, w)
}

// write is v written with text, or with the usual two decimals.
func (text valueText) write(v float64) string {
	if text == nil {
		return fmt.Sprintf("%.2f", v)
	}
	return text(v)
}
