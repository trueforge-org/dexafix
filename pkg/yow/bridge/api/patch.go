package bridgeapi

// The provider and the kind of the patch job: a worker (pkg/yow/patchworker) builds a patched image
// from a stored stock image, or checks a stored image. It needs no way out: everything is in the
// lease. Like the firmware kind, the kind does not start with the provider's name.
const (
	ProviderPatch = "yow-patch"
	KindPatch     = "yow.patch"
)

// What a patch job does.
const (
	// PatchBuild builds the image of a recipe from the stock image.
	PatchBuild = "patch"
	// PatchInspect checks an image.
	PatchInspect = "inspect"
)

// PatchPayload is what a lease of a yow.patch job gives the worker.
type PatchPayload struct {
	Mode string `json:"mode"`
	// Model is our name of the model.
	Model string `json:"model"`
	// Recipe is the reference of the recipe to build, "<stock version>/<id>"; empty is the model's
	// default.
	Recipe string `json:"recipe,omitempty"`
	// Stock is the image to patch (PatchBuild), Image the one to check (PatchInspect).
	Stock []byte `json:"stock,omitempty"` // base64 in JSON
	Image []byte `json:"image,omitempty"`
}

// PatchReport is what a check found in an image: patch.Report, which the backend may not import.
type PatchReport struct {
	Model          string `json:"model"`
	Version        uint32 `json:"version"`
	Size           int    `json:"size"`
	SHA256         string `json:"sha256"`
	Bootloader     uint32 `json:"bootloader"`
	Classification string `json:"classification"` // PatchKnownRelease, PatchKnownStock or PatchCustom
	ReleaseStatus  string `json:"releaseStatus,omitempty"`
}

// The classes of a checked image.
const (
	PatchKnownRelease = "known_release"
	PatchKnownStock   = "known_stock"
	PatchCustom       = "custom"
)

// PatchResult is what the worker made. The backend computes the size and the hash of Image itself
// and stores it only when they are the recipe's. A check gives Report only.
type PatchResult struct {
	Image  []byte       `json:"image,omitempty"`
	Report *PatchReport `json:"report,omitempty"`
}
