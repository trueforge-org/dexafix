package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
)

// The setup bridge of the YOW scales. Each person pairs their own: an owner of a household, or an
// administrator. The Admin calls under /admin/yow/bridge are those of Admin -> Scales.

const (
	yowBridge   = "/admin/yow/bridge"
	ownerBridge = "/bridge"
)

// YOWBridgeInviteForm asks for an invitation; Current is the administrator's password.
type YOWBridgeInviteForm struct {
	Current string `json:"current"`
}

// BridgeInviteForm asks for an invitation of one's own bridge for a household; HouseholdID 0 (no
// household) is for administrators only. Current is the password.
type BridgeInviteForm struct {
	HouseholdID int64  `json:"household_id"`
	Current     string `json:"current,omitempty"`
}

// AdminYOWBridge is the pairing of somebody, as an administrator sees it: never what the bridge
// says. Times are in Unix seconds; LastPing is 0 unless it is connected.
type AdminYOWBridge struct {
	HelperID    string `json:"helperId"`
	UserID      int64  `json:"userId"`
	User        string `json:"user"`
	HouseholdID int64  `json:"householdId,omitempty"`
	Household   string `json:"household,omitempty"`
	Connected   bool   `json:"connected"`
	LastPing    int64  `json:"lastPing,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	ExpiresAt   int64  `json:"expiresAt"`
}

// AdminYOWBridges are all pairings.
type AdminYOWBridges struct {
	Bridges []AdminYOWBridge `json:"bridges"`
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
	// HouseholdID is the household of the pairing, 0 for none.
	HouseholdID int64  `json:"householdId,omitempty"`
	Run         string `json:"run,omitempty"`
	LastPing    int64  `json:"lastPing,omitempty"`
	ExpiresAt   int64  `json:"expiresAt,omitempty"`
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

// BridgeInvite makes a pairing invitation of one's own bridge (with step-up).
func (c *Client) BridgeInvite(ctx context.Context, f BridgeInviteForm) (YOWInvitation, error) {
	var out YOWInvitation
	err := c.Post(ctx, ownerBridge+"/invitations", f, &out)
	return out, err
}

// BridgeCommand sends a command to one's own bridge: the envelope as the browser made it, with
// "current" (the password) for the commands that need it.
func (c *Client) BridgeCommand(ctx context.Context, command json.RawMessage) (YOWCommandResult, error) {
	var out YOWCommandResult
	err := c.Post(ctx, ownerBridge+"/commands", command, &out)
	return out, err
}

// BridgeStatus returns the state of one's own pairing.
func (c *Client) BridgeStatus(ctx context.Context) (YOWBridgeStatus, error) {
	var out YOWBridgeStatus
	err := c.Get(ctx, ownerBridge+"/status", &out)
	return out, err
}

// BridgeRevoke ends one's own pairing; not found when there is none.
func (c *Client) BridgeRevoke(ctx context.Context) error {
	return c.Post(ctx, ownerBridge+"/revoke", nil, nil)
}

// AdminYOWBridges lists every pairing.
func (c *Client) AdminYOWBridges(ctx context.Context) (AdminYOWBridges, error) {
	var out AdminYOWBridges
	err := c.Get(ctx, "/admin/yow/bridges", &out)
	return out, err
}

// AdminRevokeYOWBridge ends the pairing of anybody.
func (c *Client) AdminRevokeYOWBridge(ctx context.Context, helperID string) error {
	return c.Post(ctx, "/admin/yow/bridges/"+url.PathEscape(helperID)+"/revoke", nil, nil)
}

// YOWBridgeSocket returns the handler that proxies the administrator's panel socket to the backend.
// The request must carry the visitor (WithRequest). direct is the backend's handler in the same
// process, which is called instead of the network; nil for a backend elsewhere.
func (c *Client) YOWBridgeSocket(direct http.Handler) http.Handler {
	return c.panelSocket(yowBridge, direct)
}

// BridgeSocket is YOWBridgeSocket for the panel of one's own bridge.
func (c *Client) BridgeSocket(direct http.Handler) http.Handler {
	return c.panelSocket(ownerBridge, direct)
}

func (c *Client) panelSocket(group string, direct http.Handler) http.Handler {
	var rt http.RoundTripper = c.hc.Transport
	return socketproxy.Handler(socketproxy.Options{
		Base: c.base, Path: Prefix + group + "/ui-socket", Transport: rt, Direct: direct,
		Prepare: func(in, out *http.Request) {
			c.visitor(out, requestOf(in.Context()))
		},
	})
}
