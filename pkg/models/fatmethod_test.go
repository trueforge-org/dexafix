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
