package mainbackend

import (
	"slices"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// yowSleepPins are the pinned images of the sleep mats; tests pin images of their own. They are
// apart from the scale pins: nothing of the set-up flow of a scale reads them.
var yowSleepPins = yowprofile.SleepFirmwares

// sleepPin finds the pins of a sleep mat by our name.
func sleepPin(model string) (yowprofile.SleepFirmware, bool) {
	for _, f := range yowSleepPins() {
		if f.Model == model {
			return f, true
		}
	}
	return yowprofile.SleepFirmware{}, false
}

// sleepBuild reports whether a hash is of a pinned patched build of the mat a bridge sets up.
func sleepBuild(sha string) bool {
	pin, _ := sleepPin(bridgeproto.SleepModel)
	return slices.ContainsFunc(pin.Builds, func(b yowprofile.SleepBuild) bool { return b.SHA256 == sha })
}

// sleepPatcher names whose patch the sleep mat's builds are.
const sleepPatcher = "OpenThings"

// storedPin says what a downloaded image with this hash is, when it is a pinned one of a scale or
// of a sleep mat.
func storedPin(sha string) (model string, image yowprofile.Image, kind string, ok bool) {
	if pin, image, kind, ok := firmwarePinned(sha); ok {
		return pin.Model, image, kind, true
	}
	for _, f := range yowSleepPins() {
		if f.Stock.SHA256 == sha {
			return f.Model, f.Stock, "stock", true
		}
		for _, b := range f.Builds {
			if b.SHA256 == sha {
				return f.Model, b.Image, "patched", true
			}
		}
	}
	return "", yowprofile.Image{}, "", false
}

// stockOf is the pinned stock image of a scale or a sleep mat, for the administrator's downloads.
func stockOf(model string) (name string, stock yowprofile.Image, ok bool) {
	if pin, ok := firmwarePin(model); ok {
		return pin.Model, pin.Stock, true
	}
	if pin, ok := sleepPin(model); ok {
		return pin.Model, pin.Stock, true
	}
	return "", yowprofile.Image{}, false
}

// sleepModels lists the sleep mats: their stock image, the target build and the fallbacks.
func sleepModels(set recipe.Set, stored map[string]bool) []apiclient.YOWFirmwareSleep {
	out := []apiclient.YOWFirmwareSleep{}
	for _, f := range yowSleepPins() {
		p, _ := yowprofile.SleepLookup(f.Model) // a test holds the pins to the profiles
		m := apiclient.YOWFirmwareSleep{Model: p.Name, Label: p.Label, Patcher: sleepPatcher,
			StockVersion: f.Stock.Version, StockStored: stored[f.Stock.SHA256], Builds: []apiclient.YOWFirmwareBuild{}}
		for _, b := range f.Builds {
			e, _ := set.ByOutput(b.SHA256)
			m.Builds = append(m.Builds, apiclient.YOWFirmwareBuild{Version: b.Version, Recipe: e.Ref, Target: b.Target,
				Stored: stored[b.SHA256], ReleaseStatus: e.ReleaseStatus})
		}
		out = append(out, m)
	}
	return out
}
