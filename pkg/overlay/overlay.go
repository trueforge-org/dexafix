// Package overlay combines an immutable recipe output with overlays. A plan describes a replaceable
// site in one exact recipe output, content supplies the replacement, and the two together form an
// overlay. A plan without content changes nothing. Plans and adapters come with the code; content is
// untrusted data and is always validated by the adapter.
package overlay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// FormatPlan is the format of an overlay plan file.
const FormatPlan = "DexaFix-overlay-plan-v1"

// Plan describes one replaceable site in one exact recipe output. Config is interpreted only by
// the named adapter.
type Plan struct {
	Format  string          `json:"format"`
	ID      string          `json:"id"`
	Version int             `json:"version"`
	Adapter string          `json:"adapter"`
	Recipe  RecipeRef       `json:"recipe"`
	Config  json.RawMessage `json:"config"`
}

// RecipeRef identifies the recipe output a plan belongs to. The output hash is required: a plan
// never applies merely because the image has the same model.
type RecipeRef struct {
	Model        string `json:"model"`
	StockVersion uint32 `json:"stockVersion"`
	ID           string `json:"id"`
	OutputSHA256 string `json:"outputSha256"`
}

// Content is immutable public data offered to an adapter.
type Content struct {
	MediaType string
	Data      []byte
}

// Digest returns the SHA-256 of the content bytes.
func (c Content) Digest() string {
	h := sha256.Sum256(c.Data)
	return hex.EncodeToString(h[:])
}

// Overlay is one plan with the content selected for it.
type Overlay struct {
	Plan    Plan
	Content Content
}

// Span is a half-open byte range in an image.
type Span struct {
	Start int
	End   int
}

func (s Span) valid() bool { return s.Start >= 0 && s.Start < s.End }

func overlaps(a, b Span) bool { return a.Start < b.End && b.Start < a.End }

// Change is the effect of one overlay, expressed as byte ranges that the engine owns. Apply may
// only change those ranges. Verification happens after every selected change has been applied.
type Change interface {
	Spans() []Span
	Apply(image []byte) error
	Verify(image []byte) error
}

// Adapter interprets the config of plans of one kind.
type Adapter interface {
	// Check accepts or refuses content without needing a firmware image. It also checks the plan's
	// config, so an administrator can see incompatibility before a build.
	Check(plan Plan, content Content) error
	// Resolve turns a checked plan and content into a change against the unchanged recipe output.
	Resolve(plan Plan, content Content, image []byte) (Change, error)
}

// Applied names what went into a result.
type Applied struct {
	PlanID      string `json:"planId"`
	PlanVersion int    `json:"planVersion"`
	Adapter     string `json:"adapter"`
	Content     string `json:"contentSha256"`
}

// Result is a new image and the provenance that produced it.
type Result struct {
	Image    []byte
	SHA256   string
	Recipe   RecipeRef
	Overlays []Applied
	Spans    []Span
}

// ParsePlan reads one plan and refuses unknown fields or data after it.
func ParsePlan(data []byte) (Plan, error) {
	var p Plan
	d := json.NewDecoder(bytesReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return Plan{}, fmt.Errorf("invalid overlay plan: %w", err)
	}
	if _, err := d.Token(); err != io.EOF {
		return Plan{}, errors.New("invalid overlay plan: data after the JSON object")
	}
	switch {
	case p.Format != FormatPlan:
		return Plan{}, errors.New("invalid overlay plan: unknown format")
	case p.ID == "" || p.Version < 1 || p.Adapter == "":
		return Plan{}, errors.New("invalid overlay plan: id, version or adapter missing")
	case p.Recipe.Model == "" || p.Recipe.ID == "" || len(p.Recipe.OutputSHA256) != 64:
		return Plan{}, errors.New("invalid overlay plan: recipe reference incomplete")
	case len(p.Config) == 0 || string(p.Config) == "null":
		return Plan{}, errors.New("invalid overlay plan: config missing")
	}
	return p, nil
}

// Resolve applies selected overlays to an exact recipe output. Overlays address the same unchanged
// output, so their byte ranges must not overlap. The input image is not changed, and no result is
// returned if applying or verifying any overlay fails.
func Resolve(image []byte, recipe RecipeRef, registry map[string]Adapter, selected []Overlay) (Result, error) {
	if len(image) == 0 {
		return Result{}, errors.New("overlay: empty image")
	}
	sum := digest(image)
	if len(recipe.OutputSHA256) != 64 || sum != recipe.OutputSHA256 {
		return Result{}, errors.New("overlay: image is not the recipe output")
	}
	type resolved struct {
		change Change
		at     Applied
	}
	changes := make([]resolved, 0, len(selected))
	var owned []Span
	for _, o := range selected {
		if o.Plan.Recipe != recipe {
			return Result{}, fmt.Errorf("overlay %q belongs to another recipe", o.Plan.ID)
		}
		adapter, ok := registry[o.Plan.Adapter]
		if !ok {
			return Result{}, fmt.Errorf("overlay %q has unknown adapter %q", o.Plan.ID, o.Plan.Adapter)
		}
		if err := adapter.Check(o.Plan, o.Content); err != nil {
			return Result{}, fmt.Errorf("overlay %q: %w", o.Plan.ID, err)
		}
		change, err := adapter.Resolve(o.Plan, o.Content, image)
		if err != nil {
			return Result{}, fmt.Errorf("overlay %q: %w", o.Plan.ID, err)
		}
		spans := change.Spans()
		if len(spans) == 0 {
			return Result{}, fmt.Errorf("overlay %q owns no bytes", o.Plan.ID)
		}
		for _, s := range spans {
			if !s.valid() || s.End > len(image) {
				return Result{}, fmt.Errorf("overlay %q changes bytes outside the image", o.Plan.ID)
			}
			for _, previous := range owned {
				if overlaps(s, previous) {
					return Result{}, fmt.Errorf("overlay %q overlaps another overlay", o.Plan.ID)
				}
			}
			owned = append(owned, s)
		}
		changes = append(changes, resolved{change: change, at: Applied{
			PlanID: o.Plan.ID, PlanVersion: o.Plan.Version, Adapter: o.Plan.Adapter, Content: o.Content.Digest(),
		}})
	}
	out := append([]byte(nil), image...)
	for _, c := range changes {
		if err := c.change.Apply(out); err != nil {
			return Result{}, err
		}
	}
	for i, c := range changes {
		if err := c.change.Verify(out); err != nil {
			return Result{}, fmt.Errorf("overlay %q: %w", selected[i].Plan.ID, err)
		}
	}
	r := Result{Image: out, SHA256: digest(out), Recipe: recipe, Spans: owned}
	for _, c := range changes {
		r.Overlays = append(r.Overlays, c.at)
	}
	return r, nil
}

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// bytesReader avoids importing bytes just for one reader.
type byteReader struct {
	b []byte
	i int
}

func bytesReader(b []byte) *byteReader { return &byteReader{b: b} }

func (r *byteReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}
