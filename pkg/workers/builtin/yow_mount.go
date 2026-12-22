package builtin

import (
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	scaleapi "github.com/trueforge-org/dexafix/pkg/yow/scale/api"
	scalecapture "github.com/trueforge-org/dexafix/pkg/yow/scale/capture"
)

// EnableYOWCapture adds the yow-capture provider to the built-in list. It is not added by itself:
// the single-process mode gives every listed provider a worker secret, which the backend refuses for
// a provider it has no descriptor for. Turn this into an init function in the change that adds that
// descriptor.
func EnableYOWCapture() {
	providers[scaleapi.ProviderCapture] = func(o Options) map[string]runner.Handler {
		return scalecapture.New(o.HTTPClient).Handlers()
	}
}
