package recipe

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
)

//go:embed custom
var customFiles embed.FS

// ErrUnknown is returned for a model or a recipe id that there is no recipe for.
var ErrUnknown = errors.New("Unsupported scale model or recipe")

// Set is a set of recipes. Embedded gives the one DexaFix ships.
type Set struct {
	YOW    []Recipe
	Custom []Custom
}

// Output is the image a recipe must give.
type Output struct {
	Model         string // our name (WS30, not WBS03)
	ID            string // the own recipe's id; empty for YOW's release
	Size          int
	SHA256        string
	ReleaseStatus string
}

// YOW returns YOW's embedded recipe of a model, by our name or by YOW's key.
func YOW(model string) (Recipe, error) {
	p, ok := yowprofile.Lookup(model)
	if !ok {
		return Recipe{}, ErrUnknown
	}
	data, ok := upstream.Recipe(p.YOWKey)
	if !ok {
		return Recipe{}, ErrUnknown
	}
	return parseFor(data, p.YOWKey)
}

func parseFor(data []byte, key string) (Recipe, error) {
	r, err := Parse(data)
	if err == nil && r.Model != key {
		return Recipe{}, fmt.Errorf("Invalid recipe: it is for %s, not %s", r.Model, key)
	}
	return r, err
}

// Embedded returns every recipe in the binary, in the order of the profiles and of the file names.
func Embedded() (Set, error) {
	return load(customFiles, "custom", YOW)
}

func load(files fs.FS, dir string, yow func(string) (Recipe, error)) (Set, error) {
	var s Set
	for _, p := range yowprofile.Profiles() {
		r, err := yow(p.Name)
		if errors.Is(err, ErrUnknown) {
			continue
		}
		if err != nil {
			return Set{}, err
		}
		s.YOW = append(s.YOW, r)
	}
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return Set{}, err
	}
	for _, e := range entries {
		id, isJSON := strings.CutSuffix(e.Name(), ".json")
		if !isJSON {
			continue
		}
		data, err := fs.ReadFile(files, path.Join(dir, e.Name()))
		if err != nil {
			return Set{}, err
		}
		c, err := ParseCustom(data)
		if err != nil {
			return Set{}, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if c.ID != id {
			return Set{}, fmt.Errorf("%s: Invalid recipe: the file is not named after its id", e.Name())
		}
		s.Custom = append(s.Custom, c)
	}
	return s, nil
}

// Recipe returns the set's YOW recipe of a model, by our name or by YOW's key.
func (s Set) Recipe(model string) (Recipe, error) {
	if p, ok := yowprofile.Lookup(model); ok {
		for _, r := range s.YOW {
			if r.Model == p.YOWKey {
				return r, nil
			}
		}
	}
	return Recipe{}, ErrUnknown
}

// Own returns the set's own recipe with this id for a model.
func (s Set) Own(model, id string) (Custom, error) {
	if p, ok := yowprofile.Lookup(model); ok {
		for _, c := range s.Custom {
			if c.ID == id && (c.Model == p.Name || c.Model == p.YOWKey) {
				return c, nil
			}
		}
	}
	return Custom{}, ErrUnknown
}

// Expected says which image the recipe of a model and id must give; an empty id is YOW's release.
func (s Set) Expected(model, id string) (Output, error) {
	p, ok := yowprofile.Lookup(model)
	if !ok {
		return Output{}, ErrUnknown
	}
	if id == "" {
		r, err := s.Recipe(model)
		if err != nil {
			return Output{}, err
		}
		return Output{Model: p.Name, Size: r.OutputSize, SHA256: r.OutputSHA256, ReleaseStatus: r.Status()}, nil
	}
	c, err := s.Own(model, id)
	if err != nil {
		return Output{}, err
	}
	return Output{Model: p.Name, ID: c.ID, Size: c.OutputSize, SHA256: c.OutputSHA256, ReleaseStatus: StatusCustom}, nil
}

// Status is the release status of the recipe's output.
func (r Recipe) Status() string {
	if r.ReleaseStatus == "" {
		return StatusReleased
	}
	return r.ReleaseStatus
}
