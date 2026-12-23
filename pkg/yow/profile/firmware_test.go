package yowprofile

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
)

// testdata/firmware-pins.json holds the pin fields of YOW's recipes at the pinned commit; a sync
// replaces it and this test then shows which pins to change.
func TestThePinsAreThoseOfTheRecipes(t *testing.T) {
	raw, err := os.ReadFile("testdata/firmware-pins.json")
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Origin  string `json:"origin"`
		Recipes []struct {
			Model        string `json:"model"`
			StockVersion int    `json:"stockVersion"`
			Version      int    `json:"version"`
			SourceSize   int    `json:"sourceSize"`
			SourceSHA256 string `json:"sourceSha256"`
			OutputSize   int    `json:"outputSize"`
			OutputSHA256 string `json:"outputSha256"`
			URL          string `json:"url"`
		} `json:"recipes"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(upstream.Commit).MatchString(data.Origin) {
		t.Errorf("the recipes are not of the pinned commit: %s", data.Origin)
	}
	if len(data.Recipes) != len(Profiles()) || len(Firmwares()) != len(Profiles()) {
		t.Fatalf("%d recipes, %d pins, %d profiles", len(data.Recipes), len(Firmwares()), len(Profiles()))
	}
	for i, p := range Profiles() {
		if Firmwares()[i].Model != p.Name {
			t.Errorf("pin %d is %s, want %s", i, Firmwares()[i].Model, p.Name)
		}
	}
	for _, r := range data.Recipes {
		got, ok := FirmwareFor(r.Model) // the recipes use YOW's keys
		want := Firmware{Model: got.Model, StockURL: r.URL,
			Stock:   Image{Version: r.StockVersion, Size: r.SourceSize, SHA256: r.SourceSHA256},
			Patched: Image{Version: r.Version, Size: r.OutputSize, SHA256: r.OutputSHA256}}
		if !ok || got != want {
			t.Errorf("%s: pins %+v, recipe %+v", r.Model, got, want)
		}
		p, _ := Lookup(r.Model)
		if !slices.Contains(p.OwnerFirmware, r.Version) {
			t.Errorf("%s: patched version %d is not an owner version of the profile", r.Model, r.Version)
		}
		if !slices.Contains(upstream.Files, "bridge/src/yow_bridge/firmware/recipes/"+r.Model+".json") {
			t.Errorf("%s: the recipe is not listed in upstream.Files", r.Model)
		}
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
