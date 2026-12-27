package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	dexafixbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
	"github.com/trueforge-org/dexafix/pkg/store"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	bridgerecord "github.com/trueforge-org/dexafix/pkg/yow/bridge/record"
)

// The mount of the YOW bridge (design sections 7, 8 and 21): who may call what. The protocol is
// bridgebackend's. The gateway's two routes are behind the yow secret, those of the pages behind the
// service secret and a signed-in person; neither secret opens the other's. The pages' routes, and what
// an owner of a household may do, are in yow_bridge_owner.go. The DexaFix bridge has two routes of its
// own on the public listener, behind its invitation and credential alone; a credential works on the
// door of its own kind only.

const (
	auditYowPair    = "yow.bridge.pair"
	auditYowCommand = "yow.bridge.command"
	auditYowRevoke  = "yow.bridge.revoke"
	auditYowTold    = "yow.bridge.notice"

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
	auditLabels[auditYowTold] = "Household owners told of a setup bridge change"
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
		Allowed: s.yowBridgeAllowed, Reserved: s.yowBridgeReserved, Paired: s.yowTellPaired, Firmware: yowFirmware{s},
		Audit: func(ctx context.Context, a bridgebackend.Actor, detail string) {
			s.yowActorAudit(ctx, a, auditYowCommand, detail)
		},
	})
}

// yowBridgeAllowed says whether a user may still have a bridge for a household: while YOW scales are
// on, an administrator, or an active owner of that household.
func (s *Backend) yowBridgeAllowed(ctx context.Context, userID, householdID int64) (bool, error) {
	if !s.cfg().yow.enabled {
		return false, nil
	}
	u, err := s.store.GetUser(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil || u.IsAdmin() {
		return err == nil, err
	}
	m, err := s.activeMembership(ctx, householdID, userID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil && m.Owner, err
}

// yowBridgeReserved keeps the last sockets of an instance for administrators.
func (s *Backend) yowBridgeReserved(ctx context.Context, userID int64) bool {
	u, err := s.store.GetUser(ctx, userID)
	return err == nil && u.IsAdmin()
}

// yowActorAudit records what a person did through the bridge, when the request that asked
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

// dexafixBridgeExchange serves the exchange of the DexaFix bridge on a public listener and passes
// everything else to next. The request's own Authorization is not looked at.
func (s *Backend) dexafixBridgeExchange(next http.Handler) http.Handler {
	if s.yow == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != dexafixbridge.PathExchange || r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bridgeproto.MaxExchangeBytes))
		if err != nil {
			bridgeRefuse(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		if !s.cfg().yow.enabled {
			bridgeRefuse(w, http.StatusNotFound, "not found")
			return
		}
		s.bridgeExchange(w, r, bridgerecord.KindDexaFix, clientIP(r), body)
	})
}

// dexafixBridgeSocket serves the socket of the DexaFix bridge on a public listener and passes
// everything else to next. It is in front of the load budget: the socket stays open, so it keeps no
// place there; the broker caps the sockets, and each address has a rate. What comes before the upgrade
// uses the database, so it takes a place of that budget and gives it back before the socket opens.
func (s *Backend) dexafixBridgeSocket(next http.Handler) http.Handler {
	if s.yow == nil {
		return next
	}
	rate := &edge.Limiter{Rate: publicRate, Burst: publicBurst}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != dexafixbridge.PathSocket || r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		switch {
		case !rate.Allow(edge.IPKey(r)):
			w.Header().Set("Retry-After", "2")
			bridgeRefuse(w, http.StatusTooManyRequests, bridgeproto.MsgTooManyAttempts)
		case !socketproxy.Upgrade(r):
			bridgeRefuse(w, http.StatusUpgradeRequired, "a WebSocket upgrade is required")
		case !s.cfg().yow.enabled:
			bridgeRefuse(w, http.StatusNotFound, "not found")
		default:
			release, ok := s.publicGate().Acquire(r.Context())
			if !ok {
				w.Header().Set("Retry-After", "2")
				bridgeRefuse(w, http.StatusServiceUnavailable, "service unavailable")
				return
			}
			admitted := sync.OnceFunc(release)
			defer admitted()
			s.bridgeSocket(w, r, bridgerecord.KindDexaFix, clientIP(r), r.Header.Get("Authorization"), admitted)
		}
	})
}

func bridgeRefuse(w http.ResponseWriter, status int, msg string) {
	internalJSON(w, status, bridgeproto.ErrorResponse{Error: msg})
}

func (s *Backend) yowBridgeExchange(w http.ResponseWriter, r *http.Request) {
	if !s.cfg().yow.enabled {
		bridgeRefuse(w, http.StatusNotFound, "not found")
		return
	}
	var in bridgeapi.ExchangeCall
	if err := decodeLimited(w, r, 2*bridgeproto.MaxExchangeBytes, &in); err != nil {
		bridgeRefuse(w, http.StatusBadRequest, "invalid request")
		return
	}
	s.bridgeExchange(w, r, bridgerecord.KindYOW, in.ClientAddr, in.Body)
}

// bridgeFailureKey counts the wrong invitations and credentials of a bridge's address, an IPv6 one by
// its /64. The audit record keeps the whole address.
func bridgeFailureKey(addr string) string { return "yowbridge:" + scalebackend.AddrKey(addr) }

// bridgeWrong answers a wrong invitation or credential of the bridge at addr. It is counted, and once
// the address used up its tries it is refused without being counted. It is asked only after the
// invitation or credential was looked at, so that wrong ones never keep a valid bridge behind the same
// address out; how often an address asks is bounded by the rates in front of these routes.
func (s *Backend) bridgeWrong(w http.ResponseWriter, r *http.Request, addr, msg string) {
	ctx, key := r.Context(), bridgeFailureKey(addr)
	if s.limiter.blockedWithin(ctx, key, maxBridgeFailures, bridgeFailureWindow) {
		bridgeRefuse(w, http.StatusTooManyRequests, bridgeproto.MsgTooManyAttempts)
		return
	}
	s.limiter.Fail(ctx, key)
	bridgeRefuse(w, http.StatusUnauthorized, msg)
}

// bridgeExchange trades an invitation of a bridge of kind for its credential, for the bridge at addr.
func (s *Backend) bridgeExchange(w http.ResponseWriter, r *http.Request, kind, addr string, body []byte) {
	ctx := r.Context()
	req, err := bridgeproto.ParseExchangeRequest(body)
	var out bridgeproto.ExchangeResponse
	if err == nil {
		out, err = s.yow.bridge.Exchange(ctx, req, kind)
	} else {
		err = bridgebackend.ErrBadInvitation
	}
	switch {
	case errors.Is(err, bridgebackend.ErrBadInvitation):
		s.bridgeWrong(w, r, addr, err.Error())
	case errors.Is(err, bridgebackend.ErrBusy):
		bridgeRefuse(w, http.StatusConflict, err.Error())
	case err != nil:
		log.Error().Err(err).Msg("bridge exchange")
		bridgeRefuse(w, http.StatusServiceUnavailable, "service unavailable")
	default:
		e := models.AuditEvent{Action: auditYowPair, Detail: "helper=" + out.HelperID, IP: addr}
		if err := s.store.AddAuditEvent(ctx, &e); err != nil {
			log.Error().Err(err).Msg("audit log write failed")
		}
		internalJSON(w, http.StatusOK, out)
	}
}

func (s *Backend) yowBridgeSocket(w http.ResponseWriter, r *http.Request) {
	if !s.cfg().yow.enabled {
		bridgeRefuse(w, http.StatusNotFound, "not found")
		return
	}
	s.bridgeSocket(w, r, bridgerecord.KindYOW, r.Header.Get(apiclient.HeaderClientIP), r.Header.Get(bridgeapi.HeaderBridge), func() {})
}

// bridgeSocket runs the socket of the bridge at addr whose Authorization header is authorization, on
// the door of kind. admitted is called once the socket is about to open.
func (s *Backend) bridgeSocket(w http.ResponseWriter, r *http.Request, kind, addr, authorization string, admitted func()) {
	ctx := r.Context()
	credential, ok := bridgeproto.BearerCredential(authorization)
	var br yowstore.Bridge
	err := yowstore.ErrNotFound
	if ok {
		br, err = s.yow.bridge.Authorize(ctx, credential)
	}
	if err == nil && br.Kind != kind {
		err = yowstore.ErrNotFound // the credential of another door is as good as none
	}
	switch {
	case errors.Is(err, yowstore.ErrNotFound):
		s.bridgeWrong(w, r, addr, "unauthorized")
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
	s.yow.bridge.ServeBridge(w, r, br, credential, run, admitted)
}

// The messages of an invitation for the DexaFix bridge that cannot be made.
const (
	msgBridgeKind      = "Choose a DexaFix bridge or a YOW bridge."
	msgBridgeChallenge = "The app's pairing request is not valid. Start again from the DexaFix app."
	msgBridgeBaseURL   = "The DexaFix bridge connects to DexaFix itself: set the public address (an https one) on the Admin page first."
)

// yowInvite answers with a new invitation of a person for a household (0: none), for a bridge of kind
// ("" is YOW's), with an optional challenge for one of ours. The caller checked who asks.
func (s *Backend) yowInvite(w http.ResponseWriter, r *http.Request, u models.User, householdID int64, kind, challenge string) {
	if kind == "" {
		kind = bridgerecord.KindYOW
	}
	if kind != bridgerecord.KindYOW && kind != bridgerecord.KindDexaFix {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msgBridgeKind)
		return
	}
	if challenge != "" && (kind != bridgerecord.KindDexaFix || !dexafixbridge.ValidChallenge(challenge)) {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msgBridgeChallenge)
		return
	}
	y := s.cfg().yow
	if !y.enabled || y.origin == "" {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Turn YOW scales on and set the YOW public origin first.")
		return
	}
	// YOW's bridge connects to the address the scales use, ours to the server's own.
	server, invitationType := y.origin, ""
	if kind == bridgerecord.KindDexaFix {
		base := s.cfg().baseURL
		if base == nil || (base.Scheme != "https" && !loopbackName(base.Hostname())) {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msgBridgeBaseURL)
			return
		}
		server, invitationType = base.String(), dexafixbridge.InvitationType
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
	inv, err := s.yow.bridge.Invite(r.Context(), u.ID, householdID, yowSessionHash(r), server, kind, challenge)
	if err != nil {
		if derr := s.store.DeleteAuditEvent(context.WithoutCancel(r.Context()), e.ID); derr != nil {
			log.Warn().Err(derr).Msg("could not take back the record of an invitation")
		}
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, apiclient.YOWInvitation{Version: inv.Version, Type: invitationType, Server: inv.Server, Token: inv.Token, ExpiresAt: inv.ExpiresAt})
}

// loopbackName reports whether host is this computer itself.
func loopbackName(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

// yowBrowserCommand reads the command of a browser: the password is taken out, and the time of
// device.set_time is put in here, from the zone the panel named or the person's own.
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
		_ = json.Unmarshal(m["parameters"], &p) // without a zone, the person's own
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

// yowOff refuses the calls of the bridge while YOW scales are turned off.
func (s *Backend) yowOff(w http.ResponseWriter) bool {
	if s.cfg().yow.enabled {
		return false
	}
	internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Turn YOW scales on first.")
	return true
}

// yowReadCommand reads the command of a request and the password beside it.
func yowReadCommand(w http.ResponseWriter, r *http.Request, u models.User) (bridgeproto.Command, string, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bridgeproto.MaxMessageBytes+4096))
	var cmd bridgeproto.Command
	var current string
	if err == nil {
		cmd, current, err = yowBrowserCommand(raw, u, time.Now())
	}
	if err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Invalid bridge command")
		return cmd, "", false
	}
	return cmd, current, true
}

// yowSessionHash is the hash of the session of a signed-in request.
func yowSessionHash(r *http.Request) string {
	var token string
	if c, err := r.Cookie(sessionCookie); err == nil {
		token = c.Value
	}
	return hashToken(token)
}

// yowSendCommand gives a command of a person to their bridge of a household and answers what became
// of it.
func (s *Backend) yowSendCommand(w http.ResponseWriter, r *http.Request, u models.User, household int64, cmd bridgeproto.Command) {
	err := s.yow.bridge.Command(r.Context(), bridgebackend.Actor{UserID: u.ID, Household: household, IP: clientIP(r)}, cmd)
	switch {
	case errors.Is(err, bridgebackend.ErrDisconnected), errors.Is(err, bridgebackend.ErrNoPanel), errors.Is(err, bridgebackend.ErrReused),
		errors.Is(err, bridgebackend.ErrTransferring):
		internalFail(w, http.StatusConflict, apiclient.CodeExists, err.Error())
	case errors.Is(err, bridgebackend.ErrPendingFull), errors.Is(err, bridgebackend.ErrRate), errors.Is(err, bridgebackend.ErrSlowBridge):
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, err.Error())
	case err != nil:
		internalError(w, err)
	default:
		s.yowTellOfCommand(r, u, household, cmd)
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

// yowBridgeState is the pairing of a person for a household as the pages see it, with the households
// they have a bridge paired for.
func (s *Backend) yowBridgeState(ctx context.Context, userID, householdID int64) (apiclient.YOWBridgeStatus, error) {
	st, err := s.yow.bridge.Status(ctx, userID, householdID)
	y := s.cfg().yow
	out := apiclient.YOWBridgeStatus{Enabled: y.enabled, Origin: y.origin, Connected: st.Connected, HelperID: st.HelperID, HouseholdID: st.HouseholdID, Run: st.Run,
		LastPing: unixOrZero(st.LastPing), ExpiresAt: unixOrZero(st.ExpiresAt)}
	if err != nil {
		return out, err
	}
	all, err := s.yow.stores.ListBridges(ctx)
	if err != nil {
		return out, err
	}
	now := time.Now()
	for _, b := range all {
		if b.UserID != userID || b.Revoked || !b.ExpiresAt.After(now) {
			continue
		}
		p := apiclient.YOWPairedBridge{HouseholdID: b.HouseholdID, Connected: b.Connected(now)}
		if b.HouseholdID != 0 {
			h, err := s.store.GetHousehold(ctx, b.HouseholdID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return out, err
			}
			p.Household = h.Name
		}
		out.Paired = append(out.Paired, p)
	}
	return out, nil
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func (s *Backend) yowBridgeStatus(w http.ResponseWriter, r *http.Request, u models.User, household int64) {
	st, err := s.yowBridgeState(r.Context(), u.ID, household)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, st)
}

// yowRevokeBridge ends the pairing with this id, for someone who may.
func (s *Backend) yowRevokeBridge(w http.ResponseWriter, r *http.Request, helperID string) {
	if err := s.yow.bridge.Revoke(r.Context(), helperID); err != nil {
		internalError(w, yowNotFound(err))
		return
	}
	s.audit(r, 0, auditYowRevoke, "helper="+helperID)
	internalJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}
