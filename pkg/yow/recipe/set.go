package recipe

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/trueforge-org/dexafix/pkg/recipes"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// ErrUnknown is returned for a model or a recipe that there is no recipe for.
var ErrUnknown = errors.New("Unsupported scale model or recipe")

// Entry is one recipe of a set: what it starts from and what it gives. Recipe and AddOn are shared
// with the set and must not be changed.
type Entry struct {
	Model string // our name (WS30, not WBS03)
	// Ref names the recipe within its model: "<stock version>/<id>".
	Ref, ID, Label, Description string
	// The stock image it starts from.
	StockVersion      uint32
	SourceSize        int
	SourceSHA256, URL string
	// The image it gives.
	Version       uint32
	Size          int
	SHA256        string
	ReleaseStatus string
	// Default is set for the recipe whose output is the model's pinned release.
	Default bool
	// Recipe is the complete recipe that supplies the checks: the recipe itself, or what an add-on is
	// built with (its base, and for an add-on on the stock image the folder's default or first).
	Recipe Recipe
	AddOn  *Custom // nil for a complete recipe
}

// Set is a set of recipes. Embedded gives the one DexaFix ships, Load one of a tree of its own.
type Set struct{ entries []Entry }

// Output is the image a recipe must give.
type Output struct {
	Model         string // our name
	Ref           string
	Size          int
	SHA256        string
	ReleaseStatus string
}

var embedded = sync.OnceValues(func() (Set, error) { return Load(recipes.FS(), Pins()) })

// Pins are the pins that name the default recipe of each model: YOW's releases of the scales and the
// target build of each sleep mat.
func Pins() []yowprofile.Firmware {
	out := yowprofile.Firmwares()
	for _, f := range yowprofile.SleepFirmwares() {
		target, _ := f.Target() // a test holds that there is one
		out = append(out, yowprofile.Firmware{Model: f.Model, StockURL: f.StockURL, Stock: f.Stock, Patched: target.Image})
	}
	return out
}

// Embedded returns every recipe in the binary (pkg/recipes), read once.
func Embedded() (Set, error) { return embedded() }

// Load reads a tree of recipes, <YOW's model key>/<stock version>/<id>.json; README.md files are left
// alone. A model key is YOW's for a scale and our name for a sleep mat. The pins name the default recipe of each of their models: the one that gives the pinned
// patched image. The entries are in the order of the profiles, the stock versions and the ids.
func Load(files fs.FS, pins []yowprofile.Firmware) (Set, error) {
	models, err := readDir(files, ".")
	if err != nil {
		return Set{}, err
	}
	present := map[string]bool{}
	for _, m := range models {
		if p, ok := modelOf(m.Name()); !m.IsDir() || !ok || p.key != m.Name() {
			return Set{}, fmt.Errorf("%s: Invalid recipe: not the folder of a model", m.Name())
		}
		present[m.Name()] = true
	}
	var s Set
	for _, p := range allModels() {
		if !present[p.key] {
			continue
		}
		versions, err := stockVersions(files, p.key)
		if err != nil {
			return Set{}, err
		}
		for _, v := range versions {
			entries, err := loadFolder(files, p, v, pinned(pins, p.name))
			if err != nil {
				return Set{}, err
			}
			s.entries = append(s.entries, entries...)
		}
	}
	outputs := map[string]string{}
	for _, e := range s.entries {
		name := e.Model + " " + e.Ref
		if other, ok := outputs[e.SHA256]; ok {
			return Set{}, fmt.Errorf("Invalid recipe: %s and %s give the same image", other, name)
		}
		outputs[e.SHA256] = name
	}
	for _, f := range pins {
		if _, err := s.Get(f.Model, ""); err != nil {
			return Set{}, fmt.Errorf("Invalid recipe: no recipe gives the pinned image of %s", f.Model)
		}
	}
	return s, nil
}

// pinned is the pin of a model (our name), empty without one.
func pinned(pins []yowprofile.Firmware, name string) yowprofile.Firmware {
	for _, f := range pins {
		if f.Model == name {
			return f
		}
	}
	return yowprofile.Firmware{}
}

// readDir lists a folder of the tree without its README.md.
func readDir(files fs.FS, dir string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(files, dir)
	return slices.DeleteFunc(entries, func(e fs.DirEntry) bool { return e.Name() == "README.md" && !e.IsDir() }), err
}

// StockVersion reads the name of a version folder: a positive number without leading zeros.
func StockVersion(name string) (uint32, error) {
	v, err := strconv.ParseUint(name, 10, 32)
	if err != nil || v == 0 || strconv.FormatUint(v, 10) != name {
		return 0, fmt.Errorf("%s: Invalid recipe: not the folder of a stock version", name)
	}
	return uint32(v), nil
}

// stockVersions are the version folders of a model, in order.
func stockVersions(files fs.FS, key string) ([]uint32, error) {
	entries, err := readDir(files, key)
	if err != nil {
		return nil, err
	}
	var out []uint32
	for _, e := range entries {
		v, err := StockVersion(e.Name())
		if err != nil || !e.IsDir() {
			return nil, fmt.Errorf("%s/%s: Invalid recipe: not the folder of a stock version", key, e.Name())
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return out, nil
}

// readFolder reads the recipes of one folder, each in order of the ids; the add-ons only if asked.
func readFolder(files fs.FS, dir string, p model, stock uint32, withAddOns bool) (complete []Recipe, addOns []Custom, err error) {
	entries, err := readDir(files, dir)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range entries {
		name := path.Join(dir, f.Name())
		fail := func(why string) ([]Recipe, []Custom, error) {
			return nil, nil, fmt.Errorf("%s: Invalid recipe: %s", name, why)
		}
		id, isJSON := strings.CutSuffix(f.Name(), ".json")
		if !isJSON || f.IsDir() {
			return fail("not a recipe file")
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, nil, err
		}
		var head struct {
			Format string `json:"format"`
		}
		_ = json.Unmarshal(data, &head) // what cannot be read is refused by Parse
		if head.Format == FormatCustom {
			if !withAddOns {
				continue
			}
			c, err := ParseCustom(data)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", name, err)
			}
			if m, _ := modelOf(c.Model); m != p {
				return fail("it is for another model than its folder")
			}
			if c.ID != id {
				return fail("the file is not named after its id")
			}
			c.StockVersion = stock
			addOns = append(addOns, c)
			continue
		}
		r, err := Parse(data)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		switch {
		case r.Model != p.key:
			return fail("it is for another model than its folder")
		case r.StockVersion != stock:
			return fail("it is for another stock version than its folder")
		case r.ID != id:
			return fail("the file is not named after its id")
		case len(complete) > 0 && (r.SourceSHA256 != complete[0].SourceSHA256 || r.SourceSize != complete[0].SourceSize):
			return fail("the complete recipes of a folder start from one stock image")
		}
		complete = append(complete, r)
	}
	slices.SortFunc(complete, func(a, b Recipe) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(addOns, func(a, b Custom) int { return cmp.Compare(a.ID, b.ID) })
	return complete, addOns, nil
}

// baseOf finds the complete recipe an add-on with this base is built with; pin is the model's pinned
// output.
func baseOf(complete []Recipe, base, pin string) (Recipe, error) {
	i := slices.IndexFunc(complete, func(r Recipe) bool {
		if base == BaseStock {
			return r.OutputSHA256 == pin
		}
		return r.ID == base
	})
	if i < 0 && base == BaseStock && len(complete) > 0 {
		i = 0
	}
	if i < 0 {
		return Recipe{}, fmt.Errorf("Invalid recipe: no complete recipe for the base %s", base)
	}
	return complete[i], nil
}

// Base reads from one version folder the complete recipe that an add-on there with this base is built
// with. The add-ons of the folder are not read, so that one can be sealed there.
func Base(folder fs.FS, model string, stockVersion uint32, base string) (Recipe, error) {
	p, ok := modelOf(model)
	if !ok {
		return Recipe{}, ErrUnknown
	}
	complete, _, err := readFolder(folder, ".", p, stockVersion, false)
	if err != nil {
		return Recipe{}, err
	}
	return baseOf(complete, base, pinned(Pins(), p.name).Patched.SHA256)
}

func loadFolder(files fs.FS, p model, stock uint32, pin yowprofile.Firmware) ([]Entry, error) {
	version := strconv.FormatUint(uint64(stock), 10)
	dir := path.Join(p.key, version)
	complete, addOns, err := readFolder(files, dir, p, stock, true)
	if err != nil {
		return nil, err
	}
	var out []Entry
	add := func(e Entry, r Recipe) {
		e.Model, e.Ref, e.StockVersion, e.Recipe = p.name, version+"/"+e.ID, stock, r
		e.SourceSize, e.SourceSHA256, e.URL = r.SourceSize, r.SourceSHA256, r.URL
		if e.URL == "" && r.SourceSHA256 == pin.Stock.SHA256 {
			e.URL = pin.StockURL // OpenThings' recipes do not say where the stock image is
		}
		e.Default = e.SHA256 == pin.Patched.SHA256
		out = append(out, e)
	}
	for _, r := range complete {
		add(Entry{ID: r.ID, Label: r.Label, Description: r.Description, Version: r.Version, Size: r.OutputSize,
			SHA256: r.OutputSHA256, ReleaseStatus: r.Status()}, r)
	}
	for _, c := range addOns {
		base, err := baseOf(complete, c.Base, pin.Patched.SHA256)
		if err != nil {
			return nil, fmt.Errorf("%s/%s.json: %w", dir, c.ID, err)
		}
		output := base.Version
		if c.Base == BaseStock {
			output = stock
		}
		add(Entry{ID: c.ID, Label: c.Label, Description: c.Description, Version: output, Size: c.OutputSize,
			SHA256: c.OutputSHA256, ReleaseStatus: StatusCustom, AddOn: &c}, base)
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

// All returns every recipe.
func (s Set) All() []Entry { return slices.Clone(s.entries) }

// List returns the recipes of a model, by our name or by YOW's key.
func (s Set) List(model string) []Entry {
	p, ok := modelOf(model)
	var out []Entry
	for _, e := range s.entries {
		if ok && e.Model == p.name {
			out = append(out, e)
		}
	}
	return out
}

// Get returns the recipe of a model with this reference; an empty one is the default.
func (s Set) Get(model, ref string) (Entry, error) {
	for _, e := range s.List(model) {
		if ref == e.Ref || ref == "" && e.Default {
			return e, nil
		}
	}
	return Entry{}, ErrUnknown
}

// Default returns the recipe of a model that gives its pinned release.
func (s Set) Default(model string) (Entry, error) { return s.Get(model, "") }

// Expected says which image the recipe of a model and reference must give; an empty reference is the
// default.
func (s Set) Expected(model, ref string) (Output, error) {
	e, err := s.Get(model, ref)
	if err != nil {
		return Output{}, err
	}
	return Output{Model: e.Model, Ref: e.Ref, Size: e.Size, SHA256: e.SHA256, ReleaseStatus: e.ReleaseStatus}, nil
}

// ByOutput finds the recipe that gives the image with this SHA-256.
func (s Set) ByOutput(sha256 string) (Entry, bool) {
	i := slices.IndexFunc(s.entries, func(e Entry) bool { return e.SHA256 == sha256 })
	if i < 0 {
		return Entry{}, false
	}
	return s.entries[i], true
}
