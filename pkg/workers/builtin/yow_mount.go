package builtin

import (
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalecapture "github.com/trueforge-org/dexafix/pkg/withings/capture"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgefirmware "github.com/trueforge-org/dexafix/pkg/yow/bridge/firmware"
)

func init() { EnableYOWCapture() }

// EnableYOWCapture adds the yow-capture provider to the built-in list.
func EnableYOWCapture() {
	providers[scaleapi.ProviderCapture] = func(o Options) map[string]runner.Handler {
		return scalecapture.New(o.HTTPClient).Handlers()
	}
}

// EnableYOWFirmware adds the yow-firmware provider to the built-in list. Nothing calls it yet: the
// backend refuses a worker secret for a provider it has no descriptor of, so the call belongs in
// init, together with that descriptor.
func EnableYOWFirmware() {
	providers[bridgeapi.ProviderFirmware] = func(o Options) map[string]runner.Handler {
		return bridgefirmware.New(o.HTTPClient).Handlers()
	}
}
