package scaleapi

import (
	"encoding/json"
	"time"
)

// The provider and the kind of the capture job: the settings and people a scale had at Withings are
// read once, by a worker (pkg/yow/scale/capture). The provider's name is what
// "serve worker --providers" takes. The kind does not start with it, so the backend must not derive
// the provider from the kind.
const (
	ProviderCapture = "yow-capture"
	KindCapture     = "yow.capture"
)

// CapturePayload is what a lease of a yow.capture job gives the worker. Secret is the scale's device
// secret: it exists outside the database only inside this lease.
type CapturePayload struct {
	// ScaleID is our device id of the scale.
	ScaleID int64  `json:"scale_id"`
	MAC     string `json:"mac"`
	Secret  string `json:"secret"`
	// Model is our model name ("WBS06", "WBS04", "WS30", "WS50").
	Model string `json:"model"`
	// CurrentFW is the firmware version to report to Withings (CaptureFirmware).
	CurrentFW int `json:"current_fw"`
}

// CaptureFirmware is the stock firmware a capture reports to Withings, so that Withings treats the
// session as this device: 2231 for the WBS04, and 1181 for every other model.
//
// yow:mirror server/ts/withings_protocol.ts#captureWithingsSession
func CaptureFirmware(model string) int {
	if model == "WBS04" {
		return 2231
	}
	return 1181
}

// CaptureResult is what the worker read, as Withings sent it and not yet checked: the backend checks
// it with pkg/yow/scale/capturecheck before it stores anything. A member Withings did not send, or a
// display reply that could not be fetched, is left out.
type CaptureResult struct {
	// Ctp and Ind are "ctp" and "ind" of the session reply, and Users is its "sp.users".
	Ctp   json.RawMessage `json:"ctp,omitempty"`
	Ind   json.RawMessage `json:"ind,omitempty"`
	Users json.RawMessage `json:"users,omitempty"`
	// Screen and Summary are the whole replies ({"status":0,"body":...}) of /v2/screen and
	// /v2/summary.
	Screen     json.RawMessage `json:"screen,omitempty"`
	Summary    json.RawMessage `json:"summary,omitempty"`
	CapturedAt time.Time       `json:"captured_at"`
}
