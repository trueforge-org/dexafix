// Package recipe reads the firmware recipes of the tree pkg/recipes, YOW's and DexaFix's own. It
// loads them strictly and says which image each one must give. It never parses a firmware image; that
// is pkg/yow/patch.
package recipe

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The formats. A complete recipe (stock image to patched image) is YOW's or ours, the same fields
// with an id, a label and a description; an add-on writes a few bytes on top of one of them or of the
// stock image.
const (
	FormatYOW    = "YOW-recipe-v1"
	FormatImage  = "DexaFix-image-v1"
	FormatCustom = "DexaFix-recipe-v1"
)

// The release status of an output: a complete recipe's "released" unless it says otherwise (for
// example "candidate"), and "custom" for an add-on.
const (
	StatusReleased = "released"
	StatusCustom   = "custom"
)

// Recipe is a complete recipe, with the fields of its JSON file. YOW's have no id, label or
// description in the file: Parse derives the first two from the version.
type Recipe struct {
	Format               string     `json:"format"`
	Model                string     `json:"model"` // YOW's key (WBS03, not WS30)
	Version              uint32     `json:"version"`
	StockVersion         uint32     `json:"stockVersion"`
	RuntimeVersion       *uint32    `json:"runtimeVersion"`
	Bootloader           uint32     `json:"bootloader"`
	Container            string     `json:"container"`
	SourceSize           int        `json:"sourceSize"`
	OutputSize           int        `json:"outputSize"`
	SourceSHA256         string     `json:"sourceSha256"`
	OutputSHA256         string     `json:"outputSha256"`
	URL                  string     `json:"url"`
	OwnerProtocol        int        `json:"ownerProtocol"`
	HostLimit            int        `json:"hostLimit"`
	MaxSize              int        `json:"maxSize"`
	FlashLimit           uint32     `json:"flashLimit"` // 0: the default of 512 KiB
	StackPointer         uint32     `json:"stackPointer"`
	RuntimeVersionOffset int        `json:"runtimeVersionOffset"`
	ApplicationMaxSize   int        `json:"applicationMaxSize"`
	ExpansionAt          int        `json:"expansionAt"`
	ExpansionSize        int        `json:"expansionSize"`
	SourceCopies         []Copy     `json:"sourceCopies"`
	Resources            []Resource `json:"resources"`
	Writes               []Write    `json:"writes"`
	ReleaseSource        string     `json:"releaseSource"`
	Transport            string     `json:"transport"`
	ReleaseStatus        string     `json:"releaseStatus"`
	ID                   string     `json:"id,omitempty"`
	Label                string     `json:"label,omitempty"`
	Description          string     `json:"description,omitempty"`
}

// Copy takes bytes of the stock image into the inserted space.
type Copy struct {
	SourceOffset int `json:"sourceOffset"`
	Offset       int `json:"offset"`
	Length       int `json:"length"`
}

// Resource is what a section other than the application must be.
type Resource struct {
	Index   int    `json:"index"`
	Type    uint32 `json:"type"`
	Size    int    `json:"size"`
	Version uint32 `json:"version"`
	SHA256  string `json:"sha256"`
}

// Write replaces bytes, after checking what was there.
type Write struct {
	Offset       int    `json:"offset"`
	Length       int    `json:"length"`
	Hex          string `json:"hex"`
	BeforeSHA256 string `json:"beforeSha256"`
}

// Custom is an add-on: same-length writes into the application, on top of the stock image or of the
// image of a complete recipe.
type Custom struct {
	Format       string  `json:"format"`
	ID           string  `json:"id"`
	Label        string  `json:"label"`
	Description  string  `json:"description"`
	Model        string  `json:"model"`
	Base         string  `json:"base"` // BaseStock or the id of a complete recipe of the folder
	Writes       []Write `json:"writes"`
	OutputSize   int     `json:"outputSize"`
	OutputSHA256 string  `json:"outputSha256"`
	StockVersion uint32  `json:"-"` // of the folder it is in; set by Load
}

// BaseStock is the base of an add-on that writes on the stock image.
const BaseStock = "stock"

var (
	shaRE = regexp.MustCompile(`^[0-9a-f]{64}$`)
	idRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	relRE = regexp.MustCompile(`^(yow|ot)[0-9]+$`) // YOW's and OpenThings' ids, which none of ours may take
)

// ownID tells whether one of our recipes may have this id.
func ownID(id string) bool { return idRE.MatchString(id) && id != BaseStock && !relRE.MatchString(id) }

// model is a scale or a sleep mat: our name, and the name its recipes and their folder use.
type model struct{ name, key string }

// modelOf finds a scale, by our name or YOW's key, or a sleep mat.
func modelOf(name string) (model, bool) {
	if p, ok := yowprofile.Lookup(name); ok {
		return model{p.Name, p.YOWKey}, true
	}
	p, ok := yowprofile.SleepLookup(name)
	return model{p.Name, p.Name}, ok
}

// allModels are the scales and then the sleep mats, in the order of their profiles.
func allModels() []model {
	var out []model
	for _, p := range yowprofile.Profiles() {
		out = append(out, model{p.Name, p.YOWKey})
	}
	for _, p := range yowprofile.SleepProfiles() {
		out = append(out, model{p.Name, p.Name})
	}
	return out
}

// decode reads exactly one JSON value into v and refuses unknown fields.
func decode(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("Invalid recipe: %w", err)
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("Invalid recipe: data after the JSON object")
	}
	return nil
}

// Parse reads a complete recipe: one of YOW's, one of OpenThings' for a sleep mat (the same format)
// or one of ours. Unknown fields are refused, so that a
// new field of YOW's is noticed. The offsets are checked against the image when the recipe is applied.
func Parse(data []byte) (Recipe, error) {
	// The three fields that are ours alone, to tell whether a file has them at all.
	var in struct {
		Recipe
		ID          json.RawMessage `json:"id"`
		Label       json.RawMessage `json:"label"`
		Description json.RawMessage `json:"description"`
	}
	if err := decode(data, &in); err != nil {
		return Recipe{}, err
	}
	r := in.Recipe
	switch r.Format {
	case FormatYOW:
		if in.ID != nil || in.Label != nil || in.Description != nil {
			return Recipe{}, errors.New("Invalid recipe: YOW's format has no id, label or description")
		}
		version := strconv.FormatUint(uint64(r.Version), 10)
		r.ID, r.Label = "yow"+version, "YOW release "+version
		if _, ok := yowprofile.SleepLookup(r.Model); ok {
			r.ID, r.Label = "ot"+version, "OpenThings build "+version
		}
	case FormatImage:
		if err := decode(data, &r); err != nil {
			return Recipe{}, err
		}
		if !ownID(r.ID) || r.Label == "" || r.Description == "" {
			return Recipe{}, errors.New("Invalid recipe: id, label or description")
		}
	default:
		return Recipe{}, errors.New("Invalid recipe: unknown format")
	}
	m, ok := modelOf(r.Model)
	switch {
	case !ok || m.key != r.Model:
		return Recipe{}, errors.New("Invalid recipe: unknown model")
	case r.Version == 0 || r.SourceSize <= 0 || r.OutputSize <= 0 || r.MaxSize <= 0 || r.ExpansionAt < 4:
		return Recipe{}, errors.New("Invalid recipe: version, sizes or expansion missing")
	case !shaRE.MatchString(r.SourceSHA256) || !shaRE.MatchString(r.OutputSHA256):
		return Recipe{}, errors.New("Invalid recipe: image hash missing")
	case len(r.Resources) == 0 || len(r.Writes) == 0:
		return Recipe{}, errors.New("Invalid recipe: resources or writes missing")
	}
	if p, ok := yowprofile.SleepLookup(r.Model); ok && (r.Bootloader != uint32(p.Bootloader) || r.StackPointer != p.StackPointer ||
		r.FlashLimit != p.FlashLimit || r.MaxSize != p.MaxSize || r.ExpansionSize != p.ExpansionSize ||
		r.HostLimit != p.HostnameLimit || len(r.Resources) != len(p.Resources)) {
		return Recipe{}, errors.New("Invalid recipe: the limits are not those of the sleep mat")
	}
	return r, nil
}

// Status is the release status of the recipe's output.
func (r Recipe) Status() string {
	if r.ReleaseStatus == "" {
		return StatusReleased
	}
	return r.ReleaseStatus
}

// ParseDraft reads an own recipe that may not be sealed yet: the before-hashes, the output size and
// the output hash may be left out. Everything else is checked.
func ParseDraft(data []byte) (Custom, error) {
	var c Custom
	if err := decode(data, &c); err != nil {
		return Custom{}, err
	}
	_, known := yowprofile.Lookup(c.Model)
	switch {
	case c.Format != FormatCustom:
		return Custom{}, errors.New("Invalid recipe: unknown format")
	case !ownID(c.ID) || c.Label == "":
		return Custom{}, errors.New("Invalid recipe: id or label")
	case !known:
		return Custom{}, errors.New("Invalid recipe: unknown model")
	case c.Base != BaseStock && !idRE.MatchString(c.Base):
		return Custom{}, errors.New("Invalid recipe: base must be stock or the id of a recipe")
	case len(c.Writes) == 0:
		return Custom{}, errors.New("Invalid recipe: no writes")
	case c.OutputSize < 0 || (c.OutputSHA256 != "" && !shaRE.MatchString(c.OutputSHA256)):
		return Custom{}, errors.New("Invalid recipe: output size or hash")
	}
	end := 0
	for _, w := range c.Writes {
		// length is compared with the decoded bytes first, so offset+length cannot overflow
		// past what the next write is checked against.
		if len(w.Hex)%2 != 0 || w.Length != len(w.Hex)/2 || w.Length == 0 || w.Offset < end || w.Offset > 1<<30 {
			return Custom{}, errors.New("Invalid recipe: writes must be in order, apart and as long as their bytes")
		}
		if w.BeforeSHA256 != "" && !shaRE.MatchString(w.BeforeSHA256) {
			return Custom{}, errors.New("Invalid recipe: before-hash")
		}
		end = w.Offset + w.Length
	}
	return c, nil
}

// ParseCustom reads a sealed own recipe.
func ParseCustom(data []byte) (Custom, error) {
	c, err := ParseDraft(data)
	if err != nil {
		return Custom{}, err
	}
	sealed := c.OutputSize > 0 && c.OutputSHA256 != ""
	for _, w := range c.Writes {
		sealed = sealed && w.BeforeSHA256 != ""
	}
	if !sealed {
		return Custom{}, errors.New("Invalid recipe: not sealed")
	}
	return c, nil
}
