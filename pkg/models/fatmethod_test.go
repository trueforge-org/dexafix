package models

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestFatMethodNamesTheCalculationOfAnFMNumber(t *testing.T) {
	for fm, want := range map[int]FatMethod{
		0: FatMethodNone, 1: FatMethodNone, 2: FatMethodNone, 6: FatMethodNone,
		3: FatMethodStandard, 131: FatMethodStandard, 7: FatMethodStandard, 8: FatMethodStandard, 127: FatMethodStandard,
		4: FatMethodAthlete, 132: FatMethodAthlete, 5: FatMethodStandardPlus5, 9: "", -1: "",
	} {
		if got := FatMethodOf(fm); got != want {
			t.Errorf("fm %d: %q, want %q", fm, got, want)
		}
	}
}

func TestAValuesMetadataIsWrittenWithTheNameOfItsFMAndReadWithoutIt(t *testing.T) {
	four := 4
	b, err := json.Marshal(ScaleReading{Meta: &ValueMeta{FM: &four}})
	if err != nil || !bytes.Contains(b, []byte(`"meta":{"fm":4,"fat_method":"athlete"}`)) {
		t.Fatalf("%s %v", b, err)
	}
	if b, _ = json.Marshal(ValueMeta{}); string(b) != "{}" || (ValueMeta{}).FatMethod() != "" {
		t.Fatalf("no fm: %s", b)
	}
	// What is written is accepted by a strict decoder, and a name that disagrees is not believed.
	dec := json.NewDecoder(bytes.NewReader([]byte(`{"fm":3,"fat_method":"athlete"}`)))
	dec.DisallowUnknownFields()
	var got ValueMeta
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	three := 3
	if !reflect.DeepEqual(got, ValueMeta{FM: &three}) || got.FatMethod() != FatMethodStandard {
		t.Fatalf("%+v", got)
	}
}

func TestAnImportedReadingTakesItsAthleteModeFromTheFatMethod(t *testing.T) {
	meta := func(fm int) *ValueMeta { return &ValueMeta{FM: &fm} }
	for name, c := range map[string]struct {
		r            ScaleReading
		athlete, was bool
		plus5        bool
	}{
		"athlete":                {r: ScaleReading{Source: "withings", Meta: meta(4)}, athlete: true},
		"standard over default":  {r: ScaleReading{Source: SourceYOW, Meta: meta(131)}, was: true},
		"plus 5":                 {r: ScaleReading{Source: "withings", Meta: meta(5)}, was: true, plus5: true},
		"a person's choice":      {r: ScaleReading{Source: "withings", Meta: meta(4), AthleteSet: true}},
		"no composition":         {r: ScaleReading{Source: "withings", Meta: meta(0)}, was: true, athlete: true},
		"an unknown number":      {r: ScaleReading{Source: "withings", Meta: meta(9)}, was: true, athlete: true},
		"no metadata":            {r: ScaleReading{Source: "withings"}, was: true, athlete: true},
		"typed in":               {r: ScaleReading{Source: SourceManual, Meta: meta(4)}},
		"plus 5 under other use": {r: ScaleReading{Source: SourceManual, Meta: meta(5)}},
	} {
		c.r.AthleteMode = c.was
		c.r.ApplyFatMethod()
		if c.r.AthleteMode != c.athlete || c.r.StandardPlus5() != c.plus5 {
			t.Errorf("%s: athlete %v, plus 5 %v", name, c.r.AthleteMode, c.r.StandardPlus5())
		}
	}
}
