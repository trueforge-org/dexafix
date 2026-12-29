package devicemodel_test

import (
	"slices"
	"testing"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// A server can only keep the stock image of a recipe if it knows where it is and what it must be.
func TestEveryRecipesStockImageIsKnown(t *testing.T) {
	set, err := recipe.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range set.All() {
		if !slices.ContainsFunc(devicemodel.KnownFirmware(), func(f devicemodel.FirmwareImage) bool {
			return f.Device == e.Model && f.Version == int(e.StockVersion) && f.Size == e.SourceSize && f.SHA256 == e.SourceSHA256 && f.URL == e.URL
		}) {
			t.Errorf("%s %s: stock %d is not a known firmware", e.Model, e.Ref, e.StockVersion)
		}
	}
}
