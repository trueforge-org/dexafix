package yowprofile

// SleepResource is one of the non-application sections of a sleep mat image: the Wi-Fi payload,
// the Bluetooth payload or the bootloader.
type SleepResource struct {
	Size    int
	Version uint32
	SHA256  string // lower-case hex
}

// SleepProfile is the firmware profile of a supported sleep mat. A sleep mat is not a scale:
// Profiles, Lookup and the scale firmware pins never return it; use SleepProfiles, SleepLookup and
// the sleep pins.
type SleepProfile struct {
	// Name is our name for the model and Label its display name.
	Name, Label string
	// ModelID is the model id the mat reports (63).
	ModelID int
	// Bootloader is the bootloader version the profile accepts.
	Bootloader int
	// HostnameLimit is the longest owner target host the mat accepts, in bytes.
	HostnameLimit int
	// StackPointer is the initial stack pointer of the application.
	StackPointer uint32
	// FlashLimit bounds the application and its reserved trailer in internal flash.
	FlashLimit uint32
	// MaxSize is the largest image the mat accepts.
	MaxSize int
	// ExpansionSize is the application space OpenThings' recipe inserts.
	ExpansionSize int
	// Resources are the Wi-Fi, Bluetooth and bootloader sections every sound image has.
	Resources []SleepResource
}

var sleepProfiles = []SleepProfile{
	{
		Name: "WSM02", Label: "Sleep Analyzer (WSM02)", ModelID: 63, Bootloader: 6, HostnameLimit: 48,
		StackPointer: 0x20010000, FlashLimit: 0x7fff8, MaxSize: 1024000, ExpansionSize: 9216,
		Resources: []SleepResource{
			{Size: 363805, Version: 0, SHA256: "a85fe6d9393a932711513ca4efb9164524ce1cf0dba15eb897852792c2a309af"},
			{Size: 35769, Version: 0, SHA256: "6520052631dbb0a27219f7c5518c20c0333cf6f94e4cb3b9756140de42f36b74"},
			{Size: 16384, Version: 6, SHA256: "c67c877d4c2fbc3bd7538237bbc381fc47f8f5e8d223b8d0d85e841f0d028cfa"},
		},
	},
}

func (p SleepProfile) clone() SleepProfile {
	p.Resources = append([]SleepResource(nil), p.Resources...)
	return p
}

// SleepProfiles returns the profiles of the supported sleep mats, as copies.
func SleepProfiles() []SleepProfile {
	out := make([]SleepProfile, len(sleepProfiles))
	for i, p := range sleepProfiles {
		out[i] = p.clone()
	}
	return out
}

// SleepLookup finds a sleep mat profile by our name. It never returns a scale profile.
func SleepLookup(name string) (SleepProfile, bool) {
	for _, p := range sleepProfiles {
		if p.Name == name {
			return p.clone(), true
		}
	}
	return SleepProfile{}, false
}

// SleepBuild is one patched build of a sleep mat. Its OpenThings recipe is
// wsm02_yow_<Version>.recipe.json in pkg/yow/upstream/openthings.
type SleepBuild struct {
	Image
	// Target marks the build the server builds by default: after the stock image arrives and for
	// recommended updates. Exactly one build of a model is the target.
	Target bool
	// Setup marks the build the set-up wizard preselects for a factory-reset mat.
	Setup bool
}

// SleepFirmware pins the stock image of a sleep mat and its patched builds, in order. The patch
// itself is in OpenThings' recipes, not here.
type SleepFirmware struct {
	// Model is our name for the model (SleepProfile.Name).
	Model string
	// StockURL is the address of the stock image (HTTPS).
	StockURL string
	Stock    Image
	// Builds are the patched builds. Adding a build is one recipe file upstream and one line here.
	Builds []SleepBuild
}

// pinWSM02 is the one stock image of the Withings Sleep mat and the pinned OpenThings builds:
// 129 is the target, 105 the build the set-up wizard preselects for a factory-reset mat.
var pinWSM02 = SleepFirmware{
	Model:    "WSM02",
	StockURL: "https://cdnfw.withings.net/wsm02/wsm02_6201_ecJHuz.bin",
	Stock:    Image{Version: 6201, Size: 914360, SHA256: "d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3"},
	Builds: []SleepBuild{
		{Image: Image{Version: 129, Size: 923576, SHA256: "610f675c303960472bb55ebfb856723ba08389a0d88cc12446f74831c5a6a45a"}, Target: true},
		{Image: Image{Version: 105, Size: 923576, SHA256: "c88f36ee021da4c59876e898d371cc28097b8aa7577ec5788ecb0a907129b603"}, Setup: true},
	},
}

// SleepFirmwares returns the pins of the supported sleep mats, in the order of SleepProfiles. The
// slices inside are copies.
func SleepFirmwares() []SleepFirmware {
	f := pinWSM02
	f.Builds = append([]SleepBuild(nil), pinWSM02.Builds...)
	return []SleepFirmware{f}
}

// SleepFirmwareFor returns the pins of a sleep mat, by our name. It never returns a scale's pins.
func SleepFirmwareFor(name string) (SleepFirmware, bool) {
	p, ok := SleepLookup(name)
	if !ok || p.Name != pinWSM02.Model {
		return SleepFirmware{}, false
	}
	f := pinWSM02
	f.Builds = append([]SleepBuild(nil), pinWSM02.Builds...)
	return f, true
}

// Target returns the build marked as the target.
func (f SleepFirmware) Target() (SleepBuild, bool) {
	for _, b := range f.Builds {
		if b.Target {
			return b, true
		}
	}
	return SleepBuild{}, false
}

// Build returns the patched build of a version.
func (f SleepFirmware) Build(version int) (SleepBuild, bool) {
	for _, b := range f.Builds {
		if b.Version == version {
			return b, true
		}
	}
	return SleepBuild{}, false
}

// SleepPinnedImage finds a pinned sleep mat image with this hash: its model's pins, the image and
// whether it is a patched build. Scale images are not found here.
func SleepPinnedImage(sha256 string) (f SleepFirmware, img Image, patched, ok bool) {
	for _, f := range SleepFirmwares() {
		if f.Stock.SHA256 == sha256 {
			return f, f.Stock, false, true
		}
		for _, b := range f.Builds {
			if b.SHA256 == sha256 {
				return f, b.Image, true, true
			}
		}
	}
	return SleepFirmware{}, Image{}, false, false
}
