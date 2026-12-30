package devicemodel

import yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"

// FirmwareImage is a stock firmware image whose address at Withings is publicly known, so that a
// server can keep a copy of it. Size and SHA256 are empty when no hash was ever published; such an
// image cannot be checked. The sources are in docs/developer/21-more-withings-devices-plan.md and
// docs/developer/33-firmware-download-sources.md.
type FirmwareImage struct {
	Device, Label string
	Version       int
	URL           string
	Size          int
	SHA256        string // lower-case hex
}

// otherFirmware are the known images that no recipe pins. Addresses with a part withheld by their
// source are not here, and none is guessed. The size and hash of an image with a suffix in its name
// are those of our own first download (Withings publishes neither); see
// docs/developer/33-firmware-download-sources.md for every source.
//
// Devices whose version is known but whose download suffix was withheld by its only source, so no
// address can be formed yet (drop one in once a real unit's firmware lookup reveals it):
//   - BeamO (SCT02) 781
//   - BPM Connect (WPM05) 1501
//   - BPM Vision (WPM08) 221
//   - Body Scan 2 (WBS15) 1781, 1811, 1831
//   - Aura sleep dock (WSD01) 1301
var otherFirmware = []FirmwareImage{
	{Device: "WBS06", Label: "Body (WBS06)", Version: 551, URL: "http://cdnfw.withings.net/wbs06/wbs06_551_z7Q6Dr.bin",
		Size: 838532, SHA256: "670c1baf639130873ca74e5ce352541d8f7804e8faaedb7ab4e5f1dbb86b7c27"},
	// No hash was published, and only HTTPS is tried for it.
	{Device: "WS50", Label: "WS-50 (WBS02)", Version: 1701, URL: "https://cdnfw.withings.net/wbs02/wbs02_1701.bin"},
	// The stock image of DexaFix's own WBS08 recipe. The address comes from one unit's firmware offer
	// (docs/research/firmware-analysis/wbs08/firmware-offer.md); cdnfw serves the same bytes, which
	// were checked against the hash.
	{Device: "WBS08", Label: "Body Scan (WBS08)", Version: 3201, URL: "https://cdnfw.withings.net/wbs08/wbs08_3201_xtPZbO.bin",
		Size: 1325892, SHA256: "35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784"},
	{Device: "WS50", Label: "WS-50 (WBS02)", Version: 1521, URL: "https://cdnfw.withings.net/wbs02/wbs02_1521.bin",
		Size: 700692, SHA256: "4870fceaec43e1ed63dd16745d0cb1e94fad576718e9cba7f27a5d25ff0c2559"},
	{Device: "WBS04", Label: "Body Cardio (WBS04)", Version: 1751, URL: "https://cdnfw.withings.net/wbs04/wbs04_1751_2NataR.bin",
		Size: 902512, SHA256: "da1e9bc5651e458c5d6ba1610e8fbb3fe265c77ee1ee3e0bc3d3c27eb68ea975"},
	{Device: "SCT01", Label: "Thermo (SCT01)", Version: 1401, URL: "https://cdnfw.withings.net/sct01/sct01_1401_ZVjZyU.bin",
		Size: 813080, SHA256: "ae9a70277da808808795d0f35073d7c845a3857c68daf76d42db8ed7d1054a85"},
	{Device: "WSM02", Label: "Sleep Analyzer (WSM02)", Version: 1531, URL: "https://cdnfw.withings.net/wsm02/wsm02_1531_fMvB9s.bin",
		Size: 863768, SHA256: "d58bbd24cd2dbff5362450216f64e3a6827dd880c9ff48e05fd9524a34e68f26"},
	{Device: "WSM01", Label: "Aura sleep mat (WSM01)", Version: 711, URL: "https://cdnfw.withings.net/wsm01/wsm01_711.bin",
		Size: 273936, SHA256: "37a1cacb7446bdfac125af3311dec1013d91b6e15c84e260770916adc19dee5a"},
	{Device: "WSM01", Label: "Aura sleep mat (WSM01)", Version: 1231, URL: "https://cdnfw.withings.net/wsm01/wsm01_1231.bin",
		Size: 250500, SHA256: "b35c900e76c1685c8499ca89032ec2b23db5b5096fae6bce9ad9078624f6565f"},
	{Device: "WSD01", Label: "Aura sleep dock (WSD01)", Version: 607, URL: "https://cdnfw.withings.net/wsd01/wsd01_607.bin",
		Size: 34283696, SHA256: "1379cfdb4317ae0f4c691df877124581d26bba936c6c117190cfe89964e6c245"},
	{Device: "WSD01", Label: "Aura sleep dock (WSD01)", Version: 905, URL: "https://cdnfw.withings.net/wsd01/wsd01_905.bin",
		Size: 21713072, SHA256: "23304685fb52ba8e6507c746e25501861aac9d5bbd530c10b154c640452e79c3"},
	{Device: "WSD01", Label: "Aura sleep dock (WSD01)", Version: 1008, URL: "http://cdnfw.withings.net/wsd01/wsd01_1008.bin",
		Size: 21713072, SHA256: "dc87331354d10246f2731a6f8422dc764501bc2233e444af1f72c9a153bcfdbb"},
	{Device: "WSD01", Label: "Aura sleep dock (WSD01)", Version: 1206, URL: "https://cdnfw.withings.net/wsd01/wsd01_1206_xPN4x8.bin",
		Size: 22220976, SHA256: "77f7c3f45d7a86c6cfcf4125edcadc2d284f7b52e3a61c7730dd486e65bd7462"},
	{Device: "WBP02", Label: "Home camera (WBP02)", Version: 168, URL: "https://cdnfw.withings.net/wbp02/wbp02_168.bin",
		Size: 32125106, SHA256: "10c102a39b7ee7158cadf0dcec59ad28356b36e6d8a8efaa2ece5fd07fa8c01f"},
}

// KnownFirmware lists every known stock image: those the recipes pin (the scales' and the sleep
// mat's), then the others.
func KnownFirmware() []FirmwareImage {
	var out []FirmwareImage
	for _, f := range yowprofile.Firmwares() {
		p, _ := yowprofile.Lookup(f.Model) // a test of yowprofile holds the pins to the profiles
		out = append(out, FirmwareImage{Device: p.Name, Label: p.Label, Version: f.Stock.Version, URL: f.StockURL,
			Size: f.Stock.Size, SHA256: f.Stock.SHA256})
	}
	for _, f := range yowprofile.SleepFirmwares() {
		p, _ := yowprofile.SleepLookup(f.Model) // a test of yowprofile holds the pins to the profiles
		out = append(out, FirmwareImage{Device: p.Name, Label: p.Label, Version: f.Stock.Version, URL: f.StockURL,
			Size: f.Stock.Size, SHA256: f.Stock.SHA256})
	}
	return append(out, otherFirmware...)
}
