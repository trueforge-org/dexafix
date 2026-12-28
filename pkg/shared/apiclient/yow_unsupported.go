package apiclient

import "context"

// YOWScaleUnsupportedCall is one aggregated pattern of a scale request this server does not support.
type YOWScaleUnsupportedCall struct {
	Verified        bool   `json:"verified"`
	Path            string `json:"path"`
	Action          string `json:"action"`
	Method          string `json:"method"`
	Status          int    `json:"status"`
	Transport       string `json:"transport"`
	Model           string `json:"model"`
	Firmware        int    `json:"firmware"`
	ClaimedModel    string `json:"claimed_model"`
	ClaimedFirmware int    `json:"claimed_firmware"`
	Detail          string `json:"detail"`
	FirstSeen       int64  `json:"first_seen"`
	LastSeen        int64  `json:"last_seen"`
	Count           int64  `json:"count"`
}

// YOWScaleUnsupportedCallsPage is the full list of unsupported call patterns and its settings.
type YOWScaleUnsupportedCallsPage struct {
	Rows              []YOWScaleUnsupportedCall `json:"rows"`
	ObserveCalls      bool                      `json:"observe_calls"`
	ObserveUnverified bool                      `json:"observe_unverified"`
}

// YOWScaleUnsupportedCallsForm saves the two observation switches.
type YOWScaleUnsupportedCallsForm struct {
	ObserveCalls      bool `json:"observe_calls"`
	ObserveUnverified bool `json:"observe_unverified"`
}

func (c *Client) AdminYOWScaleUnsupportedCalls(ctx context.Context) (YOWScaleUnsupportedCallsPage, error) {
	var out YOWScaleUnsupportedCallsPage
	err := c.Get(ctx, "/admin/yow/unsupported-calls", &out)
	return out, err
}

// AdminSaveYOWScaleUnsupportedCalls stores the two switches.
func (c *Client) AdminSaveYOWScaleUnsupportedCalls(ctx context.Context, f YOWScaleUnsupportedCallsForm) (AdminResult, error) {
	return c.adminDo(ctx, "POST", "/admin/yow/unsupported-calls/settings", f)
}

// AdminClearYOWScaleUnsupportedCalls deletes all observed patterns.
func (c *Client) AdminClearYOWScaleUnsupportedCalls(ctx context.Context) (AdminResult, error) {
	return c.adminDo(ctx, "POST", "/admin/yow/unsupported-calls/clear", nil)
}
