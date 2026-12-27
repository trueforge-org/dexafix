package yowprofile

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
)

// The pins of firmware.go are those of the recipes copied from YOW; after a sync this test shows
// which pins to change. A profile without a recipe (WBS08: there is no reviewed firmware for it yet)
// has no pin, so Firmwares() counts only the profiles that have recipes.
func TestThePinsAreThoseOfTheRecipes(t *testing.T) {
	var pinned int
	for _, p := range Profiles() {
		raw, ok := upstream.Recipe(p.YOWKey)
		if !ok {
			continue // no recipe yet: nothing to pin
		}
		pinned++
		var r struct {
			Model        string `json:"model"`
			StockVersion int    `json:"stockVersion"`
			Version      int    `json:"version"`
			SourceSize   int    `json:"sourceSize"`
			SourceSHA256 string `json:"sourceSha256"`
			OutputSize   int    `json:"outputSize"`
			OutputSHA256 string `json:"outputSha256"`
			URL          string `json:"url"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatalf("%s: %v", p.YOWKey, err)
		}
		got, ok := FirmwareFor(r.Model) // the recipes use YOW's keys
		want := Firmware{Model: got.Model, StockURL: r.URL,
			Stock:   Image{Version: r.StockVersion, Size: r.SourceSize, SHA256: r.SourceSHA256},
			Patched: Image{Version: r.Version, Size: r.OutputSize, SHA256: r.OutputSHA256}}
		if !ok || got != want {
			t.Errorf("%s: pins %+v, recipe %+v", r.Model, got, want)
		}
		if !slices.Contains(p.OwnerFirmware, r.Version) {
			t.Errorf("%s: patched version %d is not an owner version of the profile", r.Model, r.Version)
		}
		if !slices.Contains(upstream.Files, "bridge/src/yow_bridge/firmware/recipes/"+r.Model+".json") {
			t.Errorf("%s: the recipe is not listed in upstream.Files", r.Model)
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
