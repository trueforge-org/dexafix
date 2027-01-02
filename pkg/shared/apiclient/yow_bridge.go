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

// BridgeChangeID names the registered device selected in the change wizard; 0 means setup.
func BridgeChangeID(q url.Values) (int64, bool) {
	all := q["change"]
	if len(all) == 0 {
		return 0, true
	}
	id, err := strconv.ParseInt(all[0], 10, 64)
	return id, err == nil && id > 0 && len(all) == 1
}

func bridgeQuery(household int64, change ...int64) string {
	out := "?" + householdQuery + "=" + strconv.FormatInt(household, 10)
	if len(change) != 0 && change[0] != 0 {
		out += "&change=" + strconv.FormatInt(change[0], 10)
	}
	return out
}

// BridgeInviteForm asks for an invitation of one's own bridge for a household; HouseholdID 0 (no
// household) is for administrators only.
type BridgeInviteForm struct {
	HouseholdID int64 `json:"household_id"`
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
	// Type is always "dexafix", for the DexaFix bridge.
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
	// WSM02Enabled and WSM02Host are the Sleep mat settings the set-up needs: whether mats are
	// accepted, and the host name written into their owner target.
	WSM02Enabled bool   `json:"wsm02Enabled"`
	WSM02Host    string `json:"wsm02Host,omitempty"`
	// DeviceHosts are the configured host names per device model; a scale of a model with one is
	// pointed at its own host name.
	DeviceHosts map[string]string `json:"deviceHosts,omitempty"`
	// Paired are all the households the person has a bridge paired for, this one too.
	Paired []YOWPairedBridge `json:"paired,omitempty"`
	// Mats are the Sleep mats of the household, so that a set-up can see a mat check in; none while
	// Sleep mats are off or for no household.
	Mats   []YOWBridgeMat   `json:"mats,omitempty"`
	Change *YOWBridgeDevice `json:"change,omitempty"`
}

// YOWBridgeDevice is the public identity of the selected registered device, never its credentials.
type YOWBridgeDevice struct {
	Model     string `json:"model"`
	MAC       string `json:"mac"`
	Label     string `json:"label"`
	Transport string `json:"transport"`
}

// YOWBridgeMat is a Sleep mat of a household: its MAC as 12 upper-case hex digits and its last
// check-in in Unix seconds, 0 for never.
type YOWBridgeMat struct {
	MAC      string `json:"mac"`
	LastSeen int64  `json:"lastSeen"`
}

// YOWPairedBridge says that the person has a bridge for a household. HouseholdID 0 is none.
type YOWPairedBridge struct {
	HouseholdID int64  `json:"householdId,omitempty"`
	Household   string `json:"household,omitempty"`
	Connected   bool   `json:"connected"`
}

// YOWBridgeRecipe is one recipe a set-up may choose. Reference names it within its model ("<stock
// version>/<id>"); Default is the model's default, stored in the firmware store; Setup is the
// build the wizard preselects for a factory-reset Sleep mat. Status is the recipe's release status
// ("released", "candidate" or "custom").
type YOWBridgeRecipe struct {
	Model         string `json:"model"`
	Code          string `json:"code"` // YOW's model key, as the bridge reports it
	ModelLabel    string `json:"modelLabel,omitempty"`
	Reference     string `json:"reference"`
	Label         string `json:"label"`
	Description   string `json:"description,omitempty"`
	StockVersion  int    `json:"stockVersion"`
	Version       int    `json:"version"`
	ReleaseStatus string `json:"releaseStatus,omitempty"`
	Default       bool   `json:"default,omitempty"`
	Setup         bool   `json:"setup,omitempty"`
	Stored        bool   `json:"stored"`
}

// YOWBridgeRecipes are the recipes of every model, for the set-up wizard.
type YOWBridgeRecipes struct {
	Recipes []YOWBridgeRecipe `json:"recipes"`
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
// it.
func (c *Client) BridgeCommand(ctx context.Context, household int64, command json.RawMessage, change ...int64) (YOWCommandResult, error) {
	var out YOWCommandResult
	err := c.Post(ctx, ownerBridge+"/commands"+bridgeQuery(household, change...), command, &out)
	return out, err
}

// BridgeStatus returns the state of one's own pairing for a household.
func (c *Client) BridgeStatus(ctx context.Context, household int64, change ...int64) (YOWBridgeStatus, error) {
	var out YOWBridgeStatus
	err := c.Get(ctx, ownerBridge+"/status"+bridgeQuery(household, change...), &out)
	return out, err
}

// BridgeRecipes returns the recipes a set-up for a household's bridge may choose.
func (c *Client) BridgeRecipes(ctx context.Context, household int64) (YOWBridgeRecipes, error) {
	var out YOWBridgeRecipes
	err := c.Get(ctx, ownerBridge+"/recipes"+bridgeQuery(household), &out)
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
