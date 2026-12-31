package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// The firmware store of the YOW scales (design sections 24.7 to 24.9). Every call is for an
// administrator with step-up.

const (
	adminFirmware = "/admin/yow/firmware"
	// MaxFirmwareFile is the largest stock image an administrator may upload by hand; it is the
	// store's own limit. MaxFirmwareForm leaves room for the multipart fields of the form.
	MaxFirmwareFile = 40 << 20
	MaxFirmwareForm = MaxFirmwareFile + 1<<20
)

// YOWFirmwareImage is a stored image. StoredAt is in Unix seconds; StoredBy is 0 for an image the
// server fetched or kept by itself. Verified says what its bytes were checked against: "pinned",
// "sha1" or "none".
type YOWFirmwareImage struct {
	SHA256    string `json:"sha256"`
	Model     string `json:"model"`
	Version   int    `json:"version,omitempty"`
	Kind      string `json:"kind"`   // "stock" or "patched"
	Origin    string `json:"origin"` // "recipe", "bridge", "lookup", "url", "catalogue", "patch", "custom" or "upload"
	Verified  string `json:"verified"`
	Size      int64  `json:"size"`
	SourceURL string `json:"sourceUrl,omitempty"`
	StoredAt  int64  `json:"storedAt"`
	StoredBy  int64  `json:"storedBy,omitempty"`
	User      string `json:"user,omitempty"`
	// Checkable says that the image's model has a recipe, so that it can be checked. Check is the
	// latest check, when one is in the job history.
	Checkable bool              `json:"checkable,omitempty"`
	Check     *YOWFirmwareCheck `json:"check,omitempty"`
	// Patcher names whose patch the builds of the image's model are, when that is not YOW.
	Patcher string `json:"patcher,omitempty"`
}

// YOWFirmwareCheck is the latest check of a stored image. State is the state of its job; Error says
// why a failed one failed. The other fields are what a succeeded check found: Classification is
// "known_release", "known_stock" or "custom". At is when it ended, or when it was asked, in Unix
// seconds.
type YOWFirmwareCheck struct {
	JobID          string `json:"jobId"`
	State          string `json:"state"`
	Error          string `json:"error,omitempty"`
	At             int64  `json:"at"`
	Version        uint32 `json:"version,omitempty"`
	Bootloader     uint32 `json:"bootloader,omitempty"`
	Classification string `json:"classification,omitempty"`
	ReleaseStatus  string `json:"releaseStatus,omitempty"`
}

// YOWFirmwareRecipe is one recipe, written by YOW, OpenThings or DexaFix, complete or derived.
// Reference names it within its model ("<stock version>/<id>"). Base is what it is built on:
// "stock" or the id of another recipe of the folder. ReleaseStatus is "released", "candidate" or
// "custom". Default says that it is the model's default, the recipe of its pinned release.
// StockStored and Stored say whether its stock image and its patched image are in the store.
type YOWFirmwareRecipe struct {
	Model         string `json:"model"`
	ModelLabel    string `json:"modelLabel,omitempty"`
	Reference     string `json:"reference"`
	Label         string `json:"label"`
	Description   string `json:"description,omitempty"`
	StockVersion  int    `json:"stockVersion"`
	Version       int    `json:"version"`
	ReleaseStatus string `json:"releaseStatus,omitempty"`
	Base          string `json:"base"`
	Default       bool   `json:"default,omitempty"`
	StockStored   bool   `json:"stockStored"`
	Stored        bool   `json:"stored"`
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
	// ReleaseStatus is YOW's mark of the patched release: "released", or for example "candidate"
	// (not yet tested on hardware).
	ReleaseStatus string `json:"releaseStatus,omitempty"`
	// RequiresClientCert says Withings asks this model for a TLS client certificate during a firmware
	// lookup; ClientCertSet says whether an administrator has supplied one (never the key itself).
	RequiresClientCert bool `json:"requiresClientCert,omitempty"`
	ClientCertSet      bool `json:"clientCertSet,omitempty"`
	// DeviceSet says an administrator saved the MAC address and secret of a scale of this model for
	// its lookup; MAC is that address (never the secret).
	DeviceSet bool   `json:"deviceSet,omitempty"`
	MAC       string `json:"mac,omitempty"`
}

// YOWFirmwareSleep is a sleep mat: its stock image and the pinned builds of Patcher's patch, the
// target first.
type YOWFirmwareSleep struct {
	Model        string             `json:"model"`
	Label        string             `json:"label"`
	Patcher      string             `json:"patcher"`
	StockVersion int                `json:"stockVersion"`
	StockStored  bool               `json:"stockStored"`
	Builds       []YOWFirmwareBuild `json:"builds"`
}

// YOWFirmwareBuild is one pinned build of a sleep mat. Target is the one the server builds by
// itself.
type YOWFirmwareBuild struct {
	Version int `json:"version"`
	// Recipe is what the patch route takes to build it.
	Recipe        string `json:"recipe"`
	Target        bool   `json:"target"`
	Stored        bool   `json:"stored"`
	ReleaseStatus string `json:"releaseStatus,omitempty"`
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

// YOWFirmwareJob is a download, a patch or a check, queued, running or ended. What is the model
// ("pinned"), the MAC address ("lookup"), a short hash of the address ("url"), the device and version
// ("known"), the model and for a DexaFix recipe its id ("patch") or the image's hash ("inspect").
type YOWFirmwareJob struct {
	ID        string `json:"id"`
	Mode      string `json:"mode"`
	What      string `json:"what"`
	State     string `json:"state"`
	Error     string `json:"error,omitempty"`
	CreatedAt int64  `json:"createdAt"`
}

// AdminYOWFirmware is what the firmware page shows. Days is how long an image is kept; 0 is without
// end. Recipes are every recipe, grouped on the page by model and stock version. Jobs are the
// latest first.
type AdminYOWFirmware struct {
	Days   int                `json:"days"`
	Images []YOWFirmwareImage `json:"images"`
	Models []YOWFirmwareModel `json:"models"`
	Known  []YOWFirmwareKnown `json:"known"`
	Jobs   []YOWFirmwareJob   `json:"jobs"`

	Recipes []YOWFirmwareRecipe `json:"recipes"`
	// Sleep are the sleep mats, which are not in Models.
	Sleep []YOWFirmwareSleep `json:"sleep"`
}

// YOWFirmwareFetch asks a worker for an image.
//
// Mode "pinned" needs Model. Mode "url" needs URL (an https address on cdnfw.withings.net) and Model,
// the name to keep it under. Mode "lookup" asks Withings as a real scale: a registered one (ScaleID),
// or one typed in with MAC, Secret, ModelCode, CurrentFirmware and ManufacturerID. CurrentFirmware 0
// means the registered scale's version. Mode "known" needs Model (the device) and Version of one known
// image; mode "known-all" asks for every known image that is not stored.
type YOWFirmwareFetch struct {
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

// YOWFirmwarePatch asks the patch worker for images. Mode
// "one" builds the image of Model and Recipe (a recipe's reference, empty for the model's default); mode
// "all" builds every missing image of every model whose stock image is stored.
type YOWFirmwarePatch struct {
	Mode   string `json:"mode"`
	Model  string `json:"model,omitempty"`
	Recipe string `json:"recipe,omitempty"`
}

// YOWFirmwareFetched says what became of a fetch, a patch or a check. JobID is the job to follow in
// Jobs; it is empty when there was nothing to do.
type YOWFirmwareFetched struct {
	Message string `json:"message"`
	JobID   string `json:"jobId"`
}

// YOWFirmwareClientCert sets the lookup settings an administrator supplies for one model's firmware
// lookup (see YOWFirmwareModel.RequiresClientCert): the TLS client certificate and private key (PEM),
// the MAC address and secret of a scale of that model, or both. The MAC and secret may be given
// without the certificate. No real scale's client identity ships with the server.
type YOWFirmwareClientCert struct {
	Model   string `json:"model"`
	CertPEM string `json:"certPem,omitempty"`
	KeyPEM  string `json:"keyPem,omitempty"`
	MAC     string `json:"mac,omitempty"`
	Secret  string `json:"secret,omitempty"`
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

// AdminYOWFirmwareUpload stores a firmware file that an administrator uploaded by hand as the
// stock image of a model and version. The bytes go in the body, not in JSON.
func (c *Client) AdminYOWFirmwareUpload(ctx context.Context, model string, version int, data []byte) (AdminResult, error) {
	var out AdminResult
	q := url.Values{"model": {model}, "version": {strconv.Itoa(version)}}.Encode()
	h := http.Header{"Content-Type": {"application/octet-stream"}}
	resp, err := c.Raw(ctx, http.MethodPost, adminFirmware+"/upload?"+q, bytes.NewReader(data), h)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return out, errorFrom(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, fmt.Errorf("backend answer: %w", err)
	}
	return out, nil
}

// AdminYOWFirmwareDelete removes one image.
func (c *Client) AdminYOWFirmwareDelete(ctx context.Context, sha256 string) (AdminResult, error) {
	var out AdminResult
	_, err := c.Do(ctx, http.MethodDelete, adminFirmware+"/"+url.PathEscape(sha256), nil, &out)
	return out, err
}

// AdminYOWFirmwarePatch queues the building of patched images.
func (c *Client) AdminYOWFirmwarePatch(ctx context.Context, p YOWFirmwarePatch) (YOWFirmwareFetched, error) {
	var out YOWFirmwareFetched
	err := c.Post(ctx, adminFirmware+"/patch", p, &out)
	return out, err
}

// AdminYOWFirmwareVerify queues the check of one stored image.
func (c *Client) AdminYOWFirmwareVerify(ctx context.Context, sha256 string) (YOWFirmwareFetched, error) {
	var out YOWFirmwareFetched
	err := c.Post(ctx, adminFirmware+"/"+url.PathEscape(sha256)+"/verify", nil, &out)
	return out, err
}

// AdminYOWFirmwareSetClientCert sets the client certificate and key of a model's firmware lookup.
func (c *Client) AdminYOWFirmwareSetClientCert(ctx context.Context, in YOWFirmwareClientCert) (AdminResult, error) {
	var out AdminResult
	err := c.Post(ctx, adminFirmware+"/client-cert", in, &out)
	return out, err
}

// AdminYOWFirmwareClearClientCert removes the client certificate of a model.
func (c *Client) AdminYOWFirmwareClearClientCert(ctx context.Context, model string) (AdminResult, error) {
	var out AdminResult
	_, err := c.Do(ctx, http.MethodDelete, adminFirmware+"/client-cert/"+url.PathEscape(model), nil, &out)
	return out, err
}
