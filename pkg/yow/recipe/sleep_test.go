package recipe

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/recipes"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

func TestTheSleepMatsBuildsAreInTheTree(t *testing.T) {
	set, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	pin, _ := yowprofile.SleepFirmwareFor("WSM02")
	list := set.List("WSM02")
	if len(list) != len(pin.Builds) {
		t.Fatalf("%d recipes for %d pinned builds", len(list), len(pin.Builds))
	}
	for _, b := range pin.Builds {
		e, ok := set.ByOutput(b.SHA256)
		if !ok || e.Model != "WSM02" || int(e.Version) != b.Version || e.Size != b.Size || e.Default != b.Target ||
			int(e.StockVersion) != pin.Stock.Version || e.SourceSHA256 != pin.Stock.SHA256 || e.URL != pin.StockURL ||
			!strings.HasPrefix(e.Ref, "6201/ot") || !strings.HasPrefix(e.Label, "OpenThings build ") {
			t.Errorf("%d: %s %q %q %v", b.Version, e.Ref, e.Label, e.URL, ok)
		}
	}
	for _, p := range yowprofile.Profiles() {
		for _, e := range set.List(p.Name) {
			if e.Model != p.Name || strings.Contains(e.Ref, "/ot") {
				t.Errorf("%s lists %s %s", p.Name, e.Model, e.Ref)
			}
		}
	}
}

func TestARecipeOutsideTheSleepMatsLimitsIsRefused(t *testing.T) {
	raw, err := fs.ReadFile(recipes.FS(), "WSM02/6201/ot129.json")
	if err != nil {
		t.Fatal(err)
	}
	for field, value := range map[string]any{"bootloader": 7, "stackPointer": 4, "flashLimit": 1 << 20, "maxSize": 1 << 21,
		"expansionSize": 4096, "hostLimit": 59, "resources": []Resource{{Index: 1}}} {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		m[field] = value
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(data); err == nil || !strings.Contains(err.Error(), "sleep mat") {
			t.Errorf("%s: %v", field, err)
		}
	}
	if ownID("ot129") || ownID("yow127") || !ownID("other") {
		t.Error("an own recipe may take a release's id")
	}
}
