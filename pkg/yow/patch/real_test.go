package patch_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// TestTheRealStockImagesGiveThePinnedReleases runs when DEXAFIX_TEST_FIRMWARE_DIR holds the stock
// images as <sha256>.bin. They are Withings' and are never committed.
func TestTheRealStockImagesGiveThePinnedReleases(t *testing.T) {
	dir := os.Getenv("DEXAFIX_TEST_FIRMWARE_DIR")
	if dir == "" {
		t.Skip("DEXAFIX_TEST_FIRMWARE_DIR is not set")
	}
	set, err := recipe.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range set.All() {
		t.Run(e.Model+" "+e.Ref, func(t *testing.T) {
			stock, err := os.ReadFile(filepath.Join(dir, e.SourceSHA256+".bin"))
			if err != nil {
				t.Fatal(err)
			}
			patched, err := patch.Build(stock, e)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				image []byte
				class patch.Class
			}{{stock, patch.KnownStock}, {patched, patch.KnownRelease}} {
				report, err := patch.Inspect(tc.image, e.Model)
				if err != nil || report.Class != tc.class {
					t.Fatal(report, err)
				}
				checkRepair(t, e.Model, tc.image)
			}
		})
	}
}

// checkRepair holds that Repair leaves a sound image alone, puts zeroed checksums back and makes a
// changed application a sound custom image.
func checkRepair(t *testing.T, model string, image []byte) {
	t.Helper()
	same, err := patch.Repair(image, model)
	if err != nil || !bytes.Equal(same, image) {
		t.Fatalf("Repair of a sound image changed it: %v", err)
	}
	app, sums := 0x84, []int{0x3C, 0x14, 0x28, 0x80, len(image) - 4}
	switch model {
	case "WBS13":
		app, sums = 0x58, []int{16, 84}
	case "WBS05S":
		app, sums = 0x68, []int{0x10, 0x64}
	}
	zeroed := slices.Clone(image)
	for _, at := range sums {
		clear(zeroed[at : at+4])
	}
	if back, err := patch.Repair(zeroed, model); err != nil || !bytes.Equal(back, image) {
		t.Fatalf("zeroed checksums were not put back: %v", err)
	}
	changed := slices.Clone(image)
	changed[app+0x1000] ^= 1
	if changed, err = patch.Repair(changed, model); err != nil {
		t.Fatal(err)
	}
	if report, err := patch.Inspect(changed, model); err != nil || report.Class != patch.Custom {
		t.Fatal(report, err)
	}
}
