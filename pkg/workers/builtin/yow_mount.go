package builtin

import (
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	scaleapi "github.com/trueforge-org/dexafix/pkg/yow/scale/api"
	scalecapture "github.com/trueforge-org/dexafix/pkg/yow/scale/capture"
)

func init() { EnableYOWCapture() }

// EnableYOWCapture adds the yow-capture provider to the built-in list.
func EnableYOWCapture() {
	providers[scaleapi.ProviderCapture] = func(o Options) map[string]runner.Handler {
		return scalecapture.New(o.HTTPClient).Handlers()
	}
}
