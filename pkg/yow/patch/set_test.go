package patch_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

// severalRecipes is a WBS06 with two releases of one stock image, one of another stock version, and
// a derived recipe on the stock image and on the default.
func severalRecipes(t *testing.T) (older, def, other imagesim.Image, set recipe.Set) {
	t.Helper()
	older = imagesim.New("WBS06")
	def = imagesim.NewVersions("WBS06", imagesim.StockVersion, 101)
	other = imagesim.NewVersions("WBS06", 999, 102)
	tree := imagesim.Tree(older, def, other)
	for _, base := range []string{recipe.BaseStock, "yow101"} {
		c, err := patch.Seal(def.Stock, def.Recipe, derived("WBS06", base, 0x84+32, []byte(base)))
		if err != nil {
			t.Fatal(err)
		}
		c.ID = "on-" + base
		path, data := def.Derived(c)
		tree[path] = &fstest.MapFile{Data: data}
	}
	set, err := recipe.Load(tree, []yowprofile.Firmware{def.Pin()})
	if err != nil {
		t.Fatal(err)
	}
	return older, def, other, set
}

func TestEveryRecipeOfAModelIsBuiltAndKnown(t *testing.T) {
	older, def, other, set := severalRecipes(t)
	for _, e := range set.List("WBS06") {
		stock := def.Stock
		if e.StockVersion == 999 {
			stock = other.Stock
		}
		image, err := patch.Build(stock, e)
		if err != nil || imagesim.Hash(image) != e.SHA256 {
			t.Fatal(e.Ref, err)
		}
		r, err := patch.InspectSet(set, image, "WBS06")
		if err != nil || r.Class != patch.KnownRelease || r.ReleaseStatus != e.ReleaseStatus || r.Version != e.Version || r.SHA256 != e.SHA256 {
			t.Errorf("%s: %+v %v", e.Ref, r, err)
		}
	}
	for _, tc := range []struct {
		image   []byte
		version uint32
	}{{older.Stock, imagesim.StockVersion}, {other.Stock, 999}} {
		if r, err := patch.InspectSet(set, tc.image, "WBS06"); err != nil || r.Class != patch.KnownStock || r.Version != tc.version {
			t.Errorf("%+v %v", r, err)
		}
	}
	// An image of no recipe is judged by the first recipe that accepts it.
	changed := slices.Clone(other.Stock)
	changed[0x84+200]++
	if r, err := patch.InspectSet(set, reseal("WBS06", changed), "WBS06"); err != nil || r.Class != patch.Custom || r.Version != 999 {
		t.Errorf("%+v %v", r, err)
	}
}

func TestAnImageNoRecipeAcceptsGetsTheDefaultsRefusal(t *testing.T) {
	_, def, _, set := severalRecipes(t)
	damaged := slices.Clone(def.Stock)
	damaged[0x30]++
	_, err := patch.InspectSet(set, reseal("WBS06", damaged), "WBS06")
	wantError(t, err, "Section 1")
	_, err = patch.InspectSet(set, nil, "WBS06")
	wantError(t, err, "size outside")
	_, err = patch.InspectSet(set, nil, "WBS13")
	if !errors.Is(err, recipe.ErrUnknown) {
		t.Error(err)
	}
	_, err = patch.InspectSet(set, nil, "WBS99")
	wantError(t, err, "Unsupported")
	// The output of a recipe that its checks refuse is not a release.
	broken := imagesim.New("WBS06")
	broken.Recipe.Bootloader++
	wrong, err := recipe.Load(imagesim.Tree(broken), nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := patch.InspectSet(wrong, broken.Release, "WBS06")
	wantError(t, err, "bootloader")
	if r.Class != "" {
		t.Error(r)
	}
}

func TestBuildNeedsTheStockImage(t *testing.T) {
	_, def, _, set := severalRecipes(t)
	for _, ref := range []string{"", "1000/on-stock"} {
		e, err := set.Get("WBS06", ref)
		if err != nil {
			t.Fatal(err)
		}
		out, err := patch.Build(def.Release, e)
		wantError(t, err, "hash/length")
		if !bytes.Equal(out, nil) {
			t.Error("an image was returned")
		}
	}
}
