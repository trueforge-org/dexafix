package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
)

// The setup bridge of the YOW scales. Each person pairs their own, one for each household: an owner
// of the household, or an administrator, who may also pair one for no household. The routes of a
// bridge say which in the query parameter household; 0 or none is no household.

const ownerBridge = "/bridge"

// householdQuery is the query parameter of the household of a bridge.
const householdQuery = "household"

// BridgeHousehold reads the household of a bridge from a query: 0 when none is named, and false for
// a value that is not one household.
func BridgeHousehold(q url.Values) (int64, bool) {
	all := q[householdQuery]
	if len(all) == 0 {
		return 0, true
	}
	id, err := strconv.ParseInt(all[0], 10, 64)
	return id, err == nil && id >= 0 && len(all) == 1
}

func bridgeQuery(household int64) string {
	return "?" + householdQuery + "=" + strconv.FormatInt(household, 10)
}

// BridgeInviteForm asks for an invitation of one's own bridge for a household; HouseholdID 0 (no
// household) is for administrators only. Current is the password.
type BridgeInviteForm struct {
	HouseholdID int64  `json:"household_id"`
	Current     string `json:"current,omitempty"`
	// Kind is the bridge program the invitation is for: "yow" (YOW's, also when empty) or "dexafix".
	Kind string `json:"kind,omitempty"`
	// Challenge, for a "dexafix" invitation only, binds it to the program that holds the verifier
	// (bridgeapi.Challenge): the DexaFix phone app.
	Challenge string `json:"challenge,omitempty"`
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

// YOWInvitation is what a person copies into the bridge, as it is. ExpiresAt is in Unix
// seconds.
type YOWInvitation struct {
	Version int `json:"version"`
	// Type is "dexafix" for the DexaFix bridge and left out for YOW's.
	Type      string `json:"type,omitempty"`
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
	// Enabled and Origin are the YOW settings the set-up needs: whether scales are accepted, and the
	// public origin a bridge and a scale connect to.
	Enabled bool   `json:"enabled"`
	Origin  string `json:"origin,omitempty"`
	// Paired are all the households the person has a bridge paired for, this one too.
	Paired []YOWPairedBridge `json:"paired,omitempty"`
}

// YOWPairedBridge says that the person has a bridge for a household. HouseholdID 0 is none.
type YOWPairedBridge struct {
	HouseholdID int64  `json:"householdId,omitempty"`
	Household   string `json:"household,omitempty"`
	Connected   bool   `json:"connected"`
}

// YOWCommandResult answers a command that was taken.
type YOWCommandResult struct {
	Accepted    bool   `json:"accepted"`
	ID          string `json:"id"`
	OperationID string `json:"operationId"`
}

// BridgeInvite makes a pairing invitation of one's own bridge (with step-up).
func (c *Client) BridgeInvite(ctx context.Context, f BridgeInviteForm) (YOWInvitation, error) {
	var out YOWInvitation
	err := c.Post(ctx, ownerBridge+"/invitations", f, &out)
	return out, err
}

// BridgeCommand sends a command to one's own bridge of a household: the envelope as the browser made
// it, with "current" (the password) for the commands that need it.
func (c *Client) BridgeCommand(ctx context.Context, household int64, command json.RawMessage) (YOWCommandResult, error) {
	var out YOWCommandResult
	err := c.Post(ctx, ownerBridge+"/commands"+bridgeQuery(household), command, &out)
	return out, err
}

// BridgeStatus returns the state of one's own pairing for a household.
func (c *Client) BridgeStatus(ctx context.Context, household int64) (YOWBridgeStatus, error) {
	var out YOWBridgeStatus
	err := c.Get(ctx, ownerBridge+"/status"+bridgeQuery(household), &out)
	return out, err
}

// BridgeRevoke ends one's own pairing for a household; not found when there is none.
func (c *Client) BridgeRevoke(ctx context.Context, household int64) error {
	return c.Post(ctx, ownerBridge+"/revoke"+bridgeQuery(household), nil, nil)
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

// BridgeSocket returns the handler that proxies the panel socket of one's own bridge of a household
// to the backend. The request must carry the visitor (WithRequest). direct is the backend's handler in the same
// process, which is called instead of the network; nil for a backend elsewhere.
func (c *Client) BridgeSocket(direct http.Handler, household int64) http.Handler {
	var rt http.RoundTripper = c.hc.Transport
	return socketproxy.Handler(socketproxy.Options{
		Base: c.base, Path: Prefix + ownerBridge + "/ui-socket", Transport: rt, Direct: direct,
		Prepare: func(in, out *http.Request) {
			out.URL.RawQuery = householdQuery + "=" + strconv.FormatInt(household, 10)
			c.visitor(out, requestOf(in.Context()))
		},
	})
}
