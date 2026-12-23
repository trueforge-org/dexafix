package units

import (
	"errors"
	"math"
	"testing"
)

func TestParseAndValid(t *testing.T) {
	for in, want := range map[string]Weight{"": Kilogram, "kg": Kilogram, "lb": Pound, "st": Stone, "oz": Kilogram} {
		if got := ParseWeight(in); got != want {
			t.Errorf("ParseWeight(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]Height{"": Centimetre, "cm": Centimetre, "ft": FootInch, "m": Centimetre} {
		if got := ParseHeight(in); got != want {
			t.Errorf("ParseHeight(%q) = %q, want %q", in, got, want)
		}
	}
	for _, s := range []string{"", "kg", "lb", "st"} {
		if !ValidWeight(s) {
			t.Errorf("ValidWeight(%q) = false", s)
		}
	}
	for _, s := range []string{"", "cm", "ft"} {
		if !ValidHeight(s) {
			t.Errorf("ValidHeight(%q) = false", s)
		}
	}
	if ValidWeight("g") || ValidHeight("in") {
		t.Error("an unknown unit is valid")
	}
}

func TestMassConversion(t *testing.T) {
	if Weight("").Mass() != Kilogram || Stone.Mass() != Pound || Pound.Mass() != Pound || Kilogram.Mass() != Kilogram {
		t.Fatal("Mass")
	}
	if got := Kilogram.FromKg(80); got != 80 {
		t.Errorf("kg: %v", got)
	}
	if got := Kilogram.ToKg(80); got != 80 {
		t.Errorf("kg: %v", got)
	}
	if got := Pound.ToKg(180); math.Abs(got-81.6466266) > 1e-9 {
		t.Errorf("180 lb = %v kg", got)
	}
	if got := Stone.FromKg(0.45359237); got != 1 {
		t.Errorf("stone masses are pounds: %v", got)
	}
}

func TestBody(t *testing.T) {
	for _, c := range []struct {
		w          Weight
		kg         float64
		text, unit string
	}{
		{Kilogram, 83.946, "83.95", "kg"},
		{"", 83.946, "83.95", "kg"},
		{Pound, Pound.ToKg(180), "180.0", "lb"},
		{Stone, Pound.ToKg(12*14 + 6), "12 st 6.0 lb", ""},
		// 11 st 13.96 lb rounds to 12 st, never 11 st 14.0 lb.
		{Stone, Pound.ToKg(11*14 + 13.96), "12 st 0.0 lb", ""},
		{Stone, 0, "0 st 0.0 lb", ""},
	} {
		if got := c.w.Body(c.kg, 2); got != c.text {
			t.Errorf("%q.Body(%v) = %q, want %q", c.w, c.kg, got, c.text)
		}
		if got := c.w.BodyUnit(); got != c.unit {
			t.Errorf("%q.BodyUnit() = %q, want %q", c.w, got, c.unit)
		}
	}
}

func TestFeet(t *testing.T) {
	for cm, want := range map[float64]string{180: "5 ft 10.9 in", 182.88: "6 ft 0 in", 182.82: "6 ft 0 in", 50: "1 ft 7.7 in"} {
		if got := Feet(cm); got != want {
			t.Errorf("Feet(%v) = %q, want %q", cm, got, want)
		}
	}
	if got := JoinFeet(6, 0); got != 182.88 {
		t.Errorf("6 ft = %v cm", got)
	}
}

// What is shown in a unit, typed back, is shown the same: no drift.
func TestRoundTrip(t *testing.T) {
	for tenths := 50; tenths < 11000; tenths++ {
		lb := float64(tenths) / 10
		kg := Pound.ToKg(lb)
		if got := math.Round(Pound.FromKg(kg)*10) / 10; got != lb {
			t.Fatalf("lb %v came back as %v", lb, got)
		}
		st, rest := SplitStone(kg)
		if back := JoinStone(float64(st), rest); math.Abs(back-kg) > 1e-9 {
			t.Fatalf("st %v came back as %v", kg, back)
		}
	}
	for tenths := 200; tenths < 1100; tenths++ {
		cm := JoinFeet(0, float64(tenths)/10)
		ft, in := SplitFeet(cm)
		if back := JoinFeet(float64(ft), in); math.Abs(back-cm) > 1e-9 {
			t.Fatalf("height %v came back as %v", cm, back)
		}
	}
}

func TestParseNumber(t *testing.T) {
	for in, want := range map[string]float64{" 80 ": 80, "80.5": 80.5, "80,5": 80.5, "-1": -1} {
		if got, err := ParseNumber(in); err != nil || got != want {
			t.Errorf("ParseNumber(%q) = %v, %v", in, got, err)
		}
	}
	for in, want := range map[string]error{"": ErrNumber, "tall": ErrNumber, "NaN": ErrNumber, "+Inf": ErrNumber,
		"1,234.5": ErrSeparators, "1.234,5": ErrSeparators, "1,000,000": ErrSeparators} {
		if _, err := ParseNumber(in); !errors.Is(err, want) {
			t.Errorf("ParseNumber(%q) error = %v, want %v", in, err, want)
		}
	}
}
