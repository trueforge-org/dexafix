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
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// PathLiveFrame is the endpoint of the gateway's door for one authenticated live frame.
const PathLiveFrame = yowapi.Prefix + "/wsm02/live"

// MaxLiveFrameRequest bounds one LiveFrame as JSON that the api accepts.
const MaxLiveFrameRequest = 8 << 10

// LiveFrame is one authenticated OTT1 frame the gateway accepted for a mat. Mat is the mat's MAC;
// Frame is the decoded frame; Missing counts sequence numbers lost before it; Rebooted says the
// mat's counters started again; At is the gateway's receive time in Unix milliseconds.
type LiveFrame struct {
	Mat      string        `json:"mat"`
	Frame    matlive.Frame `json:"frame"`
	Missing  uint32        `json:"missing,omitempty"`
	Rebooted bool          `json:"rebooted,omitempty"`
	At       int64         `json:"at,omitempty"`
}

// ControlOpSetCalibration is the UDP control packet operation that writes calibration limits
// (docs/developer/38-wsm02-extras-protocol.md, "Control packet").
const ControlOpSetCalibration uint8 = 4

// Control is one calibration control packet the gateway sends over UDP after a TLS check-in reply.
// The fields are the limits as validated by the api; the gateway encodes the packet with the mat's
// live key and the next control sequence number.
type Control struct {
	Mat           string `json:"mat,omitempty"`
	Op            uint8  `json:"op"`
	Entry         uint16 `json:"entry,omitempty"`
	Score         uint16 `json:"score,omitempty"`
	ExitTicks     uint8  `json:"exit_ticks,omitempty"`
	Enabled       bool   `json:"enabled,omitempty"`
	PartnerRatio  uint8  `json:"partner_ratio,omitempty"`
	PartnerWeight uint8  `json:"partner_weight,omitempty"`
}

// SendLiveFrame passes one accepted frame to the api, behind the yow secret.
func (c *Client) SendLiveFrame(ctx context.Context, in LiveFrame) error {
	body := bytes.NewReader(must.Value(json.Marshal(in))) // a DTO of this package always marshals
	req := must.Value(http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+PathLiveFrame, body))
	req.Header.Set(yowapi.HeaderYow, c.secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	return nil
}
