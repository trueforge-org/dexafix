package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// The mount of the YOW bridge (design sections 7, 8 and 21): who may call what. The protocol is
// bridgebackend's. The gateway's two routes are behind the yow secret, the administrator's behind
// the service secret and internalAdmin; neither secret opens the other's.

const (
	bridgeAdminPrefix = apiclient.Prefix + "/admin/yow/bridge"
	bridgeUISocket    = bridgeAdminPrefix + "/ui-socket"

	auditYowPair    = "yow.bridge.pair"
	auditYowCommand = "yow.bridge.command"
	auditYowRevoke  = "yow.bridge.revoke"

	// Wrong invitations and credentials of one address within 10 minutes.
	maxBridgeFailures   = 10
	bridgeFailureWindow = 10 * time.Minute
	// Invitations of one user within a day.
	maxBridgeInvitations = 10
)

// yowBridgeTimings are the broker's clocks; tests shorten them.
var yowBridgeTimings bridgebackend.Timings

func init() {
	auditLabels[auditYowPair] = "YOW bridge pairing"
	auditLabels[auditYowCommand] = "YOW bridge command"
	auditLabels[auditYowRevoke] = "YOW bridge revoked"
}

// stepUpCommands change what a scale runs or obey, or reveal its secret: the password again (design
// section 21.3).
var stepUpCommands = map[string]bool{
	bridgeproto.CmdFirmwareInstall: true, bridgeproto.CmdSetServer: true,
	bridgeproto.CmdEnroll: true, bridgeproto.CmdRevealSecret: true,
}

// initYowBridge builds the broker; it runs with initYow.
func (s *Backend) initYowBridge() {
	s.yow.bridge = bridgebackend.New(bridgebackend.Config{
		Store: s.yow.stores, Relay: s.store, Enrol: s.yowBridgeEnrol, Timings: yowBridgeTimings,
		Enabled: func() bool { return s.cfg().yow.enabled },
		Allowed: s.yowBridgeAllowed,
		Audit: func(ctx context.Context, a bridgebackend.Actor, detail string) {
			s.yowActorAudit(ctx, a, auditYowCommand, detail)
		},
	})
}

// yowBridgeAllowed says whether a user may still have a bridge: only administrators pair one so far.
func (s *Backend) yowBridgeAllowed(ctx context.Context, userID, _ int64) (bool, error) {
	u, err := s.store.GetUser(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil && u.IsAdmin(), err
}

// yowActorAudit records what an administrator did through the bridge, when the request that asked
// may be another one, or on another instance.
func (s *Backend) yowActorAudit(ctx context.Context, a bridgebackend.Actor, action, detail string) {
	e := models.AuditEvent{Action: action, Detail: detail, IP: a.IP, ActorID: &a.UserID}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.store.AddAuditEvent(ctx, &e); err != nil {
		log.Error().Err(err).Str("action", action).Msg("audit log write failed")
	}
}

// yowBridgeEnrol adds the scale the bridge enrolled, as a pasted record would be. A label or time
// zone that is not valid is left out.
func (s *Backend) yowBridgeEnrol(ctx context.Context, a bridgebackend.Actor, e bridgebackend.Enrolment) error {
	label, zone := strings.TrimSpace(e.Label), strings.TrimSpace(e.TimeZone)
	if !validScaleLabel(label) {
		label = ""
	}
	if !validZone(zone) {
		zone = ""
	}
	// The household is that of the pairing; what the person may do is asked again now.
	u, err := s.store.GetUser(ctx, a.UserID)
	if err != nil {
		return err
	}
	id, _, err := s.yowEnrol(ctx, yowEnroller{UserID: u.ID, HouseholdID: e.HouseholdID, Admin: u.IsAdmin(), IP: a.IP}, e.Record, label, zone)
	if err != nil {
		return err
	}
	s.yowActorAudit(ctx, a, auditYowEnroll, yowEnrolDetail(id, e.Record.Model.Name))
	return nil
}

// yowBridgeDoor mounts the gateway's routes of the bridge.
func (s *Backend) yowBridgeDoor(mux *http.ServeMux) {
	mux.HandleFunc("POST "+bridgeapi.PathExchange, s.yowBridgeExchange)
	mux.HandleFunc("GET "+bridgeapi.PathSocket, s.yowBridgeSocket)
}

func bridgeRefuse(w http.ResponseWriter, status int, msg string) {
	internalJSON(w, status, bridgeproto.ErrorResponse{Error: msg})
}

func (s *Backend) yowBridgeExchange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.cfg().yow.enabled {
		bridgeRefuse(w, http.StatusNotFound, "not found")
		return
	}
	var in bridgeapi.ExchangeCall
	if err := decodeLimited(w, r, 2*bridgeproto.MaxExchangeBytes, &in); err != nil {
		bridgeRefuse(w, http.StatusBadRequest, "invalid request")
		return
	}
	key := "yowbridge:" + in.ClientAddr
	if s.limiter.blockedWithin(ctx, key, maxBridgeFailures, bridgeFailureWindow) {
		bridgeRefuse(w, http.StatusTooManyRequests, bridgeproto.MsgTooManyAttempts)
		return
	}
	req, err := bridgeproto.ParseExchangeRequest(in.Body)
	var out bridgeproto.ExchangeResponse
	if err == nil {
		out, err = s.yow.bridge.Exchange(ctx, req)
	} else {
		err = bridgebackend.ErrBadInvitation
	}
	switch {
	case errors.Is(err, bridgebackend.ErrBadInvitation):
		s.limiter.Fail(ctx, key)
		bridgeRefuse(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, bridgebackend.ErrBusy):
		bridgeRefuse(w, http.StatusConflict, err.Error())
	case err != nil:
		log.Error().Err(err).Msg("bridge exchange")
		bridgeRefuse(w, http.StatusServiceUnavailable, "service unavailable")
	default:
		e := models.AuditEvent{Action: auditYowPair, Detail: "helper=" + out.HelperID, IP: in.ClientAddr}
		if err := s.store.AddAuditEvent(ctx, &e); err != nil {
			log.Error().Err(err).Msg("audit log write failed")
		}
		internalJSON(w, http.StatusOK, out)
	}
}

func (s *Backend) yowBridgeSocket(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.cfg().yow.enabled {
		bridgeRefuse(w, http.StatusNotFound, "not found")
		return
	}
	key := "yowbridge:" + r.Header.Get(apiclient.HeaderClientIP)
	if s.limiter.blockedWithin(ctx, key, maxBridgeFailures, bridgeFailureWindow) {
		bridgeRefuse(w, http.StatusTooManyRequests, bridgeproto.MsgTooManyAttempts)
		return
	}
	credential, ok := bridgeproto.BearerCredential(r.Header.Get(bridgeapi.HeaderBridge))
	var br yowstore.Bridge
	err := yowstore.ErrNotFound
	if ok {
		br, err = s.yow.bridge.Authorize(ctx, credential)
	}
	switch {
	case errors.Is(err, yowstore.ErrNotFound):
		s.limiter.Fail(ctx, key)
		bridgeRefuse(w, http.StatusUnauthorized, "unauthorized")
		return
	case err != nil:
		log.Error().Err(err).Msg("bridge socket")
		bridgeRefuse(w, http.StatusServiceUnavailable, "service unavailable")
		return
	}
	run, ok := bridgeproto.RunID(r.Header.Get(bridgeproto.HeaderRun))
	if !ok {
		bridgeRefuse(w, http.StatusBadRequest, "invalid run id")
		return
	}
	s.yow.bridge.ServeBridge(w, r, br, credential, run)
}

// yowBridgeRoutes mounts the administrator's routes of the bridge.
func (s *Backend) yowBridgeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST "+bridgeAdminPrefix+"/invitations", s.internalAdmin(s.yowBridgeInvite))
	mux.HandleFunc("POST "+bridgeAdminPrefix+"/commands", s.internalAdmin(s.yowBridgeCommand))
	mux.HandleFunc("GET "+bridgeUISocket, s.internalAdmin(s.yowBridgeUI))
	mux.HandleFunc("GET "+bridgeAdminPrefix+"/status", s.internalAdmin(s.yowBridgeStatus))
	mux.HandleFunc("POST "+bridgeAdminPrefix+"/revoke", s.internalAdmin(s.yowBridgeRevoke))
}

func (s *Backend) yowBridgeInvite(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.YOWBridgeInviteForm
	if !internalDecode(w, r, &in) || !s.internalConfirmPassword(w, r, u, in.Current) {
		return
	}
	y := s.cfg().yow
	if !y.enabled || y.origin == "" {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Turn YOW scales on and set the YOW public origin first.")
		return
	}
	// The record is the count of the day's invitations, on every instance; one that could not be made
	// is taken back.
	e := models.AuditEvent{ActorID: &u.ID, Action: auditYowPair, Detail: "invitation", IP: clientIP(r)}
	switch added, err := s.store.AddAuditEventCapped(r.Context(), &e,
		store.AuditCap{Max: maxBridgeInvitations, Since: time.Now().Add(-24 * time.Hour), SameDetail: true}); {
	case err != nil:
		internalError(w, err)
		return
	case !added:
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, "Too many invitations today; try again tomorrow.")
		return
	}
	// The household is 0 until households exist (design section 24).
	inv, err := s.yow.bridge.Invite(r.Context(), u.ID, 0, y.origin)
	if err != nil {
		if derr := s.store.DeleteAuditEvent(context.WithoutCancel(r.Context()), e.ID); derr != nil {
			log.Warn().Err(derr).Msg("could not take back the record of an invitation")
		}
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, apiclient.YOWInvitation{Version: inv.Version, Server: inv.Server, Token: inv.Token, ExpiresAt: inv.ExpiresAt})
}

// yowBrowserCommand reads the command of a browser: the password is taken out, and the time of
// device.set_time is put in here, from the zone the panel named or the administrator's.
func yowBrowserCommand(raw []byte, u models.User, now time.Time) (cmd bridgeproto.Command, current string, err error) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return cmd, "", bridgeproto.ErrNotJSON
	}
	if v, ok := m["current"]; ok {
		if json.Unmarshal(v, &current) != nil {
			return cmd, "", bridgeproto.ErrInvalid
		}
		delete(m, "current")
	}
	var name string
	_ = json.Unmarshal(m["name"], &name) // checked by the parser
	if name == bridgeproto.CmdSetTime {
		var p struct {
			TimeZone string `json:"timeZone"`
		}
		_ = json.Unmarshal(m["parameters"], &p) // without a zone, the administrator's
		zone := p.TimeZone
		if zone == "" {
			zone = u.Timezone
		}
		if zone == "" {
			zone = "UTC"
		}
		ctp, err := scaleproto.ZoneTriplet(zone, now.Unix())
		if err != nil {
			return cmd, "", err
		}
		m["parameters"], _ = json.Marshal(map[string]int64{"utcSeconds": now.Unix(), "goff": int64(ctp.Goff), "dst": ctp.Dst, "ngoff": int64(ctp.Ngoff)})
	}
	raw, _ = json.Marshal(m) // decoded JSON
	cmd, err = bridgeproto.ParseBrowserCommand(raw)
	return cmd, current, err
}

// yowOff refuses the administrator's calls while YOW scales are turned off.
func (s *Backend) yowOff(w http.ResponseWriter) bool {
	if s.cfg().yow.enabled {
		return false
	}
	internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Turn YOW scales on first.")
	return true
}

func (s *Backend) yowBridgeCommand(w http.ResponseWriter, r *http.Request, u models.User) {
	if s.yowOff(w) {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bridgeproto.MaxMessageBytes+4096))
	if err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Invalid bridge command")
		return
	}
	cmd, current, err := yowBrowserCommand(raw, u, time.Now())
	if err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Invalid bridge command")
		return
	}
	if stepUpCommands[cmd.Name] && !s.internalConfirmPassword(w, r, u, current) {
		return
	}
	err = s.yow.bridge.Command(r.Context(), bridgebackend.Actor{UserID: u.ID, IP: clientIP(r)}, cmd)
	switch {
	case errors.Is(err, bridgebackend.ErrDisconnected), errors.Is(err, bridgebackend.ErrNoPanel), errors.Is(err, bridgebackend.ErrReused):
		internalFail(w, http.StatusConflict, apiclient.CodeExists, err.Error())
	case errors.Is(err, bridgebackend.ErrPendingFull), errors.Is(err, bridgebackend.ErrRate):
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, err.Error())
	case err != nil:
		internalError(w, err)
	default:
		internalJSON(w, http.StatusAccepted, apiclient.YOWCommandResult{Accepted: true, ID: cmd.ID, OperationID: cmd.OperationID})
	}
}

// socketOrigin requires the Origin of the browser's socket to be the address the visitor used, or
// the base URL.
func (s *Backend) socketOrigin(r *http.Request) bool {
	o, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || o.Host == "" {
		return false
	}
	base := s.cfg().baseURL
	return strings.EqualFold(o.Host, r.Host) || (base != nil && strings.EqualFold(o.Host, base.Host))
}

func (s *Backend) yowBridgeUI(w http.ResponseWriter, r *http.Request, u models.User) {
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
	s.yow.bridge.ServeUI(w, r, u.ID, func(ctx context.Context) bool {
		// The session may be ended, or the role taken away, while the socket is open.
		now, err := s.sessions.UserBySession(ctx, hashToken(token))
		return err == nil && now.ID == u.ID && now.IsAdmin() && s.cfg().yow.enabled
	})
}

func (s *Backend) yowBridgeStatus(w http.ResponseWriter, r *http.Request, u models.User) {
	st, err := s.yow.bridge.Status(r.Context(), u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	unix := func(t time.Time) int64 {
		if t.IsZero() {
			return 0
		}
		return t.Unix()
	}
	internalJSON(w, http.StatusOK, apiclient.YOWBridgeStatus{Connected: st.Connected, HelperID: st.HelperID, Run: st.Run,
		LastPing: unix(st.LastPing), ExpiresAt: unix(st.ExpiresAt)})
}

func (s *Backend) yowBridgeRevoke(w http.ResponseWriter, r *http.Request, _ models.User) {
	var in apiclient.YOWBridgeRevokeForm
	if !internalDecode(w, r, &in) {
		return
	}
	if err := s.yow.bridge.Revoke(r.Context(), in.HelperID); err != nil {
		internalError(w, yowNotFound(err))
		return
	}
	s.audit(r, 0, auditYowRevoke, "helper="+in.HelperID)
	internalJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}
