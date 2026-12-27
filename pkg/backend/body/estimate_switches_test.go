package bodybackend

import (
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// The switches are part of the cache key, so a change of one is not answered from the cache.
func TestEstimateSwitchesChangeTheCacheKey(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range []bodyapi.EstimateParams{{}, {WeightSmoothingOff: true}, {DexaCalibrationOff: true}, {WeightSmoothingOff: true, DexaCalibrationOff: true}} {
		seen[paramsHash(p)] = true
	}
	if len(seen) != 4 {
		t.Fatalf("%d different keys for 4 settings", len(seen))
	}
}
