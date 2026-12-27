package builtin

import (
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalecapture "github.com/trueforge-org/dexafix/pkg/withings/capture"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgefirmware "github.com/trueforge-org/dexafix/pkg/yow/bridge/firmware"
	"github.com/trueforge-org/dexafix/pkg/yow/patchworker"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

func init() {
	EnableYOWCapture()
	EnableYOWFirmware()
	EnableYOWPatch()
}

// EnableYOWCapture adds the yow-capture provider to the built-in list.
func EnableYOWCapture() {
	providers[scaleapi.ProviderCapture] = func(o Options) map[string]runner.Handler {
		return scalecapture.New(o.HTTPClient).Handlers()
	}
}

// EnableYOWFirmware adds the yow-firmware provider to the built-in list.
func EnableYOWFirmware() {
	providers[bridgeapi.ProviderFirmware] = func(o Options) map[string]runner.Handler {
		return bridgefirmware.New(o.HTTPClient).Handlers()
	}
}

// EnableYOWPatch adds the yow-patch provider to the built-in list. It gets no HTTP client: it talks
// to nobody.
func EnableYOWPatch() {
	providers[bridgeapi.ProviderPatch] = func(Options) map[string]runner.Handler {
		return patchworker.New(must.Value(recipe.Embedded())).Handlers() // a test holds the recipes
	}
}
