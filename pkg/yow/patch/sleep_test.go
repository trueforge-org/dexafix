package patch_test

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

var scaleModels = []string{"WS30", "WS50", "WBS04", "WBS05", "WBS05S", "WBS06", "WBS13"}

func TestTheSleepMatIsInspectedPatchedAndRepaired(t *testing.T) {
	im := imagesim.NewSleep(129)
	c := patch.NewChecker(im.Recipe)
	out, err := c.Apply(im.Stock)
	if err != nil || !bytes.Equal(out, im.Release) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		image   []byte
		class   patch.Class
		version uint32
	}{{im.Stock, patch.KnownStock, imagesim.StockVersion}, {out, patch.KnownRelease, 129}} {
		r, err := c.Inspect(tc.image)
		if err != nil || r.Model != "WSM02" || r.Class != tc.class || r.Version != tc.version || r.Bootloader != 6 {
			t.Fatalf("%+v %v", r, err)
		}
		if same, err := patch.Repair(tc.image, "WSM02"); err != nil || !bytes.Equal(same, tc.image) {
			t.Fatal(err)
		}
	}
}

// The mat's own limits and version checks: a recipe that differs from the profile is not used, and
// an image that breaks a limit is refused.
func TestTheSleepMatsLimitsAreChecked(t *testing.T) {
	for name, change := range map[string]func(*recipe.Recipe){
		"bootloader":    func(r *recipe.Recipe) { r.Bootloader++ },
		"stack pointer": func(r *recipe.Recipe) { r.StackPointer += 4 },
		"flash limit":   func(r *recipe.Recipe) { r.FlashLimit++ },
		"maximum size":  func(r *recipe.Recipe) { r.MaxSize++ },
		"expansion":     func(r *recipe.Recipe) { r.ExpansionSize = 4096 },
		"resources":     func(r *recipe.Recipe) { r.Resources = r.Resources[:2] },
	} {
		im := imagesim.NewSleep(129)
		change(&im.Recipe)
		_, err := patch.NewChecker(im.Recipe).Inspect(im.Stock)
		if err == nil || err.Error() != "Recipe differs from the sleep mat profile" {
			t.Errorf("%s: %v", name, err)
		}
	}
	im := imagesim.NewSleep(129)
	stack := slices.Clone(im.Stock)
	set(stack, 0x84, 0x20030000)
	_, err := patch.NewChecker(im.Recipe).Inspect(reseal("WSM02", stack))
	wantError(t, err, "identity")
	big := slices.Concat(im.Stock, make([]byte, 1024000))
	_, err = patch.NewChecker(im.Recipe).Inspect(big)
	wantError(t, err, "size outside")
	// Only the profile's expansion is allowed, also when the recipe's other numbers hold.
	im.Recipe.SourceCopies[0].Length = 1 << 20
	_, err = patch.NewChecker(im.Recipe).Apply(im.Stock)
	wantError(t, err, "Copy")
}

// No scale recipe accepts a mat image, and the mat's recipes accept no scale image.
func TestNoScaleAcceptsASleepMatImage(t *testing.T) {
	im := imagesim.NewSleep(129)
	for _, model := range scaleModels {
		scale := imagesim.New(model)
		for name, image := range map[string][]byte{"stock": im.Stock, "release": im.Release} {
			if _, err := patch.NewChecker(scale.Recipe).Inspect(image); err == nil {
				t.Errorf("%s accepts the mat's %s", model, name)
			}
			if _, err := patch.Inspect(image, model); err == nil {
				t.Errorf("YOW's %s accepts the mat's %s", model, name)
			}
		}
		if _, err := patch.NewChecker(im.Recipe).Inspect(scale.Release); err == nil {
			t.Errorf("the mat accepts the image of %s", model)
		}
		if _, err := patch.NewChecker(scale.Recipe).Apply(im.Stock); err == nil {
			t.Errorf("%s patches the mat's stock image", model)
		}
	}
	// The embedded recipes of the mat do not take a synthetic image.
	_, err := patch.Inspect(im.Stock, "WSM02")
	wantError(t, err, "baseline")
}

func TestEveryBuildOfTheSleepMatIsAKnownRelease(t *testing.T) {
	target, fallback := imagesim.NewSleep(129), imagesim.NewSleep(105)
	both, err := recipe.Load(imagesim.Tree(target, fallback), []yowprofile.Firmware{target.Pin()})
	if err != nil {
		t.Fatal(err)
	}
	for version, image := range map[uint32][]byte{129: target.Release, 105: fallback.Release, imagesim.StockVersion: target.Stock} {
		r, err := patch.InspectSet(both, image, "WSM02")
		want := patch.KnownRelease
		if version == imagesim.StockVersion {
			want = patch.KnownStock
		}
		if err != nil || r.Class != want || r.Version != version {
			t.Errorf("%d: %+v %v", version, r, err)
		}
	}
	changed := slices.Clone(target.Stock)
	changed[0x84+200]++
	if r, err := patch.InspectSet(both, reseal("WSM02", changed), "WSM02"); err != nil || r.Class != patch.Custom {
		t.Errorf("%+v %v", r, err)
	}
	_, err = patch.InspectSet(both, target.Stock[:10], "WSM02")
	wantError(t, err, "size outside")
	_, err = patch.InspectSet(recipe.Set{}, target.Stock, "WSM02")
	wantError(t, err, "Unsupported")
}

// TestTheRealSleepMatStockImageGivesThePinnedBuilds runs when DEXAFIX_TEST_WSM02_STOCK names the
// stock image of the Sleep mat. It is Withings' and is never committed.
func TestTheRealSleepMatStockImageGivesThePinnedBuilds(t *testing.T) {
	file := os.Getenv("DEXAFIX_TEST_WSM02_STOCK")
	if file == "" {
		t.Skip("DEXAFIX_TEST_WSM02_STOCK is not set")
	}
	stock, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	set, err := recipe.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	pin, _ := yowprofile.SleepFirmwareFor("WSM02")
	if r, err := patch.Inspect(stock, "WSM02"); err != nil || r.Class != patch.KnownStock || r.Version != uint32(pin.Stock.Version) || r.SHA256 != pin.Stock.SHA256 {
		t.Fatal(r, err)
	}
	for _, b := range pin.Builds {
		e, ok := set.ByOutput(b.SHA256)
		if !ok || e.Model != "WSM02" || e.Default != b.Target {
			t.Fatal(b.Version, e.Ref, ok)
		}
		out, err := patch.Build(stock, e)
		if err != nil {
			t.Fatal(b.Version, err)
		}
		t.Logf("WSM02 %d: %d bytes, sha256 %s", b.Version, len(out), imagesim.Hash(out))
		if len(out) != b.Size || imagesim.Hash(out) != b.SHA256 {
			t.Fatal(b.Version, "differs from the pin")
		}
		report, err := patch.Inspect(out, "WSM02")
		if err != nil || report.Class != patch.KnownRelease || report.Version != uint32(b.Version) {
			t.Fatal(report, err)
		}
		checkRepair(t, "WSM02", out)
		// The image of the mat is never accepted for a scale.
		for _, model := range scaleModels {
			if _, err := patch.Inspect(out, model); err == nil {
				t.Errorf("%s accepts build %d", model, b.Version)
			}
		}
	}
	checkRepair(t, "WSM02", stock)
}
