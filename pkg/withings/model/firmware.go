package devicemodel

import yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"

// FirmwareImage is a stock firmware image whose address at Withings is publicly known, so that a
// server can keep a copy of it. Size and SHA256 are empty when no hash was ever published; such an
// image cannot be checked. The sources are in docs/developer/21-more-withings-devices-plan.md.
type FirmwareImage struct {
	Device, Label string
	Version       int
	URL           string
	Size          int
	SHA256        string // lower-case hex
}

// otherFirmware are the known images that no recipe pins. Addresses with a part withheld by their
// source are not here, and none is guessed.
var otherFirmware = []FirmwareImage{
	{Device: "WBS06", Label: "Body (WBS06)", Version: 551, URL: "http://cdnfw.withings.net/wbs06/wbs06_551_z7Q6Dr.bin",
		Size: 838532, SHA256: "670c1baf639130873ca74e5ce352541d8f7804e8faaedb7ab4e5f1dbb86b7c27"},
	// No hash was published, and only HTTPS is tried for it.
	{Device: "WS50", Label: "WS-50 (WBS02)", Version: 1701, URL: "https://cdnfw.withings.net/wbs02/wbs02_1701.bin"},
	{Device: "WSM02", Label: "Sleep Analyzer (WSM02)", Version: 6201, URL: "https://cdnfw.withings.net/wsm02/wsm02_6201_ecJHuz.bin",
		Size: 914360, SHA256: "d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3"},
	{Device: "WSD01", Label: "Aura sleep dock (WSD01)", Version: 1008, URL: "http://cdnfw.withings.net/wsd01/wsd01_1008.bin",
		Size: 21713072, SHA256: "dc87331354d10246f2731a6f8422dc764501bc2233e444af1f72c9a153bcfdbb"},
}

// KnownFirmware lists every known stock image: those the recipes pin, then the others.
func KnownFirmware() []FirmwareImage {
	var out []FirmwareImage
	for _, f := range yowprofile.Firmwares() {
		p, _ := yowprofile.Lookup(f.Model) // a test of yowprofile holds the pins to the profiles
		out = append(out, FirmwareImage{Device: p.Name, Label: p.Label, Version: f.Stock.Version, URL: f.StockURL,
			Size: f.Stock.Size, SHA256: f.Stock.SHA256})
	}
	return append(out, otherFirmware...)
}
