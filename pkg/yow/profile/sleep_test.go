package yowprofile

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/recipes"
)

func TestTheSleepProfileIsNotAScale(t *testing.T) {
	p, ok := SleepLookup("WSM02")
	if !ok || p.Name != "WSM02" || p.Label != "Sleep Analyzer (WSM02)" || p.ModelID != 63 || p.Bootloader != 6 ||
		p.HostnameLimit != 48 || p.StackPointer != 0x20010000 || p.FlashLimit != 0x7fff8 || p.MaxSize != 1024000 ||
		p.ExpansionSize != 9216 || len(p.Resources) != 3 {
		t.Fatalf("%+v %v", p, ok)
	}
	if _, ok := Lookup("WSM02"); ok {
		t.Error("Lookup returns the sleep mat")
	}
	if _, ok := SleepLookup("WBS13"); ok {
		t.Error("the sleep registry returns a scale")
	}
	for _, p := range Profiles() {
		if p.Name == "WSM02" || p.YOWKey == "WSM02" {
			t.Error("Profiles contains the sleep mat")
		}
	}
	all := SleepProfiles()
	if len(all) != 1 || all[0].Name != "WSM02" {
		t.Fatalf("%+v", all)
	}
	all[0].Resources[0].Size, all[0].Resources[0].SHA256 = 1, "x"
	again, _ := SleepLookup("WSM02")
	if again.Resources[0].Size != 363805 || again.Resources[0].SHA256 != "a85fe6d9393a932711513ca4efb9164524ce1cf0dba15eb897852792c2a309af" {
		t.Error("SleepLookup shares memory")
	}
	p.Resources[0].Size = 1
	if SleepProfiles()[0].Resources[0].Size != 363805 {
		t.Error("SleepProfiles shares memory")
	}
}

func TestTheScalePinsNeverHoldTheSleepMat(t *testing.T) {
	if _, ok := FirmwareFor("WSM02"); ok {
		t.Error("FirmwareFor returns the sleep mat")
	}
	f, _ := SleepFirmwareFor("WSM02")
	images := []Image{f.Stock}
	for _, b := range f.Builds {
		images = append(images, b.Image)
	}
	for _, img := range images {
		if _, _, _, ok := PinnedImage(img.SHA256); ok {
			t.Errorf("PinnedImage(%s) found a scale pin", img.SHA256)
		}
		if _, _, _, ok := SleepPinnedImage(img.SHA256); !ok {
			t.Errorf("SleepPinnedImage(%s) missed it", img.SHA256)
		}
	}
	for _, f := range Firmwares() {
		if f.Model == "WSM02" {
			t.Error("Firmwares contains the sleep mat")
		}
	}
}

func TestTheSleepPinsAndTheirTarget(t *testing.T) {
	if _, ok := SleepFirmwareFor("WBS13"); ok {
		t.Error("SleepFirmwareFor returns a scale")
	}
	f, ok := SleepFirmwareFor("WSM02")
	if !ok || f.Model != "WSM02" || f.StockURL != "https://cdnfw.withings.net/wsm02/wsm02_6201_ecJHuz.bin" ||
		f.Stock != (Image{Version: 6201, Size: 914360, SHA256: "d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3"}) ||
		len(f.Builds) != 2 || f.Builds[0] != (SleepBuild{Image: Image{Version: 129, Size: 923576, SHA256: "610f675c303960472bb55ebfb856723ba08389a0d88cc12446f74831c5a6a45a"}, Target: true}) ||
		f.Builds[1] != (SleepBuild{Image: Image{Version: 105, Size: 923576, SHA256: "c88f36ee021da4c59876e898d371cc28097b8aa7577ec5788ecb0a907129b603"}, Setup: true}) {
		t.Fatalf("%+v %v", f, ok)
	}
	if n := len(SleepFirmwares()); n != len(SleepProfiles()) {
		t.Errorf("%d pins, %d sleep profiles", n, len(SleepProfiles()))
	}
	target, ok := f.Target()
	if !ok || target.Version != 129 || !target.Target {
		t.Errorf("target %+v %v", target, ok)
	}
	if b, ok := f.Build(105); !ok || b.Target || !b.Setup || b.Version != 105 {
		t.Errorf("Build(105) %+v %v", b, ok)
	}
	if target.Setup {
		t.Error("the target build is also the setup build")
	}
	if _, ok := f.Build(999); ok {
		t.Error("Build(999) found")
	}
	if _, ok := (SleepFirmware{}).Target(); ok {
		t.Error("a pin without a build has a target")
	}
	f.Builds[0].Version = 1
	if again, _ := SleepFirmwareFor("WSM02"); again.Builds[0].Version != 129 {
		t.Error("SleepFirmwareFor shares memory")
	}
	pins := SleepFirmwares()
	pins[0].Builds[0].Version = 1
	if again := SleepFirmwares(); again[0].Builds[0].Version != 129 {
		t.Error("SleepFirmwares shares memory")
	}
	// A stock image is not patched; a build is, and an unknown hash is neither.
	for _, tc := range []struct {
		sha     string
		patched bool
	}{{f.Stock.SHA256, false}, {f.Builds[0].SHA256, true}, {f.Builds[1].SHA256, true}} {
		got, img, patched, ok := SleepPinnedImage(tc.sha)
		if !ok || patched != tc.patched || img.SHA256 != tc.sha || got.Model != "WSM02" {
			t.Errorf("SleepPinnedImage(%s) = %+v %v %v %v", tc.sha, got, img, patched, ok)
		}
	}
	if _, _, _, ok := SleepPinnedImage("00"); ok {
		t.Error("an unknown hash is pinned")
	}
}

// The pins of sleep.go are those of the OpenThings recipes, and their limits are the profile's.
func TestTheSleepPinsAreThoseOfTheOpenThingsRecipes(t *testing.T) {
	p, _ := SleepLookup("WSM02")
	f, _ := SleepFirmwareFor("WSM02")
	targets := 0
	for _, b := range f.Builds {
		if b.Target {
			targets++
		}
		raw, err := fs.ReadFile(recipes.FS(), fmt.Sprintf("WSM02/%d/ot%d.json", f.Stock.Version, b.Version))
		if err != nil {
			t.Fatal(err)
		}
		var r struct {
			Format        string `json:"format"`
			Model         string `json:"model"`
			Version       int    `json:"version"`
			StockVersion  int    `json:"stockVersion"`
			Bootloader    int    `json:"bootloader"`
			SourceSize    int    `json:"sourceSize"`
			OutputSize    int    `json:"outputSize"`
			SourceSHA256  string `json:"sourceSha256"`
			OutputSHA256  string `json:"outputSha256"`
			URL           string `json:"url"`
			HostLimit     int    `json:"hostLimit"`
			StackPointer  uint32 `json:"stackPointer"`
			FlashLimit    uint32 `json:"flashLimit"`
			MaxSize       int    `json:"maxSize"`
			ExpansionSize int    `json:"expansionSize"`
			Resources     []struct {
				Index   int    `json:"index"`
				Size    int    `json:"size"`
				Version uint32 `json:"version"`
				SHA256  string `json:"sha256"`
			} `json:"resources"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatalf("%d: %v", b.Version, err)
		}
		if r.Format != "YOW-recipe-v1" || r.Model != f.Model || r.Version != b.Version || r.StockVersion != f.Stock.Version ||
			r.SourceSize != f.Stock.Size || r.SourceSHA256 != f.Stock.SHA256 || r.OutputSize != b.Size || r.OutputSHA256 != b.SHA256 ||
			r.Bootloader != p.Bootloader || r.HostLimit != p.HostnameLimit ||
			r.StackPointer != p.StackPointer || r.FlashLimit != p.FlashLimit || r.MaxSize != p.MaxSize || r.ExpansionSize != p.ExpansionSize {
			t.Errorf("%d: recipe %+v differs from the pins and profile", b.Version, r)
		}
		if len(r.Resources) != len(p.Resources) {
			t.Fatalf("%d: %d resources, want %d", b.Version, len(r.Resources), len(p.Resources))
		}
		for i, res := range r.Resources {
			want := p.Resources[i]
			if res.Index != i+1 || res.Size != want.Size || res.Version != want.Version || res.SHA256 != want.SHA256 {
				t.Errorf("%d resource %d: %+v, want %+v", b.Version, i+1, res, want)
			}
		}
	}
	if targets != 1 {
		t.Errorf("%d targets", targets)
	}
	if !slices.Equal([]int{f.Builds[0].Version, f.Builds[1].Version}, []int{129, 105}) {
		t.Errorf("unexpected build order: %+v", f.Builds)
	}
}
