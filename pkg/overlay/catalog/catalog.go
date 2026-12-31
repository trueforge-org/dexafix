// Package catalog loads the overlay plans that ship with DexaFix. Plans belong to the code and are
// loaded strictly from an embedded catalog; there is no plan upload. A catalog may be empty: real
// model plans are added only when their offsets have been verified.
package catalog

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/overlay"
)

//go:embed plans
var files embed.FS

// planID is the shape of a plan identifier, so it can appear in an Admin page address and a form.
var planID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Catalog is a read-only set of plans, sorted by plan id.
type Catalog struct {
	plans []overlay.Plan
}

// Embedded loads the plans in the embedded catalog.
func Embedded() (Catalog, error) {
	sub, err := fs.Sub(files, "plans")
	if err != nil {
		return Catalog{}, err
	}
	return Load(sub)
}

// Load reads every *.json plan below root strictly. A malformed plan, an unsafe or duplicate id, or
// an output hash that is not 64 lowercase hex digits is an error. Other files are ignored.
func Load(fsys fs.FS) (Catalog, error) {
	var plans []overlay.Plan
	seen := map[string]bool{}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(name, ".json") {
			return nil
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		p, err := overlay.ParsePlan(data)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if !planID.MatchString(p.ID) {
			return fmt.Errorf("%s: invalid plan id %q", name, p.ID)
		}
		if !isSHA256(p.Recipe.OutputSHA256) {
			return fmt.Errorf("%s: invalid recipe output hash", name)
		}
		if seen[p.ID] {
			return fmt.Errorf("%s: duplicate plan id %q", name, p.ID)
		}
		seen[p.ID] = true
		plans = append(plans, p)
		return nil
	})
	if err != nil {
		return Catalog{}, err
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].ID < plans[j].ID })
	return Catalog{plans: plans}, nil
}

func isSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Plans returns the plans in a copy of the slice.
func (c Catalog) Plans() []overlay.Plan {
	return append([]overlay.Plan(nil), c.plans...)
}

// Get finds a plan by its id.
func (c Catalog) Get(id string) (overlay.Plan, bool) {
	for _, p := range c.plans {
		if p.ID == id {
			return p, true
		}
	}
	return overlay.Plan{}, false
}

// Len is the number of plans.
func (c Catalog) Len() int { return len(c.plans) }

// ValidID reports whether id is a safe plan identifier.
func ValidID(id string) bool { return planID.MatchString(id) }
