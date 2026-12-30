// Package recipe reads the firmware recipes of the tree pkg/recipes: YOW's, OpenThings' and
// DexaFix's. It loads them strictly and says which image each one must give. A recipe is complete
// when it builds from the stock image and derived when it is written as changes on stock or on
// another recipe. It never parses a firmware image; that is pkg/yow/patch.
package recipe

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The formats. YOW's and OpenThings' recipes are copied unchanged. DexaFix writes its complete
// and derived recipes in one format, FormatRecipeV2. The two older DexaFix formats are still read.
const (
	FormatYOW      = "YOW-recipe-v1"
	FormatRecipeV2 = "DexaFix-recipe-v2"
	FormatRecipeV1 = "DexaFix-recipe-v1" // derived recipe, before v2
	FormatImageV1  = "DexaFix-image-v1"  // complete recipe, before v2
)

// The release status of an output: a complete recipe's "released" unless it says otherwise (for
// example "candidate"), and "custom" for a derived recipe.
const (
	StatusReleased = "released"
	StatusCustom   = "custom"
)

// Provenance says who wrote a recipe. It is not a field of the file: the format and the model tell.
type Provenance string

// The authors of the recipes DexaFix reads.
const (
	ProvenanceYOW        Provenance = "yow"
	ProvenanceOpenThings Provenance = "openthings"
	ProvenanceDexaFix    Provenance = "dexafix"
)

// Recipe is a firmware recipe, with the fields of its JSON file. A complete recipe gives the whole
// transformation from the stock image. A derived recipe has Base set (BaseStock or the id of
// another recipe of the folder) and writes changes into the application of that base. YOW's files
// have no id, label, description or base: Parse derives the first two from the version.
type Recipe struct {
	Format               string     `json:"format"`
	ID                   string     `json:"id,omitempty"`
	Label                string     `json:"label,omitempty"`
	Description          string     `json:"description,omitempty"`
	Model                string     `json:"model"` // YOW's key (WBS03, not WS30)
	Base                 string     `json:"base,omitempty"`
	Version              uint32     `json:"version,omitempty"`
	StockVersion         uint32     `json:"stockVersion,omitempty"`
	RuntimeVersion       *uint32    `json:"runtimeVersion,omitempty"`
	Bootloader           uint32     `json:"bootloader,omitempty"`
	Container            string     `json:"container,omitempty"`
	SourceSize           int        `json:"sourceSize,omitempty"`
	OutputSize           int        `json:"outputSize,omitempty"`
	SourceSHA256         string     `json:"sourceSha256,omitempty"`
	OutputSHA256         string     `json:"outputSha256,omitempty"`
	URL                  string     `json:"url,omitempty"`
	OwnerProtocol        int        `json:"ownerProtocol,omitempty"`
	HostLimit            int        `json:"hostLimit,omitempty"`
	MaxSize              int        `json:"maxSize,omitempty"`
	FlashLimit           uint32     `json:"flashLimit,omitempty"` // 0: the default of 512 KiB
	StackPointer         uint32     `json:"stackPointer,omitempty"`
	RuntimeVersionOffset int        `json:"runtimeVersionOffset,omitempty"`
	ApplicationMaxSize   int        `json:"applicationMaxSize,omitempty"`
	ExpansionAt          int        `json:"expansionAt,omitempty"`
	ExpansionSize        int        `json:"expansionSize,omitempty"`
	SourceCopies         []Copy     `json:"sourceCopies,omitempty"`
	Resources            []Resource `json:"resources,omitempty"`
	Writes               []Write    `json:"writes,omitempty"`
	ReleaseSource        string     `json:"releaseSource,omitempty"`
	Transport            string     `json:"transport,omitempty"`
	ReleaseStatus        string     `json:"releaseStatus,omitempty"`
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

// BaseStock is the base of a derived recipe that writes on the stock image, and the base name of a
// complete recipe.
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

// completeKeys are the fields only a complete recipe has. A derived recipe must not carry them.
var completeKeys = []string{"version", "stockVersion", "runtimeVersion", "bootloader", "container", "sourceSize",
	"sourceSha256", "url", "ownerProtocol", "hostLimit", "maxSize", "flashLimit", "stackPointer",
	"runtimeVersionOffset", "applicationMaxSize", "expansionAt", "expansionSize", "sourceCopies", "resources",
	"releaseSource", "transport", "releaseStatus"}

func hasKey(keys map[string]json.RawMessage, key string) bool {
	for k := range keys {
		if strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}

func completeKeyPresent(keys map[string]json.RawMessage) (string, bool) {
	for _, k := range completeKeys {
		if hasKey(keys, k) {
			return k, true
		}
	}
	return "", false
}

// Parse reads a sealed recipe: one of YOW's, one of OpenThings' for a sleep mat (the same format)
// or one of DexaFix's, complete or derived. Unknown fields are refused, so that a new field of
// YOW's is noticed. The offsets are checked against the image when the recipe is applied.
func Parse(data []byte) (Recipe, error) { return parse(data, false) }

// ParseDraft reads a DexaFix derived recipe that may not be sealed yet: the before-hashes, the
// output size and the output hash may be left out. Everything else is checked.
func ParseDraft(data []byte) (Recipe, error) { return parse(data, true) }

func parse(data []byte, draft bool) (Recipe, error) {
	var r Recipe
	if err := decode(data, &r); err != nil {
		return Recipe{}, err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return Recipe{}, fmt.Errorf("Invalid recipe: %w", err)
	}
	switch r.Format {
	case FormatYOW:
		if draft {
			return Recipe{}, errors.New("Invalid recipe: a draft must be a derived recipe")
		}
		if hasKey(keys, "id") || hasKey(keys, "label") || hasKey(keys, "description") || hasKey(keys, "base") {
			return Recipe{}, errors.New("Invalid recipe: YOW's format has no id, label, description or base")
		}
		version := strconv.FormatUint(uint64(r.Version), 10)
		r.ID, r.Label = "yow"+version, "YOW release "+version
		if _, ok := yowprofile.SleepLookup(r.Model); ok {
			r.ID, r.Label = "ot"+version, "OpenThings build "+version
		}
		return validateComplete(r)
	case FormatImageV1:
		if draft {
			return Recipe{}, errors.New("Invalid recipe: a draft must be a derived recipe")
		}
		if hasKey(keys, "base") {
			return Recipe{}, errors.New("Invalid recipe: a complete recipe has no base")
		}
		if !ownID(r.ID) || r.Label == "" || r.Description == "" {
			return Recipe{}, errors.New("Invalid recipe: id, label or description")
		}
		return validateComplete(r)
	case FormatRecipeV1, FormatRecipeV2:
		derived := r.Format == FormatRecipeV1 || hasKey(keys, "base")
		if !derived {
			if draft {
				return Recipe{}, errors.New("Invalid recipe: a draft must be a derived recipe")
			}
			if !ownID(r.ID) || r.Label == "" || r.Description == "" {
				return Recipe{}, errors.New("Invalid recipe: id, label or description")
			}
			return validateComplete(r)
		}
		if k, ok := completeKeyPresent(keys); ok {
			return Recipe{}, fmt.Errorf("Invalid recipe: a derived recipe has no %s", k)
		}
		if err := validateDerived(r); err != nil {
			return Recipe{}, err
		}
		if !draft && !sealedDerived(r) {
			return Recipe{}, errors.New("Invalid recipe: not sealed")
		}
		return r, nil
	default:
		return Recipe{}, errors.New("Invalid recipe: unknown format")
	}
}

func validateComplete(r Recipe) (Recipe, error) {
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

func validateDerived(r Recipe) error {
	_, known := yowprofile.Lookup(r.Model)
	switch {
	case !ownID(r.ID) || r.Label == "":
		return errors.New("Invalid recipe: id or label")
	case !known:
		return errors.New("Invalid recipe: unknown model")
	case r.Base != BaseStock && !idRE.MatchString(r.Base):
		return errors.New("Invalid recipe: base must be stock or the id of a recipe")
	case len(r.Writes) == 0:
		return errors.New("Invalid recipe: no writes")
	case r.OutputSize < 0 || (r.OutputSHA256 != "" && !shaRE.MatchString(r.OutputSHA256)):
		return errors.New("Invalid recipe: output size or hash")
	}
	end := 0
	for _, w := range r.Writes {
		// length is compared with the decoded bytes first, so offset+length cannot overflow
		// past what the next write is checked against.
		if len(w.Hex)%2 != 0 || w.Length != len(w.Hex)/2 || w.Length == 0 || w.Offset < end || w.Offset > 1<<30 {
			return errors.New("Invalid recipe: writes must be in order, apart and as long as their bytes")
		}
		if w.BeforeSHA256 != "" && !shaRE.MatchString(w.BeforeSHA256) {
			return errors.New("Invalid recipe: before-hash")
		}
		end = w.Offset + w.Length
	}
	return nil
}

func sealedDerived(r Recipe) bool {
	sealed := r.OutputSize > 0 && r.OutputSHA256 != ""
	for _, w := range r.Writes {
		sealed = sealed && w.BeforeSHA256 != ""
	}
	return sealed
}

// Derived reports whether this is a derived recipe: one written as changes on stock or on another
// recipe, rather than as a complete transformation from the stock image.
func (r Recipe) Derived() bool { return r.Base != "" }

// BaseName is what the recipe builds on: BaseStock for a complete recipe, otherwise its base.
func (r Recipe) BaseName() string {
	if r.Base == "" {
		return BaseStock
	}
	return r.Base
}

// Provenance says who wrote the recipe.
func (r Recipe) Provenance() Provenance {
	if r.Format != FormatYOW {
		return ProvenanceDexaFix
	}
	if _, ok := yowprofile.SleepLookup(r.Model); ok {
		return ProvenanceOpenThings
	}
	return ProvenanceYOW
}

// Status is the release status of the recipe's output.
func (r Recipe) Status() string {
	if r.Derived() {
		return StatusCustom
	}
	if r.ReleaseStatus == "" {
		return StatusReleased
	}
	return r.ReleaseStatus
}
