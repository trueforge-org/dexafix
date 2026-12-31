package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// The overlay content library and the bindings of overlay plans to content digests. Plans come
// from the server's embedded catalog; content is uploaded, listed and deleted by an administrator.
// Every call is for an administrator with step-up.

const adminOverlays = "/admin/overlays"

// OverlayContentInfo describes one item of overlay content. UsedBy lists the plan ids of the
// overlays that bind it; content is deleted only while that list is empty. Source is "init" for a
// CA supplied by secrets init (with DeviceFolder naming its device folder) or "upload".
type OverlayContentInfo struct {
	SHA256       string   `json:"sha256"`
	MediaType    string   `json:"mediaType"`
	Size         int64    `json:"size"`
	Source       string   `json:"source"`
	DeviceFolder string   `json:"deviceFolder,omitempty"`
	UploadedAt   int64    `json:"uploadedAt"`
	UploadedBy   int64    `json:"uploadedBy,omitempty"`
	User         string   `json:"user,omitempty"`
	UsedBy       []string `json:"usedBy,omitempty"`
}

// OverlayRecipeRef is the recipe output a plan belongs to, as recorded on a plan or binding.
type OverlayRecipeRef struct {
	Model        string `json:"model"`
	StockVersion uint32 `json:"stockVersion"`
	ID           string `json:"id"`
	OutputSHA256 string `json:"outputSha256"`
}

// OverlayBinding is a stored binding of one plan version to one content digest. Current is true
// when its plan version, adapter and recipe reference match the plan in the current catalog;
// otherwise the binding records what the catalog said when it was made.
type OverlayBinding struct {
	PlanID        string           `json:"planId"`
	PlanVersion   int              `json:"planVersion"`
	Adapter       string           `json:"adapter"`
	Recipe        OverlayRecipeRef `json:"recipe"`
	ContentSHA256 string           `json:"contentSha256"`
	CreatedAt     int64            `json:"createdAt"`
	CreatedBy     int64            `json:"createdBy,omitempty"`
	User          string           `json:"user,omitempty"`
	Current       bool             `json:"current"`
}

// OverlayPlan is one plan of the embedded catalog and, when chosen, its binding. Compatible lists
// the content digests that the plan's adapter accepts without a firmware image. InitContent is the
// digest of the CA that secrets init supplies for this plan, when there is one; the page shows it
// preselected and lets the administrator switch the plan on or off.
type OverlayPlan struct {
	ID          string           `json:"id"`
	Version     int              `json:"version"`
	Adapter     string           `json:"adapter"`
	Recipe      OverlayRecipeRef `json:"recipe"`
	Compatible  []string         `json:"compatible"`
	InitContent string           `json:"initContent,omitempty"`
	Binding     *OverlayBinding  `json:"binding,omitempty"`
}

// AdminOverlays is what the Admin overlays page shows: the content library, the plans of the
// catalog with their bindings, and bindings whose plan is no longer in the current catalog.
type AdminOverlays struct {
	Contents []OverlayContentInfo `json:"contents"`
	Plans    []OverlayPlan        `json:"plans"`
	Stale    []OverlayBinding     `json:"stale"`
}

// OverlayContentUpload is the body of an upload: the bytes of one certificate, PEM or DER.
type OverlayContentUpload struct {
	Data []byte `json:"data"`
}

// OverlayBind chooses the content of one plan.
type OverlayBind struct {
	ContentSHA256 string `json:"contentSha256"`
}

// AdminOverlays lists the content library, the catalog plans and their bindings.
func (c *Client) AdminOverlays(ctx context.Context) (AdminOverlays, error) {
	var out AdminOverlays
	err := c.Get(ctx, adminOverlays, &out)
	return out, err
}

// AdminUploadOverlayContent adds one piece of content to the library.
func (c *Client) AdminUploadOverlayContent(ctx context.Context, data []byte) (AdminResult, error) {
	var out AdminResult
	err := c.Post(ctx, adminOverlays+"/content", OverlayContentUpload{Data: data}, &out)
	return out, err
}

// AdminDeleteOverlayContent removes unused content from the library.
func (c *Client) AdminDeleteOverlayContent(ctx context.Context, sha256 string) (AdminResult, error) {
	var out AdminResult
	_, err := c.Do(ctx, http.MethodDelete, adminOverlays+"/content/"+url.PathEscape(sha256), nil, &out)
	return out, err
}

// AdminBindOverlay binds a plan to one content digest.
func (c *Client) AdminBindOverlay(ctx context.Context, planID, contentSHA256 string) (AdminResult, error) {
	var out AdminResult
	_, err := c.Do(ctx, http.MethodPost, adminOverlays+"/plans/"+url.PathEscape(planID)+"/bind", OverlayBind{ContentSHA256: contentSHA256}, &out)
	return out, err
}

// AdminUnbindOverlay removes the overlay of a plan.
func (c *Client) AdminUnbindOverlay(ctx context.Context, planID string) (AdminResult, error) {
	var out AdminResult
	_, err := c.Do(ctx, http.MethodDelete, adminOverlays+"/plans/"+url.PathEscape(planID)+"/bind", nil, &out)
	return out, err
}
