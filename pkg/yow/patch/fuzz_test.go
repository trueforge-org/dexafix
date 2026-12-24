package patch_test

import (
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

// No input makes Inspect or Repair panic. With fix the checksums are recomputed first, so that the
// fuzzer reaches the checks behind them.
func FuzzInspect(f *testing.F) {
	for i, model := range families {
		im := imagesim.New(model)
		f.Add(uint8(i), false, im.Stock)
		f.Add(uint8(i), true, im.Release)
	}
	f.Fuzz(func(t *testing.T, family uint8, fix bool, data []byte) {
		model := families[int(family)%len(families)]
		if fix {
			data = reseal(model, slices.Clone(data))
		}
		c := patch.NewChecker(imagesim.New(model).Recipe)
		if r, err := c.Inspect(data); err == nil && r.Size != len(data) {
			t.Fatalf("size %d of %d", r.Size, len(data))
		}
		_, _ = patch.Repair(data, model)
	})
}

// No image and no numbers of a recipe make Apply panic.
func FuzzApply(f *testing.F) {
	for i, model := range families {
		im := imagesim.New(model)
		r := im.Recipe
		f.Add(uint8(i), im.Stock, r.ExpansionAt, r.ExpansionSize, r.SourceCopies[0].Offset, r.SourceCopies[0].SourceOffset,
			r.SourceCopies[0].Length, r.Writes[0].Offset, r.Writes[0].Length, r.RuntimeVersionOffset)
	}
	f.Fuzz(func(t *testing.T, family uint8, data []byte, at, size, copyTo, copyFrom, copyLength, offset, length, runtime int) {
		model := families[int(family)%len(families)]
		r := imagesim.New(model).Recipe
		r.SourceSize, r.SourceSHA256 = len(data), imagesim.Hash(data)
		r.ExpansionAt, r.ExpansionSize, r.RuntimeVersionOffset = at, size, runtime
		r.SourceCopies[0].Offset, r.SourceCopies[0].SourceOffset, r.SourceCopies[0].Length = copyTo, copyFrom, copyLength
		r.Writes[0].Offset, r.Writes[0].Length = offset, length
		if out, err := patch.Apply(data, r); err == nil && imagesim.Hash(out) != r.OutputSHA256 {
			t.Fatal("an image other than the recipe's")
		}
	})
}
