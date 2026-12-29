package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/coder/websocket"
	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
	"github.com/trueforge-org/dexafix/pkg/store"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// The browser's live view of a Sleep mat (phase 10c/10d): a page with the state of the live
// stream, and a WebSocket that carries the in-process frames of the signed-in person's own mat.
// The wall of the page is not stored; the socket filters every frame by the person's active
// sleeper mappings, so frames of another household's mat never reach it. A socket holds one place
// in the bounded live sink, has a time limit and closes with the page or when the right ends.
// The live key and target never leave the server.

const (
	sleepLiveReadLimit = 1 << 10
)

// The clocks of the live view socket; tests shorten them.
var (
	sleepLiveMaxDuration  = 15 * time.Minute
	sleepLiveRecheck      = 30 * time.Second
	sleepLivePing         = 30 * time.Second
	sleepLiveWriteTimeout = 10 * time.Second
)

func (s *Backend) internalSleepLiveRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}/sleep"
	mux.HandleFunc("GET "+apiclient.Prefix+"/users/{id}/pages/sleep-live", s.internalUser(s.internalSleepLivePage))
	mux.HandleFunc("GET "+p+"/live/socket", s.internalUser(s.internalSleepLiveSocket))
}

// sleepLiveMats returns the MACs and labels of the mats the person may watch live: their active
// sleeper mapping names them on a mat that is enabled in an active household of theirs.
func (s *Backend) sleepLiveMats(ctx context.Context, userID int64) (map[string]string, error) {
	mats, err := s.yow.mats.ListDevices(ctx)
	if err != nil {
		return nil, s.yowSleepErr(err)
	}
	devices, err := s.store.ListSharedDevices(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]models.SharedDevice{}
	for _, d := range devices {
		byID[d.ID] = d
	}
	now := time.Now().UTC()
	out := map[string]string{}
	for _, m := range mats {
		d, ok := byID[m.DeviceID]
		if !ok || d.Kind != matbackend.DeviceKind || !d.Enabled || d.HouseholdID == 0 {
			continue
		}
		if _, err := s.activeMembership(ctx, d.HouseholdID, userID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return nil, err
		}
		rows, err := s.yow.mats.Sleepers(ctx, m.DeviceID)
		if err != nil {
			if errors.Is(err, matstore.ErrNotFound) {
				continue
			}
			return nil, s.yowSleepErr(err)
		}
		for _, row := range rows {
			if row.UserID == userID && !now.Before(row.ValidFrom) && (row.ValidUntil.IsZero() || now.Before(row.ValidUntil)) {
				out[m.MAC] = sleepDeviceLabel(d)
				break
			}
		}
	}
	return out, nil
}

func sleepLiveLabels(byMAC map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, label := range byMAC {
		if !seen[label] {
			seen[label] = true
			out = append(out, label)
		}
	}
	sort.Strings(out)
	return out
}

func (s *Backend) internalSleepLivePage(w http.ResponseWriter, r *http.Request, u models.User) {
	out := apiclient.SleepLivePage{}
	if s.yow == nil || s.yow.mats == nil {
		internalJSON(w, http.StatusOK, out)
		return
	}
	out.Available = true
	cfg, err := s.wsm02Config(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	out.Enabled = cfg.Enabled
	target, err := s.sleepLiveTargetValue(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	out.Configured = target != ""
	if !cfg.Enabled {
		internalJSON(w, http.StatusOK, out)
		return
	}
	allowed, err := s.sleepLiveMats(r.Context(), u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	out.Mats = sleepLiveLabels(allowed)
	internalJSON(w, http.StatusOK, out)
}

// sleepLiveSecure allows the live view over TLS, or on this computer itself for local use.
func sleepLiveSecure(r *http.Request) bool {
	return isSecure(r) || loopbackName(hostOf(r.Host))
}

func (s *Backend) sleepLiveSessionOK(ctx context.Context, token string, userID int64) bool {
	if token == "" {
		return false
	}
	u, err := s.sessions.UserBySession(ctx, hashToken(token))
	return err == nil && u.ID == userID
}

func sleepLiveFrameMessage(f matapi.LiveFrame, label string) apiclient.SleepLiveMessage {
	return apiclient.SleepLiveMessage{
		Type: apiclient.SleepLiveFrame, Label: label, At: f.At,
		InBed: f.Frame.Flags.InBed, HR2: f.Frame.HR2, DPNorm: f.Frame.DPNorm,
		PresenceScore: f.Frame.PForest, Missing: f.Missing, Rebooted: f.Rebooted,
	}
}

func clearSleepLiveDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
}

func (s *Backend) internalSleepLiveSocket(w http.ResponseWriter, r *http.Request, u models.User) {
	if s.yow == nil || s.yow.mats == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	cfg, err := s.wsm02Config(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	if !cfg.Enabled {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "Sleep mat traffic is off.")
		return
	}
	if !sleepLiveSecure(r) {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "The live view needs an HTTPS connection.")
		return
	}
	if !s.socketOrigin(r) {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "cross-origin request refused")
		return
	}
	if !socketproxy.Upgrade(r) {
		internalFail(w, http.StatusUpgradeRequired, apiclient.CodeInvalid, "a WebSocket upgrade is required")
		return
	}
	allowed, err := s.sleepLiveMats(r.Context(), u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if len(allowed) == 0 {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "No Sleep mat is mapped to you.")
		return
	}
	ch, stop := s.SubscribeSleepLive()
	if ch == nil {
		internalFail(w, http.StatusServiceUnavailable, apiclient.CodeUnavailable, "Too many live views are open; try again in a moment.")
		return
	}
	defer stop()
	clearSleepLiveDeadlines(w)
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(sleepLiveReadLimit)
	ctx := ws.CloseRead(r.Context())
	var token string
	if c, err := r.Cookie(sessionCookie); err == nil {
		token = c.Value
	}
	send := func(m apiclient.SleepLiveMessage) bool {
		raw, _ := json.Marshal(m) // a DTO of apiclient always marshals
		wctx, cancel := context.WithTimeout(ctx, sleepLiveWriteTimeout)
		defer cancel()
		return ws.Write(wctx, websocket.MessageText, raw) == nil
	}
	life := time.NewTimer(sleepLiveMaxDuration)
	defer life.Stop()
	recheck := time.NewTicker(sleepLiveRecheck)
	defer recheck.Stop()
	ping := time.NewTicker(sleepLivePing)
	defer ping.Stop()
	ready := apiclient.SleepLiveMessage{Type: apiclient.SleepLiveReady, Mats: sleepLiveLabels(allowed)}
	first := true
	for {
		var m apiclient.SleepLiveMessage
		if first {
			first = false
			m = ready
		} else {
			select {
			case <-ctx.Done():
				return
			case <-life.C:
				_ = ws.Close(websocket.StatusGoingAway, "Live view time limit reached")
				return
			case f := <-ch:
				label, ok := allowed[f.Mat]
				if !ok {
					continue
				}
				m = sleepLiveFrameMessage(f, label)
			case <-recheck.C:
				if !s.sleepLiveSessionOK(ctx, token, u.ID) {
					_ = ws.Close(websocket.StatusPolicyViolation, "Sign in again")
					return
				}
				next, err := s.sleepLiveMats(ctx, u.ID)
				if err != nil {
					log.Warn().Err(err).Msg("could not recheck the Sleep mat live view")
					_ = ws.Close(websocket.StatusInternalError, "Live view ended")
					return
				}
				allowed = next
				if len(allowed) == 0 {
					_ = ws.Close(websocket.StatusPolicyViolation, "No Sleep mat is mapped to you")
					return
				}
				continue
			case <-ping.C:
				pctx, cancel := context.WithTimeout(ctx, sleepLiveWriteTimeout)
				err := ws.Ping(pctx)
				cancel()
				if err != nil {
					return
				}
				continue
			}
		}
		if !send(m) {
			return
		}
	}
}
