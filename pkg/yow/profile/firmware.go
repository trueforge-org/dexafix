package yowprofile

// Image is one firmware image as a recipe pins it.
type Image struct {
	Version int
	Size    int
	SHA256  string // lower-case hex
}

// Firmware is what YOW's recipe of a model pins: the stock image it patches, where Withings serves
// that image, and the patched image it gives. The patch itself is not here: the recipes are
// pkg/recipes, and the one that gives the pinned patched image is the model's default.
type Firmware struct {
	// Model is our name for the model (Profile.Name).
	Model string
	// StockURL is the address of the stock image as the recipe has it (plain HTTP).
	StockURL       string
	Stock, Patched Image
}

// yow:mirror bridge/src/yow_bridge/firmware/recipes/WBS02.json#outputSha256
var pinWS50 = Firmware{
	Model: "WS50", StockURL: "http://cdnfw.withings.net/wbs02/wbs02_1721_qrH14m.bin",
	Stock:   Image{Version: 1721, Size: 752448, SHA256: "4aa0d7548c5e093c1740b28101686908f6005d038f4b11a213595704bb690d86"},
	Patched: Image{Version: 1023, Size: 756544, SHA256: "3ed6bcf5d282f84d022644a21d78f577650bd55e9f354607fcdcd5d3938dff4e"},
}

// yow:mirror bridge/src/yow_bridge/firmware/recipes/WBS03.json#outputSha256
var pinWS30 = Firmware{
	Model: "WS30", StockURL: "http://cdnfw.withings.net/wbs03/wbs03_921_dR7wKb.bin",
	Stock:   Image{Version: 921, Size: 742812, SHA256: "4eb3f9a5390faae2c11421ac388e5450bddc31449f3153f59daca1b10b0eaf48"},
	Patched: Image{Version: 102, Size: 746908, SHA256: "97d0bbd2cbbdfb81872f05aa6a395d2c3c856553ec3ecf89e679a1fc6dabb34a"},
}

// yow:mirror bridge/src/yow_bridge/firmware/recipes/WBS04.json#outputSha256
var pinWBS04 = Firmware{
	Model: "WBS04", StockURL: "http://cdnfw.withings.net/wbs04/wbs04_2231_1xHtQN.bin",
	Stock:   Image{Version: 2231, Size: 973212, SHA256: "9668a637640bc031019148a8259c1f740d1517cc61eabbf66a88c549c97d58e1"},
	Patched: Image{Version: 101, Size: 981404, SHA256: "1596278ebdf4ba09bc22e7b519087add8f2e5548f630fad235cbdb2f24681a6d"},
}

// yow:mirror bridge/src/yow_bridge/firmware/recipes/WBS05.json#outputSha256
var pinWBS05 = Firmware{
	Model: "WBS05", StockURL: "http://cdnfw.withings.net/wbs05/wbs05_1651_LJ24pf.bin",
	Stock:   Image{Version: 1651, Size: 919180, SHA256: "6bb1e5a6e70853886144b2b73c15450aae0077c60fc243b957dc291c8600efcc"},
	Patched: Image{Version: 100, Size: 923276, SHA256: "0fb9543739ca4c17eadcb2225ae3b1ee0d48b136bdf57507b1f9c2206ed1b483"},
}

// yow:mirror bridge/src/yow_bridge/firmware/recipes/WBS05S.json#outputSha256
var pinWBS05S = Firmware{
	Model: "WBS05S", StockURL: "http://cdnfw.withings.net/wbs05s/wbs05s_171_jm1oTs.bin",
	Stock:   Image{Version: 171, Size: 983600, SHA256: "70cba1120995f65ff2d2efb7a7b2aae397b759632fd16ec666403a1de917df2a"},
	Patched: Image{Version: 100, Size: 987696, SHA256: "09522bfa560739ce43d976076562f1324046948540092dc92830e73a38b4751e"},
}

// yow:mirror bridge/src/yow_bridge/firmware/recipes/WBS06.json#outputSha256
var pinWBS06 = Firmware{
	Model: "WBS06", StockURL: "http://cdnfw.withings.net/wbs06/wbs06_1181_XFUxfc.bin",
	Stock:   Image{Version: 1181, Size: 897172, SHA256: "3502d5fd5ac1f06bbba144bd74db8576f5a0da4cb92de6323875e67c990b01e3"},
	Patched: Image{Version: 127, Size: 905364, SHA256: "419aeafa0ab3a60197dfc6909b27381477498ac3688cd147ae0d675cf5a6b808"},
}

// yow:mirror bridge/src/yow_bridge/firmware/recipes/WBS13.json#outputSha256
var pinWBS13 = Firmware{
	Model: "WBS13", StockURL: "http://cdnfw.withings.net/wbs13/wbs13_1311_lb2w93.bin",
	Stock:   Image{Version: 1311, Size: 1213984, SHA256: "e9a98ceb50f18b5dc2e439296b6133fec9f33ae5362785763da232b9e92b6217"},
	Patched: Image{Version: 103, Size: 1222176, SHA256: "c04427e3ce4278334ae8ef34874c4e69b8936917add8f6f5dc0255df6edf45e4"},
}

// Firmwares returns the pins of the supported models, in the order of Profiles.
func Firmwares() []Firmware {
	return []Firmware{pinWBS13, pinWBS05, pinWBS05S, pinWBS04, pinWBS06, pinWS30, pinWS50}
}

// FirmwareFor returns the pins of a model, by our name or by YOW's key.
func FirmwareFor(name string) (Firmware, bool) {
	p, ok := Lookup(name)
	if ok {
		for _, f := range Firmwares() {
			if f.Model == p.Name {
				return f, true
			}
		}
	}
	return Firmware{}, false
}

// PinnedImage finds the pinned image with this hash: its model, the image and whether it is the
// patched one.
func PinnedImage(sha256 string) (f Firmware, img Image, patched, ok bool) {
	for _, f := range Firmwares() {
		if f.Stock.SHA256 == sha256 {
			return f, f.Stock, false, true
		}
		if f.Patched.SHA256 == sha256 {
			return f, f.Patched, true, true
		}
	}
	return Firmware{}, Image{}, false, false
}
