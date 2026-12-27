// Package units converts, writes and reads the units a person may choose for body weight, body
// masses and height. Values are stored and calculated in kg and cm; these functions are for the
// places where a person reads or types one, and nothing else.
package units

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Weight is the unit of the body weight. The body masses follow it, except that they are shown in
// pounds when the weight is in stone.
type Weight string

// Height is the unit of the height.
type Height string

// The units a person can choose. The zero value of either type means the default.
const (
	Kilogram Weight = "kg"
	Pound    Weight = "lb"
	Stone    Weight = "st"

	Centimetre Height = "cm"
	FootInch   Height = "ft"
)

// The exact definitions of the units.
const (
	KgPerPound     = 0.45359237
	PoundsPerStone = 14
	CmPerInch      = 2.54
	InchesPerFoot  = 12
)

// ParseWeight returns the unit s names, and kilograms for anything else (including "").
func ParseWeight(s string) Weight {
	switch w := Weight(s); w {
	case Pound, Stone:
		return w
	}
	return Kilogram
}

// ParseHeight returns the unit s names, and centimetres for anything else (including "").
func ParseHeight(s string) Height {
	if Height(s) == FootInch {
		return FootInch
	}
	return Centimetre
}

// ValidWeight reports whether s can be saved as a choice: a unit, or "" for the default.
func ValidWeight(s string) bool { return s == "" || string(ParseWeight(s)) == s }

// ValidHeight is ValidWeight for the height.
func ValidHeight(s string) bool { return s == "" || string(ParseHeight(s)) == s }

// Mass is the unit a body mass, a change or a spread is shown in: stone is for the body weight only.
func (w Weight) Mass() Weight {
	switch w {
	case Pound, Stone:
		return Pound
	}
	return Kilogram
}

// FromKg converts a mass in kilograms to the unit of w.Mass(). It does not round.
func (w Weight) FromKg(kg float64) float64 {
	if w.Mass() == Pound {
		return kg / KgPerPound
	}
	return kg
}

// ToKg converts a mass in the unit of w.Mass() to kilograms. It does not round.
func (w Weight) ToKg(v float64) float64 {
	if w.Mass() == Pound {
		return v * KgPerPound
	}
	return v
}

// Body writes a body weight given in kilograms: "83.95" or "185.1" without the unit, and for stone
// the whole value with its units, "13 st 3.1 lb". decimals is used for kilograms only; pounds have
// one.
func (w Weight) Body(kg float64, decimals int) string {
	switch w {
	case Pound:
		return strconv.FormatFloat(w.FromKg(kg), 'f', 1, 64)
	case Stone:
		st, lb := SplitStone(kg)
		return fmt.Sprintf("%d st %.1f lb", st, lb)
	}
	return strconv.FormatFloat(kg, 'f', decimals, 64)
}

// BodyUnit is the unit to write after Body; stone has none, because Body says it.
func (w Weight) BodyUnit() string {
	if w == Stone {
		return ""
	}
	return string(w.Mass())
}

// SplitStone splits a weight into whole stones and pounds with one decimal. The total is rounded
// first, so that 14.0 lb cannot appear.
func SplitStone(kg float64) (st int, lb float64) {
	total := math.Round(Pound.FromKg(kg)*10) / 10
	st = int(total / PoundsPerStone)
	return st, math.Round((total-float64(st*PoundsPerStone))*10) / 10
}

// JoinStone is the weight in kilograms of st stones and lb pounds.
func JoinStone(st, lb float64) float64 { return Pound.ToKg(st*PoundsPerStone + lb) }

// SplitFeet splits a height into whole feet and inches with one decimal. The total is rounded
// first, so that 12.0 in cannot appear.
func SplitFeet(cm float64) (ft int, in float64) {
	total := math.Round(cm/CmPerInch*10) / 10
	ft = int(total / InchesPerFoot)
	return ft, math.Round((total-float64(ft*InchesPerFoot))*10) / 10
}

// JoinFeet is the height in centimetres of ft feet and in inches.
func JoinFeet(ft, in float64) float64 { return (ft*InchesPerFoot + in) * CmPerInch }

// Feet writes a height given in centimetres as "5 ft 10.9 in".
func Feet(cm float64) string {
	ft, in := SplitFeet(cm)
	return fmt.Sprintf("%d ft %s in", ft, strconv.FormatFloat(in, 'f', -1, 64))
}

// ErrNumber and ErrSeparators are why ParseNumber refuses a text.
var (
	ErrNumber     = errors.New("not a number")
	ErrSeparators = errors.New("thousands separators are not accepted")
)

// ParseNumber reads a number a person typed, with a decimal point or a decimal comma. A text with
// more than one of them has a thousands separator, which would be read wrong, so it is refused.
func ParseNumber(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if strings.Count(s, ".")+strings.Count(s, ",") > 1 {
		return 0, ErrSeparators
	}
	v, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, ErrNumber
	}
	return v, nil
}
