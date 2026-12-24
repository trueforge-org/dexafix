// Package patchworker is the yow-patch worker: it builds patched firmware images from stock images
// with the recipes in its own binary, and checks stored images. It is the only process of the server
// that parses a firmware image (pkg/yow/patch). It talks to nobody but the backend and has no
// database; everything it works on is in the lease of one job.
package patchworker

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// Worker runs the yow.patch jobs.
type Worker struct{ recipes recipe.Set }

// New returns a worker that builds and checks with a set of recipes; the built-in provider gives it
// recipe.Embedded.
func New(recipes recipe.Set) *Worker { return &Worker{recipes} }

// Handlers returns the handler of the kind, for runner.Runner.Handle.
func (w *Worker) Handlers() map[string]runner.Handler {
	return map[string]runner.Handler{
		bridgeapi.KindPatch: func(ctx context.Context, job *runner.Job) (any, error) {
			var p bridgeapi.PatchPayload
			if err := json.Unmarshal(job.Payload, &p); err != nil {
				return nil, runner.Permanent(errors.New("unreadable job"))
			}
			res, err := w.run(p)
			if ctx.Err() != nil {
				return nil, ctx.Err() // a cancelled job is not a failed one
			}
			if err != nil {
				return nil, runner.Permanent(err) // the same bytes give the same answer
			}
			return res, nil
		},
	}
}

// run does one job. Its errors are those of pkg/yow/patch and pkg/yow/recipe, which hold nothing of
// an image.
func (w *Worker) run(p bridgeapi.PatchPayload) (bridgeapi.PatchResult, error) {
	var none bridgeapi.PatchResult
	base, err := w.recipes.Recipe(p.Model)
	if err != nil {
		return none, err
	}
	checker := patch.NewChecker(base)
	switch p.Mode {
	case bridgeapi.PatchBuild:
		if p.Recipe == "" {
			image, err := checker.Apply(p.Stock)
			return bridgeapi.PatchResult{Image: image}, err
		}
		own, err := w.recipes.Own(p.Model, p.Recipe)
		if err != nil {
			return none, err
		}
		image, err := checker.ApplyCustom(p.Stock, own)
		return bridgeapi.PatchResult{Image: image}, err
	case bridgeapi.PatchInspect:
		r, err := checker.Inspect(p.Image)
		if err != nil {
			return none, err
		}
		return bridgeapi.PatchResult{Report: &bridgeapi.PatchReport{Model: r.Model, Version: r.Version, Size: r.Size, SHA256: r.SHA256,
			Bootloader: r.Bootloader, Classification: string(r.Class), ReleaseStatus: r.ReleaseStatus}}, nil
	}
	return none, errors.New("unknown kind of patch job")
}
