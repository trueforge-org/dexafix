package devicemodel_test

import (
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// The table of devicemodel (which imports the standard library only) must agree with the one the body
// service uses. This test file may import pkg/models; the package may not.
func TestMeasureTypesAgreeWithPkgModels(t *testing.T) {
	for _, mt := range devicemodel.MeasureTypes() {
		ours, ok := models.MeasureTypeByCode(mt.Code)
		if !ok {
			t.Errorf("type %d (%s) is not in pkg/models", mt.Code, mt.Key)
			continue
		}
		if ours.Key != mt.Key {
			t.Errorf("type %d: devicemodel says %q, pkg/models %q", mt.Code, mt.Key, ours.Key)
		}
		if ours.Segmental {
			t.Errorf("type %d is segmental in pkg/models", mt.Code)
		}
	}
}

func TestEveryMeasureKeyHasARangeInPkgModels(t *testing.T) {
	for _, mt := range devicemodel.MeasureTypes() {
		if _, _, ok := models.MeasureRange(mt.Key); !ok {
			t.Errorf("no range for %s", mt.Key)
		}
	}
}
