package store

import "time"

// The sources of overlay content. Init content is supplied by `dexafix secrets init` through the
// backend's DeviceCAs option; upload content was added by an administrator.
const (
	OverlaySourceUpload = "upload"
	OverlaySourceInit   = "init"
)

// OverlayContent is immutable public data offered as an overlay replacement, identified by the
// SHA-256 of its bytes. Data is the canonical bytes (for a certificate, DER). Source is
// OverlaySourceUpload or OverlaySourceInit; DeviceFolder names the device folder of init content.
type OverlayContent struct {
	SHA256       string
	MediaType    string
	Size         int64
	Data         []byte
	Source       string
	DeviceFolder string
	UploadedAt   time.Time
	UploadedBy   int64
}

// Overlay is the stored binding of one plan version to one content digest. The recipe reference,
// including its output hash, is recorded with the binding so a later catalog change cannot change it
// silently. A plan without chosen content has no overlay row.
type Overlay struct {
	PlanID             string
	PlanVersion        int
	Adapter            string
	RecipeModel        string
	RecipeStockVersion uint32
	RecipeID           string
	OutputSHA256       string
	ContentSHA256      string
	CreatedAt          time.Time
	CreatedBy          int64
}
