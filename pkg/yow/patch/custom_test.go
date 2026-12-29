package patch_test

import (
	"bytes"
	"encoding/hex"
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

// own is an unsealed recipe that writes value at offset.
func own(model, base string, offset int, value []byte) recipe.Custom {
	return recipe.Custom{Format: recipe.FormatCustom, ID: "test", Label: "Test", Model: model, Base: base,
		Writes: []recipe.Write{{Offset: offset, Length: len(value), Hex: hex.EncodeToString(value)}}}
}

func TestAnOwnRecipeIsSealedAndAppliedOnBothBases(t *testing.T) {
	for _, model := range []string{"WS30", "WBS13", "WBS05S"} {
		for _, base := range []string{recipe.BaseStock, "yow100"} {
			im := imagesim.New(model)
			value := []byte{0xAA, 0xBB}
			c, err := patch.Seal(im.Stock, im.Recipe, own(model, base, appStart(model)+32, value))
			if err != nil {
				t.Fatalf("%s %s: %v", model, base, err)
			}
			out, err := patch.ApplyCustom(im.Stock, im.Recipe, c)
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

func TestOwnRecipesAreRefused(t *testing.T) {
	const app = 0x84
	im := imagesim.New("WBS06")
	value := []byte{0xAA, 0xBB}
	good := own("WBS06", recipe.BaseStock, app+32, value)
	write := func(offset int, v []byte) recipe.Custom { return own("WBS06", recipe.BaseStock, offset, v) }
	for _, tc := range []struct {
		name   string
		own    recipe.Custom
		change func(*patch.Checker)
		want   string
	}{
		{"unknown checker model", good, func(c *patch.Checker) { c.Recipe.Model = "x" }, "Unsupported"},
		{"another model", own("WS30", recipe.BaseStock, app+32, value), nil, "another model"},
		{"unknown base", own("WBS06", "x", app+32, value), nil, "base"},
		{"the base is another recipe", own("WBS06", "yow101", app+32, value), nil, "base"},
		{"YOW's release cannot be built", own("WBS06", "yow100", app+32, value), func(c *patch.Checker) { c.Recipe.ExpansionSize = 1 }, "expansion"},
		{"another stock image", good, func(c *patch.Checker) { c.Recipe.SourceSize++ }, "hash/length"},
		{"stock that fails inspection", good, func(c *patch.Checker) { c.Blocked[imagesim.Hash(im.Stock)] = true }, "defective"},
		{"bytes that are not hex", recipe.Custom{Model: "WBS06", Base: recipe.BaseStock, Writes: []recipe.Write{{Offset: app + 32, Length: 1, Hex: "z"}}}, nil, "bytes"},
		{"before the application", write(app-1, value), nil, "outside"},
		{"over the tail version", write(app+imagesim.AppSize-5, value), nil, "outside"},
		{"in another section", write(app+imagesim.AppSize+1, value), nil, "outside"},
		{"into the running version word", write(app+imagesim.RuntimeAt-1, value), nil, "running version"},
		{"the end of the running version word", write(app+imagesim.RuntimeAt+3, value), nil, "running version"},
		{"a wrong before-hash", func() recipe.Custom {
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
			_, err := c.Seal(im.Stock, tc.own)
			wantError(t, err, tc.want)
		})
	}
}

func TestAnUnsealedOrOutdatedOwnRecipeIsNotApplied(t *testing.T) {
	im := imagesim.New("WBS06")
	c := own("WBS06", recipe.BaseStock, 0x84+32, []byte{1, 2})
	_, err := patch.ApplyCustom(im.Stock, im.Recipe, c)
	wantError(t, err, "preimage")
	sealed, err := patch.Seal(im.Stock, im.Recipe, c)
	if err != nil {
		t.Fatal(err)
	}
	if c.Writes[0].BeforeSHA256 != "" {
		t.Error("Seal changed its argument")
	}
	sealed.OutputSHA256 = imagesim.Hash(nil)
	_, err = patch.ApplyCustom(im.Stock, im.Recipe, sealed)
	wantError(t, err, "differs from the recipe")
}

func TestABaseWhoseApplicationCannotBeFoundIsRefused(t *testing.T) {
	// A sound WBS05S image whose application record is not the first: an end marker is, and it leaves
	// the word at 0x10 free for the checksum that inspection wants there.
	im := imagesim.New("WBS05S")
	d := markerFirst(slices.Clone(im.Stock))
	set(d, 0x10, uint32(get(d, 32))) // the application record's checksum
	d = reseal05sHeader(d)
	im.Recipe.SourceSHA256 = imagesim.Hash(d)
	_, err := patch.Seal(d, im.Recipe, own("WBS05S", recipe.BaseStock, 0x68+32, []byte{1}))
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
