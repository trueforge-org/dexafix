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
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// The mount of the YOW bridge (design sections 7, 8 and 21): who may call what. The protocol is
// bridgebackend's. The pages' routes are behind the service secret and a signed-in person; what an
// owner of a household may do is in yow_bridge_owner.go. The gateway serves scales only. The DexaFix
// bridge has two routes of its own on the public listener, behind its invitation and credential
// alone.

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

// stepUpCommands change what a scale runs or obey, or reveal its secret: a recent two-step code
// (design section 21.3).
var stepUpCommands = map[string]bool{
	bridgeproto.CmdFirmwareInstall: true, bridgeproto.CmdSetServer: true,
	bridgeproto.CmdEnroll: true, bridgeproto.CmdRevealSecret: true,
	bridgeproto.CmdSleepInstall: true, bridgeproto.CmdSleepSetServer: true,
	bridgeproto.CmdSleepWifiJoin: true, bridgeproto.CmdSleepComplete: true, bridgeproto.CmdSleepEnroll: true,
}

// initYowBridge builds the broker; it runs with initYow.
func (s *Backend) initYowBridge() {
	s.yow.bridge = bridgebackend.New(bridgebackend.Config{
		Store: s.yow.stores, Relay: s.store, Enrol: s.yowBridgeEnrol, Observe: s.yowObserveScale, Timings: yowBridgeTimings,
		SleepOwner: s.yowSleepOwner, SleepHost: s.yowSleepHost, SleepBuild: sleepBuild,
		SleepEnrol: s.yowBridgeSleepEnrol, SleepAccount: s.yowBridgeSleepAccount, SleepComplete: s.yowBridgeSleepComplete,
		ChangeTarget: s.yowChangeTarget, ChangeKey: s.yowChangeKey,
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
		s.bridgeExchange(w, r, clientIP(r), body)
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
			s.bridgeSocket(w, r, clientIP(r), r.Header.Get("Authorization"), admitted)
		}
	})
}

func bridgeRefuse(w http.ResponseWriter, status int, msg string) {
	internalJSON(w, status, bridgeproto.ErrorResponse{Error: msg})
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

// bridgeExchange trades an invitation of a bridge for its credential, for the bridge at addr.
func (s *Backend) bridgeExchange(w http.ResponseWriter, r *http.Request, addr string, body []byte) {
	ctx := r.Context()
	req, err := bridgeproto.ParseExchangeRequest(body)
	var out bridgeproto.ExchangeResponse
	if err == nil {
		out, err = s.yow.bridge.Exchange(ctx, req)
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

// bridgeSocket runs the socket of the bridge at addr whose Authorization header is authorization.
// admitted is called once the socket is about to open.
func (s *Backend) bridgeSocket(w http.ResponseWriter, r *http.Request, addr, authorization string, admitted func()) {
	ctx := r.Context()
	credential, ok := bridgeproto.BearerCredential(authorization)
	var br yowstore.Bridge
	err := yowstore.ErrNotFound
	if ok {
		br, err = s.yow.bridge.Authorize(ctx, credential)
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

// msgBridgeBaseURL is the message of an invitation for the DexaFix bridge that cannot be made.
const msgBridgeBaseURL = "The DexaFix bridge connects to DexaFix itself: set the public address (an https one) on the Admin page first."

// yowInvite answers with a new invitation of a person for a household (0: none), for the DexaFix
// bridge. The caller checked who asks.
func (s *Backend) yowInvite(w http.ResponseWriter, r *http.Request, u models.User, householdID int64) {
	y := s.cfg().yow
	if !y.enabled || y.origin == "" {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Turn YOW scales on and set the YOW public origin first.")
		return
	}
	base := s.cfg().baseURL
	if base == nil || (base.Scheme != "https" && !loopbackName(base.Hostname())) {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msgBridgeBaseURL)
		return
	}
	server := base.String()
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
	inv, err := s.yow.bridge.Invite(r.Context(), u.ID, householdID, server)
	if err != nil {
		if derr := s.store.DeleteAuditEvent(context.WithoutCancel(r.Context()), e.ID); derr != nil {
			log.Warn().Err(derr).Msg("could not take back the record of an invitation")
		}
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, apiclient.YOWInvitation{Version: inv.Version, Type: dexafixbridge.InvitationType, Server: inv.Server, Token: inv.Token, ExpiresAt: inv.ExpiresAt})
}

// loopbackName reports whether host is this computer itself.
func loopbackName(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

// yowBrowserCommand reads the command of a browser: the time of
// device.set_time is put in here, from the zone the panel named or the person's own.
func yowBrowserCommand(raw []byte, u models.User, now time.Time) (cmd bridgeproto.Command, err error) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return cmd, bridgeproto.ErrNotJSON
	}
	var name string
	_ = json.Unmarshal(m["name"], &name) // checked by the parser
	// Confirmation belongs to the browser contract only, not the bridge wire format.
	if name == bridgeproto.CmdSleepInstall {
		var p map[string]json.RawMessage
		var word string
		if json.Unmarshal(m["parameters"], &p) != nil || json.Unmarshal(p["confirmation"], &word) != nil || word != bridgeproto.Flash {
			return cmd, bridgeproto.ErrInvalid
		}
		delete(p, "confirmation")
		m["parameters"], _ = json.Marshal(p)
	}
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
			return cmd, err
		}
		m["parameters"], _ = json.Marshal(map[string]int64{"utcSeconds": now.Unix(), "goff": int64(ctp.Goff), "dst": ctp.Dst, "ngoff": int64(ctp.Ngoff)})
	}
	raw, _ = json.Marshal(m) // decoded JSON
	return bridgeproto.ParseBrowserCommand(raw)
}

// yowOff refuses the calls of the bridge while YOW scales are turned off.
func (s *Backend) yowOff(w http.ResponseWriter) bool {
	if s.cfg().yow.enabled {
		return false
	}
	internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Turn YOW scales on first.")
	return true
}

// yowReadCommand reads the command of a request.
func yowReadCommand(w http.ResponseWriter, r *http.Request, u models.User) (bridgeproto.Command, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bridgeproto.MaxMessageBytes+4096))
	var cmd bridgeproto.Command
	if err == nil {
		cmd, err = yowBrowserCommand(raw, u, time.Now())
	}
	if err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Invalid bridge command")
		return cmd, false
	}
	return cmd, true
}

// yowSendCommand gives a command of a person to their bridge of a household and answers what became
// of it.
func (s *Backend) yowSendCommand(w http.ResponseWriter, r *http.Request, u models.User, household int64, cmd bridgeproto.Command, change ...int64) {
	a := bridgebackend.Actor{UserID: u.ID, Household: household, IP: clientIP(r)}
	if len(change) != 0 {
		a.ChangeID = change[0]
	}
	err := s.yow.bridge.Command(r.Context(), a, cmd)
	var refused bridgebackend.Refusal
	switch {
	case errors.Is(err, bridgebackend.ErrSleepDenied):
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, err.Error())
	case errors.As(err, &refused):
		internalFail(w, http.StatusConflict, apiclient.CodeExists, string(refused))
	case errors.Is(err, bridgebackend.ErrDisconnected), errors.Is(err, bridgebackend.ErrNoPanel), errors.Is(err, bridgebackend.ErrReused),
		errors.Is(err, bridgebackend.ErrTransferring), errors.Is(err, bridgebackend.ErrSleepBusy):
		internalFail(w, http.StatusConflict, apiclient.CodeExists, err.Error())
	case errors.Is(err, bridgebackend.ErrPendingFull), errors.Is(err, bridgebackend.ErrRate), errors.Is(err, bridgebackend.ErrSlowBridge):
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, err.Error())
	case err != nil:
		internalError(w, err)
	default:
		s.yowTellOfCommand(r, u, household, cmd, a.ChangeID != 0)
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
	matHost := s.yowSleepHost(ctx)
	out := apiclient.YOWBridgeStatus{Enabled: y.enabled, Origin: y.origin, Connected: st.Connected, HelperID: st.HelperID, HouseholdID: st.HouseholdID, Run: st.Run,
		LastPing: unixOrZero(st.LastPing), ExpiresAt: unixOrZero(st.ExpiresAt),
		WSM02Enabled: matHost != "", WSM02Host: matHost, DeviceHosts: y.deviceHosts}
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
	if matHost != "" && householdID != 0 && s.yow.mats != nil {
		out.Mats, err = s.yowBridgeMats(ctx, householdID)
	}
	return out, err
}

// yowBridgeMats are the Sleep mats of a household with their last check-in. The caller checked that
// the person may have a bridge for it.
func (s *Backend) yowBridgeMats(ctx context.Context, householdID int64) ([]apiclient.YOWBridgeMat, error) {
	devices, err := s.store.ListHouseholdDevices(ctx, householdID)
	if err != nil {
		return nil, err
	}
	mats, err := s.yow.mats.ListDevices(ctx) // without their secrets
	if err != nil {
		return nil, err
	}
	macs := map[int64]string{}
	for _, m := range mats {
		macs[m.DeviceID] = m.MAC
	}
	var out []apiclient.YOWBridgeMat
	for _, d := range devices {
		mac, ok := macs[d.ID]
		if !ok || !isSleepMat(d) {
			continue
		}
		m := apiclient.YOWBridgeMat{MAC: mac}
		if d.LastSeenAt != nil {
			m.LastSeen = d.LastSeenAt.Unix()
		}
		out = append(out, m)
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
	change, ok := yowBridgeChangeID(w, r)
	if !ok {
		return
	}
	var target *apiclient.YOWBridgeDevice
	if change != 0 {
		t, err := s.yowChangeDevice(r.Context(), bridgebackend.Actor{UserID: u.ID, Household: household, ChangeID: change})
		if err != nil {
			internalError(w, err)
			return
		}
		target = &t
	}
	st, err := s.yowBridgeState(r.Context(), u.ID, household)
	if err != nil {
		internalError(w, err)
		return
	}
	st.Change = target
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
