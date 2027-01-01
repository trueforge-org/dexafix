package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The bridge of a household owner (design sections 24.3, 24.4 and 24.9): each pairs their own, one
// for each household. An administrator may do everything an owner may, and more. The routes name no
// user: who asks is the session's. They name the household of the bridge (the invitation in its
// body, the others in the query), which is checked on every call; a bridge never names one.

const (
	ownerBridgePrefix   = apiclient.Prefix + "/bridge"
	ownerBridgeUISocket = ownerBridgePrefix + "/ui-socket"
	adminBridgesPath    = apiclient.Prefix + "/admin/yow/bridges"

	// bridgeNoticeEvery is how often the same command of one person is told to the other owners.
	bridgeNoticeEvery = 10 * time.Minute

	bridgeNotOwnerMsg   = "Only an owner of a household can use a setup bridge."
	bridgeAdminOnlyMsg  = "Only an administrator can send this command."
	bridgeUnknownMsg    = "Only an administrator can flash an unknown image."
	bridgeUnpinnedMsg   = "Only a patched release that DexaFix knows can be installed."
	bridgeServerHostMsg = "The server set on a scale must be the YOW public origin or a device host name: its host and http or https as it has."
)

// yowBridgeRoutes mounts the routes of the bridge of the pages: those of one's own, and the
// administrator's list of all of them.
func (s *Backend) yowBridgeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST "+ownerBridgePrefix+"/invitations", s.yowBridgeUser(s.yowOwnerInvite))
	mux.HandleFunc("POST "+ownerBridgePrefix+"/commands", s.yowBridgeOfHousehold(s.yowOwnerCommand))
	mux.HandleFunc("POST "+ownerBridgePrefix+"/revoke", s.yowBridgeOfHousehold(s.yowOwnerRevoke))
	mux.HandleFunc("GET "+ownerBridgePrefix+"/status", s.yowBridgeOfHousehold(s.yowBridgeStatus))
	mux.HandleFunc("GET "+ownerBridgePrefix+"/recipes", s.yowBridgeOfHousehold(s.yowBridgeRecipes))
	mux.HandleFunc("GET "+ownerBridgeUISocket, s.yowBridgeOfHousehold(s.yowOwnerUI))
	mux.HandleFunc("GET "+adminBridgesPath, s.internalAdmin(s.yowAdminBridges))
	mux.HandleFunc("POST "+adminBridgesPath+"/{helper}/revoke", s.internalAdmin(s.yowAdminBridgeRevoke))
}

// yowMayUseBridge reports whether a person is an administrator or owns a household.
func (s *Backend) yowMayUseBridge(ctx context.Context, u models.User) (bool, error) {
	if u.IsAdmin() {
		return true, nil
	}
	all, err := s.store.ListUserHouseholdMemberships(ctx, u.ID)
	if err != nil {
		return false, err
	}
	for _, m := range all {
		if m.Owner && m.State == models.HouseholdMemberActive {
			return true, nil
		}
	}
	return false, nil
}

// yowBridgeUser is the guard of the routes of one's own bridge: signed in, and an administrator or an
// owner of a household.
func (s *Backend) yowBridgeUser(h func(http.ResponseWriter, *http.Request, models.User)) http.HandlerFunc {
	return s.internalUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		ok, err := s.yowMayUseBridge(r.Context(), u)
		switch {
		case err != nil:
			internalError(w, err)
		case !ok:
			internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, bridgeNotOwnerMsg)
		default:
			h(w, r, u)
		}
	})
}

// yowBridgeOfHousehold is the guard of the routes of one bridge: yowBridgeUser, and the household of
// the query one the person may have a bridge for. A person who may not has any bridge they should no
// longer have ended here too.
func (s *Backend) yowBridgeOfHousehold(h func(http.ResponseWriter, *http.Request, models.User, int64)) http.HandlerFunc {
	return s.yowBridgeUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		household, ok := apiclient.BridgeHousehold(r.URL.Query())
		if !ok {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Invalid household")
			return
		}
		if !s.yowBridgeTarget(w, r, u, household) {
			if !u.IsAdmin() {
				s.yowDropBridge(r.Context(), u.ID)
			}
			return
		}
		h(w, r, u, household)
	})
}

// yowBridgeTarget checks the household of a bridge: one the person owns. An administrator may name
// any household, or none.
func (s *Backend) yowBridgeTarget(w http.ResponseWriter, r *http.Request, u models.User, householdID int64) bool {
	ctx := r.Context()
	if u.IsAdmin() {
		if householdID == 0 {
			return true
		}
		if _, err := s.store.GetHousehold(ctx, householdID); err != nil {
			internalError(w, err)
			return false
		}
		return true
	}
	m, err := s.activeMembership(ctx, householdID, u.ID)
	if err != nil {
		internalError(w, err) // a household of others does not exist for them
		return false
	}
	if !m.Owner {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, householdNotOwnerMsg)
		return false
	}
	return true
}

func (s *Backend) yowOwnerInvite(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.BridgeInviteForm
	if !internalDecode(w, r, &in) || !s.yowBridgeTarget(w, r, u, in.HouseholdID) || !s.recentCode(w, r, u) {
		return
	}
	s.yowInvite(w, r, u, in.HouseholdID)
}

// yowOriginServer reports whether a scale set to host and transport would reach the YOW public
// origin: its transport and its host name. The port may be left out (a scale has its own); a port
// that is named must be that of the origin. Only ASCII hosts: case folding
// takes some other letters for ASCII ones.
func yowOriginServer(origin, host, transport string) bool {
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" || transport != o.Scheme || strings.IndexFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
		return false
	}
	usual := map[string]string{"http": "80", "https": "443"}[o.Scheme]
	bare := func(h string) string { return strings.TrimSuffix(h, ":"+usual) }
	return strings.EqualFold(host, o.Hostname()) || strings.EqualFold(bare(host), bare(o.Host))
}

// yowDeviceServer reports whether a scale set to host and transport would reach one of the
// configured device host names (device_hosts): its host name, with the transport of the YOW public
// origin, since an owner cannot choose another. Only ASCII hosts, as in yowOriginServer.
func yowDeviceServer(deviceHosts map[string]string, origin, host, transport string) bool {
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" || transport != o.Scheme || strings.IndexFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
		return false
	}
	for _, h := range deviceHosts {
		if sameName(h, host) {
			return true
		}
	}
	return false
}

// yowOwnerRefusal says why an owner who is not an administrator may not send a command, or "". The
// rules protect an honest owner from a mistake; someone with a computer of their own can do anything
// to their own scale.
func yowOwnerRefusal(c bridgeproto.Command, origin string, deviceHosts map[string]string) string {
	var p struct{ Confirmation, SHA256, Host, Transport string }
	_ = json.Unmarshal(c.Parameters, &p) // validated by the parser
	switch {
	case c.Name == bridgeproto.CmdRevealSecret || strings.HasPrefix(c.Name, "artifact."):
		return bridgeAdminOnlyMsg
	case c.Name == bridgeproto.CmdFirmwareInstall && p.Confirmation == bridgeproto.FlashUnknown:
		return bridgeUnknownMsg
	case c.Name == bridgeproto.CmdFirmwareInstall:
		if _, _, kind, ok := firmwarePinned(p.SHA256); !ok || kind != yowstore.FirmwarePatched {
			return bridgeUnpinnedMsg
		}
	case c.Name == bridgeproto.CmdSetServer && !yowOriginServer(origin, p.Host, p.Transport) && !yowDeviceServer(deviceHosts, origin, p.Host, p.Transport):
		return bridgeServerHostMsg
	}
	return ""
}

// A Sleep mat always belongs to an owned household, even for an administrator.
func (s *Backend) yowSleepOwner(ctx context.Context, userID, householdID int64) bool {
	if householdID <= 0 || !s.cfg().yow.enabled || s.yowSleepHost(ctx) == "" {
		return false
	}
	m, err := s.activeMembership(ctx, householdID, userID)
	return err == nil && m.Owner
}

// Read the destination again at dispatch, never falling back to the scale origin.
func (s *Backend) yowSleepHost(ctx context.Context) string {
	enabled, err := s.settingValue(ctx, "wsm02_enabled")
	if err != nil || enabled != valueEnabled {
		return ""
	}
	host, err := s.settingValue(ctx, "wsm02_host")
	if err != nil {
		return ""
	}
	return host
}

func yowBridgeChangeID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := apiclient.BridgeChangeID(r.URL.Query())
	if !ok {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Invalid device")
	}
	return id, ok
}

func (s *Backend) yowOwnerCommand(w http.ResponseWriter, r *http.Request, u models.User, household int64) {
	if s.yowOff(w) {
		return
	}
	cmd, ok := yowReadCommand(w, r, u)
	if !ok {
		return
	}
	change, ok := yowBridgeChangeID(w, r)
	if !ok {
		return
	}
	if !u.IsAdmin() && change == 0 {
		if why := yowOwnerRefusal(cmd, s.cfg().yow.origin, s.cfg().yow.deviceHosts); why != "" {
			internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, why)
			return
		}
	}
	// A risky command, and every step of a transfer, asks for a recent code from someone with two-step
	// verification (design section 24.3).
	if (change != 0 || stepUpCommands[cmd.Name] || strings.HasPrefix(cmd.Name, "artifact.")) && !s.recentCode(w, r, u) {
		return
	}
	s.yowSendCommand(w, r, u, household, cmd, change)
}

// yowBridgeRecipes lists the recipes a set-up may choose: every recipe of every model, with its
// stock and patched version, its status and whether its image is stored.
func (s *Backend) yowBridgeRecipes(w http.ResponseWriter, r *http.Request, _ models.User, _ int64) {
	all, err := s.yow.stores.ListFirmware(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	stored := map[string]bool{}
	for _, f := range all {
		stored[f.SHA256] = true
	}
	out := apiclient.YOWBridgeRecipes{Recipes: []apiclient.YOWBridgeRecipe{}}
	for _, e := range yowRecipes().All() {
		label, code := e.Model, e.Model
		if p, ok := yowprofile.Lookup(e.Model); ok {
			label, code = p.Label, p.YOWKey
		}
		var setup bool
		if mat, ok := yowprofile.SleepFirmwareFor(e.Model); ok {
			if b, ok := mat.Build(int(e.Version)); ok && b.SHA256 == e.SHA256 {
				setup = b.Setup
			}
		}
		out.Recipes = append(out.Recipes, apiclient.YOWBridgeRecipe{Model: e.Model, Code: code, ModelLabel: label, Reference: e.Ref,
			Label: e.Label, Description: e.Description, StockVersion: int(e.StockVersion), Version: int(e.Version),
			ReleaseStatus: e.ReleaseStatus, Default: e.Default, Setup: setup, Stored: stored[e.SHA256]})
	}
	internalJSON(w, http.StatusOK, out)
}

// yowOwnerRevoke ends one's own pairing for a household.
func (s *Backend) yowOwnerRevoke(w http.ResponseWriter, r *http.Request, u models.User, household int64) {
	st, err := s.yow.bridge.Status(r.Context(), u.ID, household)
	switch {
	case err != nil:
		internalError(w, err)
	case st.HelperID == "":
		internalError(w, store.ErrNotFound)
	default:
		s.yowRevokeBridge(w, r, st.HelperID)
	}
}

// yowOwnerUI runs the socket of a person's panel for the bridge of a household.
func (s *Backend) yowOwnerUI(w http.ResponseWriter, r *http.Request, u models.User, household int64) {
	if !s.socketOrigin(r) {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "cross-origin request refused")
		return
	}
	if s.yowOff(w) {
		return
	}
	var token string
	if c, err := r.Cookie(sessionCookie); err == nil {
		token = c.Value
	}
	s.yow.bridge.ServeUI(w, r, u.ID, household, func(ctx context.Context) bool {
		// The session may be ended, or the right taken away, while the socket is open.
		now, err := s.sessions.UserBySession(ctx, hashToken(token))
		if err != nil || now.ID != u.ID {
			return false
		}
		ok, err := s.yowBridgeAllowed(ctx, now.ID, household)
		return err == nil && ok
	})
}

// yowAdminBridges lists every pairing that still counts: that it exists and no more, not what the
// bridge says.
func (s *Backend) yowAdminBridges(w http.ResponseWriter, r *http.Request, _ models.User) {
	ctx := r.Context()
	all, err := s.yow.stores.ListBridges(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	names, err := s.userNames(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	households, err := s.store.ListHouseholds(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	byID := map[int64]string{}
	for _, h := range households {
		byID[h.ID] = h.Name
	}
	out := apiclient.AdminYOWBridges{Bridges: []apiclient.AdminYOWBridge{}}
	for _, b := range all {
		if b.Revoked || !b.ExpiresAt.After(time.Now()) {
			continue
		}
		st, err := s.yow.bridge.Status(ctx, b.UserID, b.HouseholdID)
		if err != nil {
			internalError(w, err)
			return
		}
		x := apiclient.AdminYOWBridge{HelperID: b.HelperID, UserID: b.UserID, User: "user " + strconv.FormatInt(b.UserID, 10),
			HouseholdID: b.HouseholdID, Household: byID[b.HouseholdID], Connected: st.Connected, LastPing: unixOrZero(st.LastPing),
			CreatedAt: b.CreatedAt.Unix(), ExpiresAt: b.ExpiresAt.Unix()}
		if n, ok := names[b.UserID]; ok {
			x.User = userDisplayName(n)
		}
		out.Bridges = append(out.Bridges, x)
	}
	internalJSON(w, http.StatusOK, out)
}

func (s *Backend) yowAdminBridgeRevoke(w http.ResponseWriter, r *http.Request, _ models.User) {
	s.yowRevokeBridge(w, r, r.PathValue("helper"))
}

// ---- what the other owners are told ----

// yowTellCoOwners tells the other owners of a household what a person did with a setup bridge there.
func (s *Backend) yowTellCoOwners(ctx context.Context, householdID, actorID int64, kind string, text func(who, household string) string) {
	if householdID == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	u, err := s.store.GetUser(ctx, actorID)
	var h models.Household
	if err == nil {
		h, err = s.store.GetHousehold(ctx, householdID)
	}
	if err != nil {
		log.Warn().Err(err).Int64("household", householdID).Msg("could not tell the owners of a household")
		return
	}
	who := userDisplayName(u)
	if u.IsAdmin() {
		who = "An administrator"
	}
	s.tellOwners(ctx, householdID, actorID, kind, text(who, householdQuoted(h)))
}

func (s *Backend) yowTellPaired(ctx context.Context, userID, householdID int64) {
	s.yowTellCoOwners(ctx, householdID, userID, auditYowPair, func(who, household string) string {
		return who + " connected a setup bridge for " + household + "."
	})
}

// yowTellOfCommand tells of a command that changes what a scale runs or obeys, once in a while for
// the same one.
func (s *Backend) yowTellOfCommand(r *http.Request, u models.User, household int64, c bridgeproto.Command, change ...bool) {
	what := map[string]string{
		bridgeproto.CmdFirmwareInstall: "to install firmware on",
		bridgeproto.CmdSetServer:       "to change the server of",
		bridgeproto.CmdSleepInstall:    "to install firmware on",
		bridgeproto.CmdSleepSetServer:  "to change the server of",
	}[c.Name]
	if len(change) != 0 && change[0] && (c.Name == bridgeproto.CmdConnectWifi || c.Name == bridgeproto.CmdSleepWifiJoin) {
		what = "to change Wi-Fi on"
	}
	if what == "" {
		return
	}
	ctx := r.Context()
	var p struct{ SHA256, Host string }
	_ = json.Unmarshal(c.Parameters, &p) // validated by the parser
	_, first, err := s.reserve(ctx, yowEnroller{UserID: u.ID, IP: clientIP(r)}, auditYowTold,
		householdDetail(household)+" "+c.Name+" "+p.SHA256+p.Host,
		store.AuditCap{Since: time.Now().Add(-bridgeNoticeEvery), Max: 1, SameDetail: true})
	if err == nil && !first {
		return
	}
	device := "a scale"
	if bridgeproto.IsSleepCommand(c.Name) {
		device = "a Sleep mat"
	}
	s.yowTellCoOwners(ctx, household, u.ID, auditYowCommand, func(who, household string) string {
		return who + " asked their setup bridge " + what + " " + device + " of " + household + "."
	})
}

// ---- the loss of the right to a bridge ----

// yowRevokeBridges ends the pairings that are not revoked and that end picks. A failure does not
// keep the others.
func (s *Backend) yowRevokeBridges(ctx context.Context, end func(yowstore.Bridge) (bool, error)) error {
	all, err := s.yow.stores.ListBridges(ctx)
	for _, b := range all {
		if b.Revoked {
			continue
		}
		ends, e := end(b)
		if e == nil && ends {
			e = s.yow.bridge.Revoke(ctx, b.HelperID)
		}
		err = errors.Join(err, e)
	}
	return err
}

// yowDropBridge ends the pairings of a person who may not have them any more: after a demotion, a
// removal or leaving. Those of households where they still may stay. A failure is only logged: the
// bridge's next ping asks again.
func (s *Backend) yowDropBridge(ctx context.Context, userID int64) {
	if s.yow == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	err := s.yowRevokeBridges(ctx, func(b yowstore.Bridge) (bool, error) {
		if b.UserID != userID {
			return false, nil
		}
		ok, err := s.yowBridgeAllowed(ctx, userID, b.HouseholdID)
		return !ok, err
	})
	if err != nil {
		log.Warn().Err(err).Int64("user", userID).Msg("could not end the bridge pairings of a user")
	}
}

// yowEndUserPairings ends every pairing of a user, in every household, and the invitations that
// could still make one.
func (s *Backend) yowEndUserPairings(ctx context.Context, userID int64) error {
	if s.yow == nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	// The invitations go first, so that none of them makes a pairing after the list is read.
	return errors.Join(s.yow.stores.DeleteUserInvitations(ctx, userID),
		s.yowRevokeBridges(ctx, func(b yowstore.Bridge) (bool, error) { return b.UserID == userID, nil }))
}

// yowRevokeUserBridge ends every pairing of a deleted user.
func (s *Backend) yowRevokeUserBridge(ctx context.Context, userID int64) {
	if err := s.yowEndUserPairings(ctx, userID); err != nil {
		log.Warn().Err(err).Int64("user", userID).Msg("could not end the bridge pairings of a deleted user")
	}
}

// yowDropHouseholdBridges ends the pairings made for a deleted household, those of administrators
// too: nothing can be enrolled into it.
func (s *Backend) yowDropHouseholdBridges(ctx context.Context, householdID int64) {
	if s.yow == nil {
		return
	}
	err := s.yowRevokeBridges(context.WithoutCancel(ctx), func(b yowstore.Bridge) (bool, error) { return b.HouseholdID == householdID, nil })
	if err != nil {
		log.Warn().Err(err).Int64("household", householdID).Msg("could not end the bridge pairings of a household")
	}
}
