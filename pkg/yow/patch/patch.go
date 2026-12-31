// Package patch checks and patches the firmware images of the scales: a Go translation of YOW's
// bridge/src/yow_bridge/firmware/__init__.py (inspect and apply), plus DexaFix's recipes, the
// choice among several recipes of a model and checksum repair. Images are untrusted: every offset is checked before it is used.
//
// It is for the patch worker and tools/yowfirmware only; the backend never parses an image.
package patch

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"maps"
	"slices"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// Class says what an image that passed inspection is.
type Class string

// The classes of an image.
const (
	KnownRelease Class = "known_release"
	KnownStock   Class = "known_stock"
	Custom       Class = "custom"
)

// Report is what Inspect found.
type Report struct {
	Model         string `json:"model"` // our name
	Version       uint32 `json:"version"`
	Size          int    `json:"size"`
	SHA256        string `json:"sha256"`
	Bootloader    uint32 `json:"bootloader"`
	Class         Class  `json:"classification"`
	ReleaseStatus string `json:"releaseStatus,omitempty"` // of a known release only
}

// StockProfile is an older stock image that is accepted for inspection, never as a source to patch.
type StockProfile struct {
	Version              uint32
	RuntimeVersionOffset int
	Resources            map[int]recipe.Resource // by position among the non-application sections
}

// Checker inspects and patches against one complete recipe. NewChecker fills in what YOW knows besides
// the recipe.
type Checker struct {
	Recipe  recipe.Recipe
	Blocked map[string]bool         // images never to be accepted, by SHA-256
	Stock   map[string]StockProfile // older stock images, by SHA-256
}

// yow:mirror bridge/src/yow_bridge/firmware/__init__.py#BLOCKED
var blocked = map[string]bool{
	"cb8ba4abb04deebceea69c8ca313b6166e9710eb95cd811862500c80a55c1854": true,
	"c51bb2422752733acf97deac63e05d4d24fd0737f83932f82e8e390775b6ea46": true,
	"093ef0371d5cd45c722c11a5f9b9f0104a5e1d588cdf6e93d46316e40d3effb6": true,
	"fa82f463cdf925f83bc3a85edbe834814395dd6eaf7d422287fd0f37868ce6f1": true,
	"076179dd6f6fbaa6c400d1bafc5c725b404a21e68af40b63d9ac661ea3513a7f": true,
}

// yow:mirror bridge/src/yow_bridge/firmware/__init__.py#STOCK_PROFILES
var stockProfiles = map[string]map[string]StockProfile{
	"WBS06": {
		"670c1baf639130873ca74e5ce352541d8f7804e8faaedb7ab4e5f1dbb86b7c27": {
			Version:              551,
			RuntimeVersionOffset: 0x84 + 440796 - 4,
			Resources: map[int]recipe.Resource{
				// Older BCM4343A1 Bluetooth payload; Wi-Fi and bootloader match v1181.
				1: {Size: 17405, Version: 0, SHA256: "62eeee983b310807f30cada80192891e0e17b98b2cd5ae2f4e26d47fd2348a64"},
			},
		},
	},
}

// NewChecker is the checker of a recipe.
func NewChecker(r recipe.Recipe) Checker {
	return Checker{Recipe: r, Blocked: maps.Clone(blocked), Stock: maps.Clone(stockProfiles[r.Model])}
}

// Inspect checks an image of a model (our name or YOW's key) against the embedded recipes.
func Inspect(image []byte, model string) (Report, error) {
	set, _ := recipe.Embedded() // a test holds them; an empty set refuses every model
	return InspectSet(set, image, model)
}

// InspectSet checks an image of a model against all of its recipes in a set. The output of any recipe
// is a known release. The stock image of a recipe is checked against that one; anything else is what
// the first complete recipe that accepts it says, the default first, or the default's refusal.
func InspectSet(set recipe.Set, image []byte, model string) (Report, error) {
	m, err := modelOf(model)
	if err != nil {
		return Report{}, err
	}
	if m.name == "WBS08" && len(set.List("WBS08")) == 0 { // stock-only when no recipe is loaded
		return inspectWBS08Stock(image)
	}
	var complete []recipe.Recipe
	for _, e := range set.List(m.name) {
		switch {
		case e.Recipe.Derived():
		case e.Default:
			complete = slices.Insert(complete, 0, e.Recipe)
		default:
			complete = append(complete, e.Recipe)
		}
	}
	if len(complete) == 0 {
		return Report{}, recipe.ErrUnknown
	}
	h := digest(image)
	if e, ok := set.ByOutput(h); ok && e.Model == m.name {
		checker := e.Recipe
		if e.Base != nil { // a derived recipe is checked against its base
			checker = *e.Base
		}
		report, err := NewChecker(checker).Inspect(image)
		if err == nil {
			report.Class, report.ReleaseStatus = KnownRelease, e.ReleaseStatus
		}
		return report, err
	}
	if i := slices.IndexFunc(complete, func(r recipe.Recipe) bool { return r.SourceSHA256 == h }); i >= 0 {
		return NewChecker(complete[i]).Inspect(image)
	}
	var first error
	for i, r := range complete {
		report, err := NewChecker(r).Inspect(image)
		if err == nil {
			return report, nil
		}
		if i == 0 {
			first = err
		}
	}
	return Report{}, first
}

// Build builds the image of any recipe from its stock image.
func Build(stock []byte, e recipe.Entry) ([]byte, error) {
	if !e.Recipe.Derived() {
		return Apply(stock, e.Recipe)
	}
	return ApplyDerived(stock, *e.Base, e.Recipe)
}

// Apply builds a complete recipe's image from the stock image it names.
func Apply(stock []byte, r recipe.Recipe) ([]byte, error) { return NewChecker(r).Apply(stock) }

// ApplyDerived builds the image of a derived recipe from the stock image; base is the complete
// recipe it is built with.
func ApplyDerived(stock []byte, base recipe.Recipe, derived recipe.Recipe) ([]byte, error) {
	return NewChecker(base).ApplyDerived(stock, derived)
}

// Seal fills in the hashes and the size of a derived recipe; see Checker.Seal.
func Seal(stock []byte, base recipe.Recipe, derived recipe.Recipe) (recipe.Recipe, error) {
	return NewChecker(base).Seal(stock, derived)
}

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func u32(b []byte, at int) uint32 { return binary.LittleEndian.Uint32(b[at:]) }

func u16(b []byte, at int) uint16 { return binary.LittleEndian.Uint16(b[at:]) }

func put32(b []byte, at int, v uint32) { binary.LittleEndian.PutUint32(b[at:], v) }

func crc(b []byte) uint32 { return crc32.ChecksumIEEE(b) }

var errUnsupported = errors.New("Unsupported scale model")

// modelInfo is a model's display name and the key of its container layout.
type modelInfo struct{ name, key string }

func modelOf(model string) (modelInfo, error) {
	if p, ok := yowprofile.Lookup(model); ok {
		return modelInfo{p.Name, p.YOWKey}, nil
	}
	if p, ok := yowprofile.SleepLookup(model); ok {
		return modelInfo{p.Name, p.Name}, nil
	}
	return modelInfo{}, errUnsupported
}
