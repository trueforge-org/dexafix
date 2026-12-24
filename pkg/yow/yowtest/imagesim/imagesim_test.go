package imagesim_test

import (
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

func TestEveryFamilyHasAStockImageAReleaseAndARecipe(t *testing.T) {
	for _, m := range []string{"WS30", "WBS05S", "WBS13"} {
		im := imagesim.New(m)
		if len(im.Release) <= len(im.Stock) || imagesim.Hash(im.Stock) != im.Recipe.SourceSHA256 ||
			imagesim.Hash(im.Release) != im.Recipe.OutputSHA256 || len(im.Recipe.Writes) == 0 || len(im.Recipe.Resources) != 3 {
			t.Errorf("%s: %+v", m, im.Recipe)
		}
	}
}
