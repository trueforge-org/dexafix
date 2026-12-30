package recipe_test

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

const (
	zeroes = "0000000000000000000000000000000000000000000000000000000000000000"
	ones   = "1111111111111111111111111111111111111111111111111111111111111111"
)

// derivedRecipe is a sealed derived recipe as far as the loader looks; it never applies it.
func derivedRecipe(id, base, output string) recipe.Recipe {
	return recipe.Recipe{Format: recipe.FormatRecipeV2, ID: id, Label: "L " + id, Description: "D", Model: "WBS06", Base: base,
		Writes: []recipe.Write{{Offset: 1, Length: 1, Hex: "00", BeforeSHA256: zeroes}}, OutputSize: 10, OutputSHA256: output}
}

// ours is a complete DexaFix recipe on the stock version of the others.
func ours(id string, release uint32) imagesim.Image {
	i := imagesim.NewVersions("WBS06", imagesim.StockVersion, release)
	i.Recipe.Format, i.Recipe.ID, i.Recipe.Label, i.Recipe.Description = recipe.FormatRecipeV2, id, "Ours", "Our own image"
	return i
}

func put(tree fstest.MapFS, path string, data []byte) fstest.MapFS {
	tree[path] = &fstest.MapFile{Data: data}
	return tree
}

func with(tree fstest.MapFS, i imagesim.Image, r recipe.Recipe) fstest.MapFS {
	path, data := i.Derived(r)
	return put(tree, path, data)
}

func ids(entries []recipe.Entry) string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Model+" "+e.Ref)
	}
	return strings.Join(out, ", ")
}

func TestEveryEmbeddedRecipeLoadsAndItsDefaultIsThePin(t *testing.T) {
	set, err := recipe.Embedded()
	if err != nil || len(set.All()) != 10 { // seven of the scales, WBS08's own, two of the sleep mat
		t.Fatalf("%d recipes: %v", len(set.All()), err)
	}
	for _, pin := range yowprofile.Firmwares() {
		e, err := set.Default(pin.Model)
		if err != nil {
			t.Fatal(pin.Model, err)
		}
		r := e.Recipe
		if !e.Default || e.Recipe.Derived() || e.Provenance != recipe.ProvenanceYOW || e.SourceSHA256 != pin.Stock.SHA256 || e.SourceSize != pin.Stock.Size ||
			e.StockVersion != uint32(pin.Stock.Version) || e.SHA256 != pin.Patched.SHA256 || e.Size != pin.Patched.Size ||
			e.Version != uint32(pin.Patched.Version) || e.URL != pin.StockURL || r.Model == "" || e.ID != r.ID {
			t.Errorf("%s differs from the pins: %+v", pin.Model, e)
		}
		want := recipe.StatusReleased
		if pin.Model == "WBS05" {
			want = "candidate"
		}
		out, err := set.Expected(pin.Model, "")
		if err != nil || out != (recipe.Output{Model: pin.Model, Ref: e.Ref, Size: e.Size, SHA256: e.SHA256, ReleaseStatus: want}) {
			t.Errorf("%s: %+v %v", pin.Model, out, err)
		}
	}
	if e, ok := set.ByOutput(set.List("WSM02")[0].SHA256); !ok || e.Provenance != recipe.ProvenanceOpenThings {
		t.Errorf("the sleep mat's recipe: %+v %v", e, ok)
	}
}

// What the scale core can update from and accepts from an owner comes from the profiles, not the
// recipes, so the two must agree.
func TestEveryEmbeddedRecipeCanBeInstalledByTheBridge(t *testing.T) {
	set, err := recipe.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range set.All() {
		p, scale := yowprofile.Lookup(e.Model)
		if scale && p.DetectionOnly { // a candidate recipe for a detection-only model (WBS08) is not bridge-installable
			continue
		}
		if !scale { // a sleep mat takes its pinned builds only
			mat, _ := yowprofile.SleepFirmwareFor(e.Model)
			if b, ok := mat.Build(int(e.Version)); !ok || b.SHA256 != e.SHA256 || mat.Stock.Version != int(e.StockVersion) {
				t.Errorf("%s %s is not a pinned build", e.Model, e.Ref)
			}
			continue
		}
		pin, _ := yowprofile.FirmwareFor(e.Model)
		stock := int(e.StockVersion)
		if !slices.Contains(p.EnrolledFirmware, stock) && !slices.Contains(p.UpdatableStock, stock) && pin.Stock.Version != stock {
			t.Errorf("%s %s: the profile cannot update from %d", e.Model, e.Ref, stock)
		}
		derivedOnStock := e.Recipe.Derived() && e.Recipe.Base == recipe.BaseStock
		if !derivedOnStock && !slices.Contains(p.OwnerFirmware, int(e.Version)) {
			t.Errorf("%s %s: %d is not an owner version of the profile", e.Model, e.Ref, e.Version)
		}
	}
}

func TestATreeWithSeveralRecipesOfAModel(t *testing.T) {
	release, newer, mine := imagesim.New("WBS06"), imagesim.NewVersions("WBS06", imagesim.StockVersion, 101), ours("mine", 102)
	other := imagesim.NewVersions("WBS06", 999, 103)
	tree := imagesim.Tree(release, newer, mine, other, imagesim.New("WBS13"))
	with(tree, release, derivedRecipe("on-stock", "stock", zeroes))
	with(tree, release, derivedRecipe("on-newer", "yow101", ones))
	put(tree, "README.md", nil)
	put(tree, "WBS06/README.md", nil)
	put(tree, "WBS06/1000/README.md", nil)
	set, err := recipe.Load(tree, []yowprofile.Firmware{newer.Pin()})
	if err != nil {
		t.Fatal(err)
	}
	want := "WBS13 1000/yow100, WBS06 999/yow103, WBS06 1000/mine, WBS06 1000/on-newer, WBS06 1000/on-stock, WBS06 1000/yow100, WBS06 1000/yow101"
	if got := ids(set.All()); got != want {
		t.Fatal(got)
	}
	if got := ids(set.List("WBS13")); got != "WBS13 1000/yow100" || set.List("WBS99") != nil {
		t.Fatal(got)
	}
	def, err := set.Default("WBS06")
	if err != nil || def.Ref != "1000/yow101" || !def.Default {
		t.Fatal(def, err)
	}
	if again, err := set.Get("WBS06", ""); err != nil || again.Ref != def.Ref {
		t.Fatal(again, err)
	}
	e, err := set.Get("WBS06", "1000/mine")
	if err != nil || e.Label != "Ours" || e.Description != "Our own image" || e.ReleaseStatus != recipe.StatusReleased || e.Version != 102 || e.Default ||
		e.Recipe.Derived() || e.Provenance != recipe.ProvenanceDexaFix {
		t.Fatal(e, err)
	}
	// A derived recipe on the stock image keeps its version and is checked with the default; one on
	// a recipe has that recipe's version.
	e, err = set.Get("WBS06", "1000/on-stock")
	if err != nil || e.Version != imagesim.StockVersion || e.Recipe.ID != "on-stock" || e.Base == nil || e.Base.ID != "yow101" ||
		e.Recipe.StockVersion != imagesim.StockVersion || e.ReleaseStatus != recipe.StatusCustom || e.Label != "L on-stock" ||
		e.SourceSize != len(release.Stock) || e.Provenance != recipe.ProvenanceDexaFix {
		t.Fatal(e, err)
	}
	e, err = set.Get("WBS06", "1000/on-newer")
	if err != nil || e.Version != 101 || e.Recipe.ID != "on-newer" || e.Base == nil || e.Base.ID != "yow101" || e.Size != 10 {
		t.Fatal(e, err)
	}
	if got, ok := set.ByOutput(ones); !ok || got.Ref != "1000/on-newer" {
		t.Fatal(got, ok)
	}
	if _, ok := set.ByOutput("none"); ok {
		t.Fatal("found")
	}
	for _, q := range [][2]string{{"WBS06", "1000/none"}, {"WBS06", "yow100"}, {"WS50", ""}, {"WBS99", ""}, {"WBS13", ""}} {
		if _, err := set.Get(q[0], q[1]); !errors.Is(err, recipe.ErrUnknown) {
			t.Error(q, err)
		}
		if _, err := set.Expected(q[0], q[1]); !errors.Is(err, recipe.ErrUnknown) {
			t.Error(q, err)
		}
	}
	// Without a pin, a derived recipe on the stock image is checked with the first complete recipe
	// by name.
	set, err = recipe.Load(tree, nil)
	if err != nil {
		t.Fatal(err)
	}
	if e, err := set.Get("WBS06", "1000/on-stock"); err != nil || e.Base == nil || e.Base.ID != "mine" {
		t.Fatal(e, err)
	}
}

// failing cannot list one folder, or cannot read one file.
type failing struct {
	fstest.MapFS
	list, read string
}

func (f failing) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == f.list {
		return nil, errors.New("broken")
	}
	return f.MapFS.ReadDir(name)
}

func (f failing) ReadFile(name string) ([]byte, error) {
	if name == f.read {
		return nil, errors.New("broken")
	}
	return f.MapFS.ReadFile(name)
}

func TestATreeThatCannotBeLoaded(t *testing.T) {
	im := imagesim.New("WBS06")
	path, data := im.File()
	good := func() fstest.MapFS { return imagesim.Tree(im) }
	changed := func(change func(*imagesim.Image)) []byte {
		x := imagesim.New("WBS06")
		change(&x)
		_, b := x.File()
		return b
	}
	otherStock := ours("two", 101)
	otherStock.Recipe.SourceSHA256 = zeroes
	_, otherStockData := otherStock.File()
	otherSize := ours("two", 101)
	otherSize.Recipe.SourceSize++
	_, otherSizeData := otherSize.File()
	same := ours("two", imagesim.ReleaseVersion)
	_, sameData := same.File()
	pin := im.Pin()
	for name, c := range map[string]struct {
		tree fs.FS
		want string
	}{
		"the root cannot be listed":   {failing{MapFS: good(), list: "."}, "broken"},
		"a model cannot be listed":    {failing{MapFS: good(), list: "WBS06"}, "broken"},
		"a version cannot be listed":  {failing{MapFS: good(), list: "WBS06/1000"}, "broken"},
		"a file cannot be read":       {failing{MapFS: good(), read: path}, "broken"},
		"a file beside the models":    {put(good(), "notes.txt", nil), "folder of a model"},
		"an unknown model":            {put(good(), "WBS99/1000/x.json", data), "folder of a model"},
		"our name of a model":         {put(good(), "WS30/1000/x.json", data), "folder of a model"},
		"a file beside the versions":  {put(good(), "WBS06/x.json", data), "folder of a stock version"},
		"a version that is no number": {put(good(), "WBS06/new/x.json", data), "folder of a stock version"},
		"a version with a zero":       {put(good(), "WBS06/01000/x.json", data), "folder of a stock version"},
		"version zero":                {put(good(), "WBS06/0/x.json", data), "folder of a stock version"},
		"a file with a number":        {put(good(), "WBS06/5", nil), "folder of a stock version"},
		"a file that is not JSON":     {put(good(), "WBS06/1000/notes.txt", nil), "not a recipe file"},
		"a folder of recipes":         {put(good(), "WBS06/1000/x.json/y", nil), "not a recipe file"},
		"a recipe that is not JSON":   {put(good(), "WBS06/1000/x.json", []byte("[")), "Invalid recipe"},
		"a bad derived recipe":        {put(good(), "WBS06/1000/x.json", []byte(`{"format":"DexaFix-recipe-v1"}`)), "Invalid recipe"},
		"a bad canonical derived":     {put(good(), "WBS06/1000/x.json", []byte(`{"format":"DexaFix-recipe-v2","base":"stock"}`)), "Invalid recipe"},
		"another model":               {put(good(), "WBS13/1000/yow100.json", data), "another model"},
		"a derived recipe of another model": {put(imagesim.Tree(imagesim.New("WBS13")), "WBS13/1000/x.json",
			second(im.Derived(derivedRecipe("x", "stock", zeroes)))), "another model"},
		"a derived recipe named otherwise": {put(good(), "WBS06/1000/y.json", second(im.Derived(derivedRecipe("x", "stock", zeroes)))), "named after"},
		"another stock version":            {put(fstest.MapFS{}, "WBS06/1001/yow100.json", data), "another stock version"},
		"a file named otherwise":           {put(good(), "WBS06/1000/yow101.json", data), "named after"},
		"two stock images":                 {put(good(), "WBS06/1000/two.json", otherStockData), "one stock image"},
		"two stock sizes":                  {put(good(), "WBS06/1000/two.json", otherSizeData), "one stock image"},
		"two recipes of one image":         {put(good(), "WBS06/1000/two.json", sameData), "the same image"},
		"a missing base":                   {with(good(), im, derivedRecipe("x", "yow5", zeroes)), "no complete recipe"},
		"a derived recipe as a base": {with(with(good(), im, derivedRecipe("x", "stock", zeroes)), im, derivedRecipe("y", "x", ones)),
			"no complete recipe"},
		"a derived recipe alone": {with(fstest.MapFS{}, im, derivedRecipe("x", "stock", zeroes)), "no complete recipe"},
		"no default":             {imagesim.Tree(imagesim.NewVersions("WBS06", imagesim.StockVersion, 101)), "pinned image of WBS06"},
		"no recipe for a pin":    {imagesim.Tree(imagesim.New("WBS13")), "pinned image of WBS06"},
		"a complete recipe that is wrong": {put(fstest.MapFS{}, path, changed(func(x *imagesim.Image) { x.Recipe.MaxSize = 0 })),
			"sizes"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := recipe.Load(c.tree, []yowprofile.Firmware{pin})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v, want %q", err, c.want)
			}
		})
	}
}

func second(_ string, b []byte) []byte { return b }

func TestTheBaseOfADerivedRecipeIsReadFromItsFolder(t *testing.T) {
	release, newer := imagesim.New("WBS06"), ours("mine", 101)
	tree := imagesim.Tree(release, newer)
	put(tree, "WBS06/1000/draft.json", []byte(`{"format":"DexaFix-recipe-v1"}`))
	put(tree, "WBS06/1000/canonical.json", []byte(`{"format":"DexaFix-recipe-v2","base":"stock"}`))
	folder, err := fs.Sub(tree, "WBS06/1000")
	if err != nil {
		t.Fatal(err)
	}
	for base, want := range map[string]string{"stock": "mine", "yow100": "yow100", "mine": "mine"} {
		r, err := recipe.Base(folder, "WBS06", imagesim.StockVersion, base)
		if err != nil || r.ID != want {
			t.Error(base, r.ID, err)
		}
	}
	if _, err := recipe.Base(folder, "WBS99", imagesim.StockVersion, "stock"); !errors.Is(err, recipe.ErrUnknown) {
		t.Error(err)
	}
	if _, err := recipe.Base(folder, "WBS06", 5, "stock"); err == nil {
		t.Error("another stock version")
	}
	if _, err := recipe.Base(folder, "WBS06", imagesim.StockVersion, "draft"); err == nil {
		t.Error("a derived recipe as a base")
	}
}
