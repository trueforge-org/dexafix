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
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// The bridge of a household owner (design sections 24.3, 24.4 and 24.9): each pairs their own, one
// for each household. An administrator may do everything an owner may, and more. The routes name no
// user: who asks is the session's. They name the household of the bridge (the invitation in its
// body, the others in the query), which is checked on every call; a bridge never names one.

const (
	ownerBridgePrefix   = apiclient.Prefix + "/bridge"
	ownerBridgeUISocket = ownerBridgePrefix + "/ui-socket"
	adminBridgesPath    = apiclient.Prefix + "/admin/yow/bridges"

	// bridgePairingProof is how long the check at pairing counts for someone without a password, whose
	// sign-in is too old for a whole set-up after ten minutes. It counts for the session that paired.
	bridgePairingProof = time.Hour
	// bridgeNoticeEvery is how often the same command of one person is told to the other owners.
	bridgeNoticeEvery = 10 * time.Minute

	bridgeNotOwnerMsg   = "Only an owner of a household can use a setup bridge."
	bridgeAdminOnlyMsg  = "Only an administrator can send this command."
	bridgeUnknownMsg    = "Only an administrator can flash an unknown image."
	bridgeUnpinnedMsg   = "Only a patched release that DexaFix knows can be installed."
	bridgeServerHostMsg = "The server set on a scale must be the YOW public origin: its host and http or https as it has."
)

// yowBridgeRoutes mounts the routes of the bridge of the pages: those of one's own, and the
// administrator's list of all of them.
func (s *Backend) yowBridgeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST "+ownerBridgePrefix+"/invitations", s.yowBridgeUser(s.yowOwnerInvite))
	mux.HandleFunc("POST "+ownerBridgePrefix+"/commands", s.yowBridgeOfHousehold(s.yowOwnerCommand))
	mux.HandleFunc("POST "+ownerBridgePrefix+"/revoke", s.yowBridgeOfHousehold(s.yowOwnerRevoke))
	mux.HandleFunc("GET "+ownerBridgePrefix+"/status", s.yowBridgeOfHousehold(s.yowBridgeStatus))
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
	if !internalDecode(w, r, &in) || !s.yowBridgeTarget(w, r, u, in.HouseholdID) || !s.stepUp(w, r, u, in.Current) {
		return
	}
	s.yowInvite(w, r, u, in.HouseholdID, in.Kind, in.Challenge)
}

// yowOriginServer reports whether a scale set to host and transport would reach the YOW public
// origin: its transport and its host name. The port may be left out (a scale has its own, and YOW's
// bridge refuses one); a port that is named must be that of the origin. Only ASCII hosts: case folding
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

// yowOwnerRefusal says why an owner who is not an administrator may not send a command, or "". The
// rules protect an honest owner from a mistake; someone with a computer of their own can do anything
// to their own scale.
func yowOwnerRefusal(c bridgeproto.Command, origin string) string {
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
	case c.Name == bridgeproto.CmdSetServer && !yowOriginServer(origin, p.Host, p.Transport):
		return bridgeServerHostMsg
	}
	return ""
}

// yowRiskyCommand reports whether a command of one's own bridge asks for the password again (design
// section 24.3).
func yowRiskyCommand(name string) bool {
	return stepUpCommands[name] || name == bridgeproto.CmdArtifactBegin
}

// yowCommandProof asks for what a risky command needs: a recent code from someone with two-step
// verification, and the password. Someone without a password was checked when they paired, which
// counts for an hour for that bridge and the session that paired it.
func (s *Backend) yowCommandProof(w http.ResponseWriter, r *http.Request, u models.User, household int64, current string) bool {
	ctx := r.Context()
	_, hasPassword, err := s.localPassword(ctx, u.ID)
	if err == nil && !hasPassword {
		var st bridgebackend.Status
		var need bool
		if st, err = s.yow.bridge.Status(ctx, u.ID, household); err == nil {
			need, err = s.needsSecondFactor(r, u)
		}
		// The pairing lasts a fixed time from the moment it was made, which its end tells.
		if err == nil && !need && st.SessionHash != "" && st.SessionHash == yowSessionHash(r) && time.Until(st.ExpiresAt) > bridgeproto.CredentialTTL-bridgePairingProof {
			return true
		}
	}
	if err != nil {
		internalError(w, err)
		return false
	}
	return s.stepUp(w, r, u, current)
}

func (s *Backend) yowOwnerCommand(w http.ResponseWriter, r *http.Request, u models.User, household int64) {
	if s.yowOff(w) {
		return
	}
	cmd, current, ok := yowReadCommand(w, r, u)
	if !ok {
		return
	}
	if !u.IsAdmin() {
		if why := yowOwnerRefusal(cmd, s.cfg().yow.origin); why != "" {
			internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, why)
			return
		}
	}
	switch {
	case yowRiskyCommand(cmd.Name):
		if !s.yowCommandProof(w, r, u, household, current) {
			return
		}
	case strings.HasPrefix(cmd.Name, "artifact."):
		// The rest of a transfer is many commands: a recent code from someone with two-step
		// verification, and not the password each time.
		if !s.recentCode(w, r, u) {
			return
		}
	}
	s.yowSendCommand(w, r, u, household, cmd)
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
func (s *Backend) yowTellOfCommand(r *http.Request, u models.User, household int64, c bridgeproto.Command) {
	what := map[string]string{
		bridgeproto.CmdFirmwareInstall: "to install firmware on",
		bridgeproto.CmdSetServer:       "to change the server of",
	}[c.Name]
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
	s.yowTellCoOwners(ctx, household, u.ID, auditYowCommand, func(who, household string) string {
		return who + " asked their setup bridge " + what + " a scale of " + household + "."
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

// yowEndUserPairings ends every pairing of a user, of both kinds of bridge and in every household,
// and the invitations that could still make one.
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
