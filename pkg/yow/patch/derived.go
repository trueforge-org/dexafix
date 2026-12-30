package patch

import (
	"encoding/hex"
	"errors"
	"slices"

	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// ApplyDerived builds the image of a sealed derived recipe from the stock image: the stock image
// itself or the image of the checker's recipe, then the recipe's writes into the application, then
// the checksums. It gives the recipe's output only.
func (c Checker) ApplyDerived(stock []byte, derived recipe.Recipe) ([]byte, error) {
	out, _, err := c.buildDerived(stock, derived, false)
	if err != nil {
		return nil, err
	}
	if len(out) != derived.OutputSize || digest(out) != derived.OutputSHA256 {
		return nil, errors.New("Generated image differs from the recipe")
	}
	return out, nil
}

// Seal returns the derived recipe with its missing before-hashes, its output size and its output
// hash filled in. A before-hash that is there must still hold.
func (c Checker) Seal(stock []byte, derived recipe.Recipe) (recipe.Recipe, error) {
	out, writes, err := c.buildDerived(stock, derived, true)
	if err != nil {
		return recipe.Recipe{}, err
	}
	derived.Writes, derived.OutputSize, derived.OutputSHA256 = writes, len(out), digest(out)
	return derived, nil
}

func (c Checker) buildDerived(stock []byte, derived recipe.Recipe, seal bool) ([]byte, []recipe.Write, error) {
	m, err := modelOf(c.Recipe.Model)
	if err != nil {
		return nil, nil, err
	}
	if derived.Model != m.name && derived.Model != m.key {
		return nil, nil, errors.New("Recipe is for another model")
	}
	var base []byte
	switch derived.Base {
	case recipe.BaseStock:
		if len(stock) != c.Recipe.SourceSize || digest(stock) != c.Recipe.SourceSHA256 {
			return nil, nil, errors.New("Stock image hash/length mismatch")
		}
		if _, err := c.Inspect(stock); err != nil {
			return nil, nil, err
		}
		base = stock
	case c.Recipe.ID:
		if base, err = c.Apply(stock); err != nil {
			return nil, nil, err
		}
	default:
		return nil, nil, errors.New("Unknown recipe base")
	}
	appStart, appSize, err := application(base, m.key)
	if err != nil {
		return nil, nil, err
	}
	// The last word of the application and the word the running code reads are versions.
	last := appStart + appSize - 4
	runtime := c.Recipe.ExpansionAt - 4
	if m.key == "WBS13" {
		runtime = c.Recipe.RuntimeVersionOffset
	}
	out := slices.Clone(base)
	writes := slices.Clone(derived.Writes)
	end := appStart
	for i, w := range writes {
		value, err := hex.DecodeString(w.Hex)
		if err != nil || len(value) != w.Length || w.Length <= 0 {
			return nil, nil, errors.New("Invalid replacement bytes")
		}
		if w.Offset < end || w.Offset > last || w.Length > last-w.Offset {
			return nil, nil, errors.New("Write outside the application, over its version word or out of order")
		}
		end = w.Offset + w.Length
		if w.Offset < runtime+4 && end > runtime {
			return nil, nil, errors.New("Write over the running version word")
		}
		before := digest(out[w.Offset:end])
		if seal && w.BeforeSHA256 == "" {
			writes[i].BeforeSHA256 = before
		} else if w.BeforeSHA256 != before {
			return nil, nil, errors.New("Invalid replacement preimage")
		}
		copy(out[w.Offset:end], value)
	}
	// The writes stay inside the application, so the layout is still the base's.
	checksums(out, m.key, appStart, appSize)
	report, err := c.Inspect(out)
	if err != nil {
		return nil, nil, err
	}
	if report.Class != Custom {
		return nil, nil, errors.New("Derived recipe gives a known image")
	}
	return out, writes, nil
}
