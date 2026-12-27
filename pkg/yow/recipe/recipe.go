// Package recipe holds the firmware recipes: YOW's, embedded by pkg/yow/upstream, and DexaFix's own
// (custom/*.json). It loads them strictly and says which image each one must give. It never parses a
// firmware image; that is pkg/yow/patch.
package recipe

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The formats of the two kinds of recipe.
const (
	FormatYOW    = "YOW-recipe-v1"
	FormatCustom = "DexaFix-recipe-v1"
)

// The release status of an output: YOW's "released" unless its recipe says otherwise (for example
// "candidate"), and "custom" for one of our own recipes.
const (
	StatusReleased = "released"
	StatusCustom   = "custom"
)

// Recipe is one of YOW's recipes, with the fields of its JSON file.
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

// Custom is one of DexaFix's own recipes: same-length writes into the application, on top of the
// stock image or of YOW's release.
type Custom struct {
	Format       string  `json:"format"`
	ID           string  `json:"id"`
	Label        string  `json:"label"`
	Description  string  `json:"description"`
	Model        string  `json:"model"`
	Base         string  `json:"base"` // BaseStock or BaseYOW
	Writes       []Write `json:"writes"`
	OutputSize   int     `json:"outputSize"`
	OutputSHA256 string  `json:"outputSha256"`
}

// What an own recipe writes on.
const (
	BaseStock = "stock"
	BaseYOW   = "yow"
)

var (
	shaRE = regexp.MustCompile(`^[0-9a-f]{64}$`)
	idRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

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

// Parse reads one of YOW's recipes. Unknown fields are refused, so that a new field of YOW's is
// noticed. The offsets are checked against the image when the recipe is applied.
func Parse(data []byte) (Recipe, error) {
	var r Recipe
	if err := decode(data, &r); err != nil {
		return Recipe{}, err
	}
	p, ok := yowprofile.Lookup(r.Model)
	switch {
	case r.Format != FormatYOW:
		return Recipe{}, errors.New("Invalid recipe: unknown format")
	case !ok || p.YOWKey != r.Model:
		return Recipe{}, errors.New("Invalid recipe: unknown model")
	case r.Version == 0 || r.SourceSize <= 0 || r.OutputSize <= 0 || r.MaxSize <= 0 || r.ExpansionAt < 4:
		return Recipe{}, errors.New("Invalid recipe: version, sizes or expansion missing")
	case !shaRE.MatchString(r.SourceSHA256) || !shaRE.MatchString(r.OutputSHA256):
		return Recipe{}, errors.New("Invalid recipe: image hash missing")
	case len(r.Resources) == 0 || len(r.Writes) == 0:
		return Recipe{}, errors.New("Invalid recipe: resources or writes missing")
	}
	return r, nil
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
	case !idRE.MatchString(c.ID) || c.Label == "":
		return Custom{}, errors.New("Invalid recipe: id or label")
	case !known:
		return Custom{}, errors.New("Invalid recipe: unknown model")
	case c.Base != BaseStock && c.Base != BaseYOW:
		return Custom{}, errors.New("Invalid recipe: base must be stock or yow")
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
