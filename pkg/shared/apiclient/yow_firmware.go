package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// The firmware store of the YOW scales (design sections 24.7 to 24.9). Every call is for an
// administrator with step-up.

const adminFirmware = "/admin/yow/firmware"

// YOWFirmwareImage is a stored image. StoredAt is in Unix seconds; StoredBy is 0 for an image the
// server fetched or kept by itself. Verified says what its bytes were checked against: "pinned",
// "sha1" or "none".
type YOWFirmwareImage struct {
	SHA256    string `json:"sha256"`
	Model     string `json:"model"`
	Version   int    `json:"version,omitempty"`
	Kind      string `json:"kind"`   // "stock" or "patched"
	Origin    string `json:"origin"` // "recipe", "bridge", "lookup", "url" or "catalogue"
	Verified  string `json:"verified"`
	Size      int64  `json:"size"`
	SourceURL string `json:"sourceUrl,omitempty"`
	StoredAt  int64  `json:"storedAt"`
	StoredBy  int64  `json:"storedBy,omitempty"`
	User      string `json:"user,omitempty"`
}

// YOWFirmwareModel is a model with a recipe, and which of its two pinned images are stored. Lookup
// says whether Withings can be asked for it (not every model code fits its form).
type YOWFirmwareModel struct {
	Model          string `json:"model"`
	Label          string `json:"label"`
	Code           string `json:"code"`
	Lookup         bool   `json:"lookup"`
	StockVersion   int    `json:"stockVersion"`
	PatchedVersion int    `json:"patchedVersion"`
	StockStored    bool   `json:"stockStored"`
	PatchedStored  bool   `json:"patchedStored"`
}

// YOWFirmwareKnown is a stock image whose address is known. Verified is false when no hash of it was
// ever published.
type YOWFirmwareKnown struct {
	Device   string `json:"device"`
	Label    string `json:"label"`
	Version  int    `json:"version"`
	Verified bool   `json:"verified"`
	Stored   bool   `json:"stored"`
}

// YOWFirmwareJob is a download, queued, running or ended. What is the model ("pinned"), the MAC
// address ("lookup"), a short hash of the address ("url") or the device and version ("known").
type YOWFirmwareJob struct {
	ID        string `json:"id"`
	Mode      string `json:"mode"`
	What      string `json:"what"`
	State     string `json:"state"`
	Error     string `json:"error,omitempty"`
	CreatedAt int64  `json:"createdAt"`
}

// AdminYOWFirmware is what the firmware page shows. Days is how long an image is kept; 0 is without
// end. Jobs are the latest first.
type AdminYOWFirmware struct {
	Store  bool               `json:"store"`
	Days   int                `json:"days"`
	Images []YOWFirmwareImage `json:"images"`
	Models []YOWFirmwareModel `json:"models"`
	Known  []YOWFirmwareKnown `json:"known"`
	Jobs   []YOWFirmwareJob   `json:"jobs"`
}

// YOWFirmwareFetch asks a worker for an image. Current is the administrator's password.
//
// Mode "pinned" needs Model. Mode "url" needs URL (an https address on cdnfw.withings.net) and Model,
// the name to keep it under. Mode "lookup" asks Withings as a real scale: a registered one (ScaleID),
// or one typed in with MAC, Secret, ModelCode, CurrentFirmware and ManufacturerID. CurrentFirmware 0
// means the registered scale's version. Mode "known" needs Model (the device) and Version of one known
// image; mode "known-all" asks for every known image that is not stored.
type YOWFirmwareFetch struct {
	Current         string `json:"current"`
	Mode            string `json:"mode"`
	Model           string `json:"model,omitempty"`
	URL             string `json:"url,omitempty"`
	ScaleID         int64  `json:"scaleId,omitempty"`
	MAC             string `json:"mac,omitempty"`
	Secret          string `json:"secret,omitempty"`
	ModelCode       string `json:"modelCode,omitempty"`
	CurrentFirmware int    `json:"currentFirmware,omitempty"`
	ManufacturerID  int    `json:"manufacturerId,omitempty"`
	Version         int    `json:"version,omitempty"`
}

// YOWFirmwareFetched says what became of a fetch. JobID is the download to follow in Jobs.
type YOWFirmwareFetched struct {
	Message string `json:"message"`
	JobID   string `json:"jobId"`
}

// YOWFirmwareDelete is the password that deletes an image.
type YOWFirmwareDelete struct {
	Current string `json:"current"`
}

// AdminYOWFirmware lists the stored images, the models and the latest downloads.
func (c *Client) AdminYOWFirmware(ctx context.Context) (AdminYOWFirmware, error) {
	var out AdminYOWFirmware
	err := c.Get(ctx, adminFirmware, &out)
	return out, err
}

// AdminYOWFirmwareDownload streams one image; the caller closes the body, and may pass on the
// response's Content-Type and Content-Disposition.
func (c *Client) AdminYOWFirmwareDownload(ctx context.Context, sha256 string) (*http.Response, error) {
	resp, err := c.Raw(ctx, http.MethodGet, adminFirmware+"/"+url.PathEscape(sha256), nil, nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= http.StatusBadRequest {
		defer func() { _ = resp.Body.Close() }()
		return nil, errorFrom(resp)
	}
	return resp, nil
}

// AdminYOWFirmwareFetch queues a download.
func (c *Client) AdminYOWFirmwareFetch(ctx context.Context, f YOWFirmwareFetch) (YOWFirmwareFetched, error) {
	var out YOWFirmwareFetched
	err := c.Post(ctx, adminFirmware+"/fetch", f, &out)
	return out, err
}

// AdminYOWFirmwareDelete removes one image.
func (c *Client) AdminYOWFirmwareDelete(ctx context.Context, sha256 string, f YOWFirmwareDelete) (AdminResult, error) {
	var out AdminResult
	_, err := c.Do(ctx, http.MethodDelete, adminFirmware+"/"+url.PathEscape(sha256), f, &out)
	return out, err
}
