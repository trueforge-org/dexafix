package builtin

import (
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalecapture "github.com/trueforge-org/dexafix/pkg/withings/capture"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
)

func init() { EnableYOWCapture() }

// EnableYOWCapture adds the yow-capture provider to the built-in list.
func EnableYOWCapture() {
	providers[scaleapi.ProviderCapture] = func(o Options) map[string]runner.Handler {
		return scalecapture.New(o.HTTPClient).Handlers()
	}
}
