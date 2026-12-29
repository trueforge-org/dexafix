package matapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
)

// PathFirmware is the endpoint of the gateway's door for a mat's firmware image request
// (HEAD or GET /fw/<token> with an optional Range header).
const PathFirmware = yowapi.Prefix + "/wsm02/fw"

// maxFirmwareAnswer bounds what the client reads for a firmware image answer: the largest image
// as base64 plus the JSON framing.
const maxFirmwareAnswer = 2 << 20

// FirmwareRequest is one HEAD or GET of a mat for a firmware image path.
type FirmwareRequest struct {
	Method     string `json:"method"`
	Path       string `json:"path"`
	Range      string `json:"range,omitempty"`
	Host       string `json:"host"`
	ClientAddr string `json:"client_addr"`
}

// FirmwareResponse is the api's answer for the image route: the status, headers and body bytes.
type FirmwareResponse struct {
	Status int               `json:"status"`
	Header map[string]string `json:"header,omitempty"`
	Body   []byte            `json:"body,omitempty"`
}

// Firmware asks the api for a firmware image reply. requestID goes in HeaderRequestID.
func (c *Client) Firmware(ctx context.Context, requestID string, in FirmwareRequest) (FirmwareResponse, error) {
	var out FirmwareResponse
	body := bytes.NewReader(must.Value(json.Marshal(in)))                                                   // a DTO of this package always marshals
	req := must.Value(http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+PathFirmware, body)) // a fixed method and a checked URL
	req.Header.Set(yowapi.HeaderYow, c.secret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderRequestID, requestID)
	resp, err := c.hc.Do(req)
	if err != nil {
		return out, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxFirmwareAnswer)).Decode(&out); err != nil {
		return FirmwareResponse{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return out, nil
}
