package apiclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
)

// The setup bridge of the YOW scales, on Admin -> Scales.

const yowBridge = "/admin/yow/bridge"

// YOWBridgeInviteForm asks for an invitation; Current is the administrator's password.
type YOWBridgeInviteForm struct {
	Current string `json:"current"`
}

// YOWInvitation is what the administrator copies into the bridge, as it is. ExpiresAt is in Unix
// seconds.
type YOWInvitation struct {
	Version   int    `json:"version"`
	Server    string `json:"server"`
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
}

// YOWBridgeStatus is the state of the pairing. HelperID is empty when there is none; times are in
// Unix seconds, 0 when not known.
type YOWBridgeStatus struct {
	Connected bool   `json:"connected"`
	HelperID  string `json:"helperId,omitempty"`
	Run       string `json:"run,omitempty"`
	LastPing  int64  `json:"lastPing,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
}

// YOWBridgeRevokeForm names the pairing to end.
type YOWBridgeRevokeForm struct {
	HelperID string `json:"helperId"`
}

// YOWCommandResult answers a command that was taken.
type YOWCommandResult struct {
	Accepted    bool   `json:"accepted"`
	ID          string `json:"id"`
	OperationID string `json:"operationId"`
}

// AdminYOWBridgeInvite makes a pairing invitation.
func (c *Client) AdminYOWBridgeInvite(ctx context.Context, f YOWBridgeInviteForm) (YOWInvitation, error) {
	var out YOWInvitation
	err := c.Post(ctx, yowBridge+"/invitations", f, &out)
	return out, err
}

// AdminYOWBridgeCommand sends a command: the envelope as the browser made it, with "current" (the
// password) for the commands that need it.
func (c *Client) AdminYOWBridgeCommand(ctx context.Context, command json.RawMessage) (YOWCommandResult, error) {
	var out YOWCommandResult
	err := c.Post(ctx, yowBridge+"/commands", command, &out)
	return out, err
}

// AdminYOWBridgeStatus returns the state of the pairing.
func (c *Client) AdminYOWBridgeStatus(ctx context.Context) (YOWBridgeStatus, error) {
	var out YOWBridgeStatus
	err := c.Get(ctx, yowBridge+"/status", &out)
	return out, err
}

// AdminYOWBridgeRevoke ends the pairing.
func (c *Client) AdminYOWBridgeRevoke(ctx context.Context, f YOWBridgeRevokeForm) error {
	return c.Post(ctx, yowBridge+"/revoke", f, nil)
}

// YOWBridgeSocket returns the handler that proxies the panel's socket to the backend. The request
// must carry the visitor (WithRequest). direct is the backend's handler in the same process, which
// is called instead of the network; nil for a backend elsewhere.
func (c *Client) YOWBridgeSocket(direct http.Handler) http.Handler {
	var rt http.RoundTripper = c.hc.Transport
	return socketproxy.Handler(socketproxy.Options{
		Base: c.base, Path: Prefix + yowBridge + "/ui-socket", Transport: rt, Direct: direct,
		Prepare: func(in, out *http.Request) {
			c.visitor(out, requestOf(in.Context()))
		},
	})
}
