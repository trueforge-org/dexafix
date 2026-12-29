package imagesim_test

import (
	"bytes"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

func TestEveryFamilyHasAStockImageAReleaseAndARecipe(t *testing.T) {
	for _, m := range []string{"WS30", "WBS05S", "WBS13"} {
		im := imagesim.New(m)
		if len(im.Release) <= len(im.Stock) || imagesim.Hash(im.Stock) != im.Recipe.SourceSHA256 ||
			imagesim.Hash(im.Release) != im.Recipe.OutputSHA256 || len(im.Recipe.Writes) == 0 || len(im.Recipe.Resources) != 3 {
			t.Errorf("%s: %+v", m, im.Recipe)
		}
	}
}

func TestImagesOfOneStockVersionShareTheStockImage(t *testing.T) {
	a, b := imagesim.New("WBS06"), imagesim.NewVersions("WBS06", imagesim.StockVersion, 101)
	if !bytes.Equal(a.Stock, b.Stock) || bytes.Equal(a.Release, b.Release) || b.Recipe.ID != "yow101" {
		t.Fatal(b.Recipe.ID)
	}
	tree := imagesim.Tree(a, b)
	name, data := a.File()
	if name != "WBS06/1000/yow100.json" || !bytes.Equal(tree[name].Data, data) || bytes.Contains(data, []byte(`"id"`)) || len(tree) != 2 {
		t.Fatal(name, len(tree))
	}
	if pin := a.Pin(); pin.Model != "WBS06" || pin.Stock.SHA256 != imagesim.Hash(a.Stock) || pin.Patched.SHA256 != imagesim.Hash(a.Release) {
		t.Fatal(pin)
	}
}

func TestTheSleepMatsBuildsShareOneStockImage(t *testing.T) {
	a, b, c := imagesim.NewSleep(129), imagesim.NewSleep(105), imagesim.New("WSM02")
	if !bytes.Equal(a.Stock, b.Stock) || !bytes.Equal(a.Stock, c.Stock) || bytes.Equal(a.Release, b.Release) {
		t.Fatal("the stock images or the releases")
	}
	for _, im := range []imagesim.Image{a, b, c} {
		r := im.Recipe
		if r.Model != "WSM02" || r.Bootloader != 6 || r.StackPointer != 0x20010000 || r.FlashLimit != 0x7fff8 || r.MaxSize != 1024000 ||
			r.ExpansionSize != 9216 || r.HostLimit != 48 || len(r.Resources) != 3 || imagesim.Hash(im.Release) != r.OutputSHA256 {
			t.Errorf("%+v", r)
		}
	}
	if a.Recipe.Version != 129 || b.Recipe.Version != 105 || c.Recipe.Version != imagesim.ReleaseVersion {
		t.Error("versions")
	}
	if name, _ := a.File(); name != "WSM02/1000/ot129.json" || a.Pin().Model != "WSM02" {
		t.Error(name, a.Pin().Model)
	}
}
