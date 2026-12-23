package builtin

import (
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalecapture "github.com/trueforge-org/dexafix/pkg/withings/capture"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgefirmware "github.com/trueforge-org/dexafix/pkg/yow/bridge/firmware"
)

func init() {
	EnableYOWCapture()
	EnableYOWFirmware()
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
