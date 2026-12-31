package yowprofile

import (
	"encoding/json"
	"io/fs"
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/recipes"
	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
)

// The pins of firmware.go are those of a recipe copied from YOW; after a sync this test shows which
// recipes no pin names yet. Older releases stay in the tree and are not pinned. A profile without a
// YOW recipe (the WBS08 has only DexaFix's own recipes, not a copied yow*.json) has no pin, so
// Firmwares() counts only the profiles that have YOW recipes.
func TestThePinsAreThoseOfTheRecipes(t *testing.T) {
	var pinned int
	for _, p := range Profiles() {
		files, err := fs.Glob(recipes.FS(), p.YOWKey+"/*/yow*.json")
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			continue // no recipe yet: nothing to pin
		}
		pinned++
		pin, ok := FirmwareFor(p.YOWKey)
		if !ok {
			t.Errorf("%s: a recipe and no pin", p.YOWKey)
			continue
		}
		type yowRecipe struct {
			Model        string `json:"model"`
			StockVersion int    `json:"stockVersion"`
			Version      int    `json:"version"`
			SourceSize   int    `json:"sourceSize"`
			SourceSHA256 string `json:"sourceSha256"`
			OutputSize   int    `json:"outputSize"`
			OutputSHA256 string `json:"outputSha256"`
			URL          string `json:"url"`
		}
		var r yowRecipe
		for _, name := range files {
			raw, err := fs.ReadFile(recipes.FS(), name)
			var x yowRecipe
			if err != nil || json.Unmarshal(raw, &x) != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if x.OutputSHA256 == pin.Patched.SHA256 {
				r = x
			}
		}
		got, ok := FirmwareFor(r.Model) // the recipes use YOW's keys
		want := Firmware{Model: got.Model, StockURL: r.URL,
			Stock:   Image{Version: r.StockVersion, Size: r.SourceSize, SHA256: r.SourceSHA256},
			Patched: Image{Version: r.Version, Size: r.OutputSize, SHA256: r.OutputSHA256}}
		if !ok || got != want {
			t.Errorf("%s: pins %+v, recipe %+v", p.YOWKey, pin, want)
		}
		if !slices.Contains(p.OwnerFirmware, r.Version) {
			t.Errorf("%s: patched version %d is not an owner version of the profile", r.Model, r.Version)
		}
		if !slices.Contains(upstream.Files, "bridge/src/yow_bridge/firmware/recipes/"+p.YOWKey+".json") {
			t.Errorf("%s: the recipe is not listed in upstream.Files", p.YOWKey)
		}
	}
	if len(Firmwares()) != pinned {
		t.Fatalf("%d pins, %d profiles with recipes", len(Firmwares()), pinned)
	}
}

func TestPinsAreFoundByNameAndByHash(t *testing.T) {
	if _, ok := FirmwareFor("WBS99"); ok {
		t.Error("an unknown model has pins")
	}
	f, _ := FirmwareFor("WBS03")
	if f.Model != "WS30" {
		t.Errorf("FirmwareFor(WBS03) = %s", f.Model)
	}
	for _, want := range []bool{false, true} {
		img := f.Stock
		if want {
			img = f.Patched
		}
		g, got, patched, ok := PinnedImage(img.SHA256)
		if !ok || g != f || got != img || patched != want {
			t.Errorf("PinnedImage(%s) = %v %v %v %v", img.SHA256, g.Model, got, patched, ok)
		}
	}
	if _, _, _, ok := PinnedImage("00"); ok {
		t.Error("an unknown hash is pinned")
	}
}
