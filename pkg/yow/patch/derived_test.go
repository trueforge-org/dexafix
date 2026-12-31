package patch_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

// derived is an unsealed derived recipe that writes value at offset.
func derived(model, base string, offset int, value []byte) recipe.Recipe {
	return recipe.Recipe{Format: recipe.FormatRecipeV2, ID: "test", Label: "Test", Model: model, Base: base,
		Writes: []recipe.Write{{Offset: offset, Length: len(value), Hex: hex.EncodeToString(value)}}}
}

func TestADerivedRecipeIsSealedAndAppliedOnBothBases(t *testing.T) {
	for _, model := range []string{"WS30", "WBS13", "WBS05S"} {
		for _, base := range []string{recipe.BaseStock, "yow100"} {
			im := imagesim.New(model)
			value := []byte{0xAA, 0xBB}
			c, err := patch.Seal(im.Stock, im.Recipe, derived(model, base, appStart(model)+32, value))
			if err != nil {
				t.Fatalf("%s %s: %v", model, base, err)
			}
			out, err := patch.ApplyDerived(im.Stock, im.Recipe, c)
			if err != nil || len(out) != c.OutputSize || imagesim.Hash(out) != c.OutputSHA256 || c.Writes[0].BeforeSHA256 == "" {
				t.Fatalf("%s %s: %v", model, base, err)
			}
			from := im.Stock
			if base == "yow100" {
				from = im.Release
			}
			want := slices.Clone(from)
			copy(want[appStart(model)+32:], value)
			// Everything but checksums is the base with the write.
			repaired, err := patch.Repair(want, model)
			if err != nil || !bytes.Equal(repaired, out) {
				t.Errorf("%s %s: not the base with the write: %v", model, base, err)
			}
			if r, err := patch.NewChecker(im.Recipe).Inspect(out); err != nil || r.Class != patch.Custom {
				t.Errorf("%s %s: %+v %v", model, base, r, err)
			}
			// Sealing again changes nothing.
			if again, err := patch.Seal(im.Stock, im.Recipe, c); err != nil || again.OutputSHA256 != c.OutputSHA256 {
				t.Errorf("%s %s: %v", model, base, err)
			}
		}
	}
}

func TestDerivedRecipesAreRefused(t *testing.T) {
	const app = 0x84
	im := imagesim.New("WBS06")
	value := []byte{0xAA, 0xBB}
	good := derived("WBS06", recipe.BaseStock, app+32, value)
	write := func(offset int, v []byte) recipe.Recipe { return derived("WBS06", recipe.BaseStock, offset, v) }
	for _, tc := range []struct {
		name    string
		derived recipe.Recipe
		change  func(*patch.Checker)
		want    string
	}{
		{"unknown checker model", good, func(c *patch.Checker) { c.Recipe.Model = "x" }, "Unsupported"},
		{"another model", derived("WS30", recipe.BaseStock, app+32, value), nil, "another model"},
		{"unknown base", derived("WBS06", "x", app+32, value), nil, "base"},
		{"the base is another recipe", derived("WBS06", "yow101", app+32, value), nil, "base"},
		{"YOW's release cannot be built", derived("WBS06", "yow100", app+32, value), func(c *patch.Checker) { c.Recipe.ExpansionSize = 1 }, "expansion"},
		{"another stock image", good, func(c *patch.Checker) { c.Recipe.SourceSize++ }, "hash/length"},
		{"stock that fails inspection", good, func(c *patch.Checker) { c.Blocked[imagesim.Hash(im.Stock)] = true }, "defective"},
		{"bytes that are not hex", recipe.Recipe{Model: "WBS06", Base: recipe.BaseStock, Writes: []recipe.Write{{Offset: app + 32, Length: 1, Hex: "z"}}}, nil, "bytes"},
		{"before the application", write(app-1, value), nil, "outside"},
		{"over the tail version", write(app+imagesim.AppSize-5, value), nil, "outside"},
		{"in another section", write(app+imagesim.AppSize+1, value), nil, "outside"},
		{"into the running version word", write(app+imagesim.RuntimeAt-1, value), nil, "running version"},
		{"the end of the running version word", write(app+imagesim.RuntimeAt+3, value), nil, "running version"},
		{"a wrong before-hash", func() recipe.Recipe {
			c := write(app+32, value)
			c.Writes[0].BeforeSHA256 = imagesim.Hash(nil)
			return c
		}(), nil, "preimage"},
		{"an image that fails inspection", write(app, value), nil, "identity"},
		{"nothing changed", write(app+32, im.Stock[app+32:app+34]), nil, "known image"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := patch.NewChecker(im.Recipe)
			if tc.change != nil {
				tc.change(&c)
			}
			_, err := c.Seal(im.Stock, tc.derived)
			wantError(t, err, tc.want)
		})
	}
}

func TestAnUnsealedOrOutdatedDerivedRecipeIsNotApplied(t *testing.T) {
	im := imagesim.New("WBS06")
	c := derived("WBS06", recipe.BaseStock, 0x84+32, []byte{1, 2})
	_, err := patch.ApplyDerived(im.Stock, im.Recipe, c)
	wantError(t, err, "preimage")
	sealed, err := patch.Seal(im.Stock, im.Recipe, c)
	if err != nil {
		t.Fatal(err)
	}
	if c.Writes[0].BeforeSHA256 != "" {
		t.Error("Seal changed its argument")
	}
	sealed.OutputSHA256 = imagesim.Hash(nil)
	_, err = patch.ApplyDerived(im.Stock, im.Recipe, sealed)
	wantError(t, err, "differs from the recipe")
}

// A recipe written in an old DexaFix format and the same recipe in the canonical format parse to
// the same recipe and build the same image.
func TestOldAndCanonicalFormatsBuildTheSameImage(t *testing.T) {
	im := imagesim.New("WBS06")
	sealed, err := patch.Seal(im.Stock, im.Recipe, derived("WBS06", recipe.BaseStock, 0x84+32, []byte{0xAA, 0xBB}))
	if err != nil {
		t.Fatal(err)
	}
	file := func(format string) []byte {
		r := sealed
		r.Format = format
		b, err := json.Marshal(r) // strings and numbers only
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	oldDerived, err := recipe.Parse(file(recipe.FormatRecipeV1))
	if err != nil {
		t.Fatal(err)
	}
	newDerived, err := recipe.Parse(file(recipe.FormatRecipeV2))
	if err != nil {
		t.Fatal(err)
	}
	oldOut, err := patch.ApplyDerived(im.Stock, im.Recipe, oldDerived)
	if err != nil {
		t.Fatal(err)
	}
	newOut, err := patch.ApplyDerived(im.Stock, im.Recipe, newDerived)
	if err != nil || !bytes.Equal(oldOut, newOut) || imagesim.Hash(newOut) != sealed.OutputSHA256 {
		t.Fatalf("the formats differ: %v", err)
	}
	complete := im.Recipe
	complete.Format, complete.ID, complete.Label, complete.Description = recipe.FormatImageV1, "df", "DF", "canonical test"
	oldComplete, err := json.Marshal(complete)
	if err != nil {
		t.Fatal(err)
	}
	complete.Format = recipe.FormatRecipeV2
	newComplete, err := json.Marshal(complete)
	if err != nil {
		t.Fatal(err)
	}
	oldR, err := recipe.Parse(oldComplete)
	if err != nil {
		t.Fatal(err)
	}
	newR, err := recipe.Parse(newComplete)
	if err != nil {
		t.Fatal(err)
	}
	oldImage, err := patch.Apply(im.Stock, oldR)
	if err != nil {
		t.Fatal(err)
	}
	newImage, err := patch.Apply(im.Stock, newR)
	if err != nil || !bytes.Equal(oldImage, newImage) || !bytes.Equal(newImage, im.Release) {
		t.Fatalf("the complete formats differ: %v", err)
	}
}

func TestABaseWhoseApplicationCannotBeFoundIsRefused(t *testing.T) {
	// A sound WBS05S image whose application record is not the first: an end marker is, and it leaves
	// the word at 0x10 free for the checksum that inspection wants there.
	im := imagesim.New("WBS05S")
	d := markerFirst(slices.Clone(im.Stock))
	set(d, 0x10, uint32(get(d, 32))) // the application record's checksum
	d = reseal05sHeader(d)
	im.Recipe.SourceSHA256 = imagesim.Hash(d)
	_, err := patch.Seal(d, im.Recipe, derived("WBS05S", recipe.BaseStock, 0x68+32, []byte{1}))
	wantError(t, err, "layout")
}

func TestRepairPutsZeroedChecksumsBack(t *testing.T) {
	for model, sums := range map[string][]int{
		"WBS06": {0x3C, 0x14, 0x28, 0x80, -4}, "WBS13": {16, 84}, "WBS05S": {0x10, 0x64},
	} {
		im := imagesim.New(model)
		d := slices.Clone(im.Stock)
		for _, at := range sums {
			if at < 0 {
				at += len(d)
			}
			set(d, at, 0)
		}
		out, err := patch.Repair(d, model)
		if err != nil || !bytes.Equal(out, im.Stock) {
			t.Errorf("%s: %v", model, err)
		}
		if bytes.Equal(d, im.Stock) {
			t.Errorf("%s: Repair changed its argument", model)
		}
	}
}

func TestRepairRefusesWhatItCannotRead(t *testing.T) {
	_, err := patch.Repair(nil, "WBS99")
	wantError(t, err, "Unsupported")
	for model, change := range map[string][]func([]byte) []byte{
		"WBS06": {
			func(d []byte) []byte { return d[:0xFF] },
			at(0x48, 1<<31),
			at(0x34, 0x88),
			at(0x38, 1<<31),
			at(0x38, 3),
		},
		"WBS13":  {at(8, 92), at(12, 1<<31)},
		"WBS05S": {at(4, 5), at(8, 0x6C), at(12, 1<<31)},
	} {
		for i, f := range change {
			_, err := patch.Repair(f(imagesim.New(model).Stock), model)
			if err == nil {
				t.Errorf("%s %d: accepted", model, i)
			}
		}
	}
}
