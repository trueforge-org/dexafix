package devicemodel

import (
	"testing"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The sleep mat is no scale of the Withings scale protocol; its stock image is a known one.
func TestTheSleepMatIsNotAScaleModel(t *testing.T) {
	if _, ok := Lookup("WSM02"); ok {
		t.Error("Lookup returns the sleep mat")
	}
	for _, m := range Models() {
		if m.Name == "WSM02" {
			t.Error("Models contains the sleep mat")
		}
	}
	pin, _ := yowprofile.SleepFirmwareFor("WSM02")
	var found []FirmwareImage
	for _, f := range KnownFirmware() {
		if f.Device == "WSM02" && f.Version == pin.Stock.Version {
			found = append(found, f)
		}
	}
	if len(found) != 1 || found[0] != (FirmwareImage{Device: "WSM02", Label: "Sleep Analyzer (WSM02)", Version: 6201,
		URL: pin.StockURL, Size: pin.Stock.Size, SHA256: pin.Stock.SHA256}) {
		t.Errorf("%+v", found)
	}
}
