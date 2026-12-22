package frontend

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
)

// The setup bridge of the YOW scales, as the page of Admin -> Scales uses it: JSON calls, and one
// WebSocket that is proxied to the backend. The backend checks and decides everything.

// The paths of the panels' sockets: that of the administrator's page, and the one of the owners of a
// household (and administrators).
const (
	yowBridgeSocketPath   = "/admin/scales/bridge/ui-socket"
	ownerBridgeSocketPath = "/bridge/ui-socket"
)

// maxBridgeBody is the biggest command: a socket message and the password beside it.
const maxBridgeBody = 72 << 10

// SetSocketHandler makes the sockets of the pages go to h, the internal API of a backend in this
// process: the in-process transport cannot carry an upgraded connection.
func (s *Frontend) SetSocketHandler(h http.Handler) { s.socketHandler = h }

func (s *Frontend) yowBridgeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /admin/scales/bridge/invitations", s.admin(s.adminBridgeInvite))
	mux.HandleFunc("POST /admin/scales/bridge/commands", s.admin(s.adminBridgeCommand))
	mux.HandleFunc("POST /admin/scales/bridge/revoke", s.admin(s.adminBridgeRevoke))
	mux.HandleFunc("GET /admin/scales/bridge/status", s.admin(s.adminBridgeStatus))
}

// bridgeSocket is the chain of the administrator's panel socket.
func (s *Frontend) bridgeSocket() http.Handler {
	return s.socketChain(s.admin(func(w http.ResponseWriter, r *http.Request, _ models.User) {
		s.api.YOWBridgeSocket(s.socketHandler).ServeHTTP(w, r)
	}))
}

// ownerBridgeSocket is the chain of the panel socket of a household owner. The backend decides who
// may open it.
func (s *Frontend) ownerBridgeSocket() http.Handler {
	return s.socketChain(func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r) == nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		s.api.BridgeSocket(s.socketHandler).ServeHTTP(w, r)
	})
}

// socketChain is what comes before a panel socket. It skips the request limits, the compression and
// the body limit of the pages, which are for requests that end; the backend caps the sockets.
func (s *Frontend) socketChain(h http.HandlerFunc) http.Handler {
	guarded := s.withVisitor(s.frontAuth(h))
	// The rate per address still holds, before the api is asked who this is; no slot is held.
	rate := &edge.Limiter{Rate: frontendRate, Burst: frontendBurst}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.unlimited && !rate.Allow(edge.IPKey(r)) {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		if !socketproxy.Upgrade(r) {
			http.Error(w, "a WebSocket upgrade is required", http.StatusUpgradeRequired)
			return
		}
		if !s.sameOriginSocket(r) {
			http.Error(w, "cross-origin request refused", http.StatusForbidden)
			return
		}
		guarded.ServeHTTP(w, r)
	})
}

// sameOriginSocket requires the Origin a browser sends with a socket to be this site's.
func (s *Frontend) sameOriginSocket(r *http.Request) bool {
	o, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || o.Host == "" {
		return false
	}
	base := s.cfg().baseURL
	return strings.EqualFold(o.Host, r.Host) || (base != nil && strings.EqualFold(o.Host, base.Host))
}

// bridgeError answers a failed call as JSON.
func bridgeError(w http.ResponseWriter, err error) {
	var apiErr *apiclient.Error
	if errors.As(err, &apiErr) {
		writeJSON(w, apiErr.Status, map[string]string{"error": apiErr.Message, "code": apiErr.Code})
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "DexaFix is temporarily unavailable, try again in a moment", "code": apiclient.CodeUnavailable})
}

func bridgeBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBridgeBody))
	if err != nil || !json.Valid(raw) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request", "code": apiclient.CodeInvalid})
		return nil, false
	}
	return raw, true
}

func (s *Frontend) adminBridgeInvite(w http.ResponseWriter, r *http.Request, _ models.User) {
	raw, ok := bridgeBody(w, r)
	if !ok {
		return
	}
	var f apiclient.YOWBridgeInviteForm
	_ = json.Unmarshal(raw, &f) // anything else has no password, which the backend refuses
	inv, err := s.api.AdminYOWBridgeInvite(r.Context(), f)
	if err != nil {
		bridgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *Frontend) adminBridgeCommand(w http.ResponseWriter, r *http.Request, _ models.User) {
	raw, ok := bridgeBody(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminYOWBridgeCommand(r.Context(), raw)
	if err != nil {
		bridgeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, res)
}

func (s *Frontend) adminBridgeRevoke(w http.ResponseWriter, r *http.Request, _ models.User) {
	raw, ok := bridgeBody(w, r)
	if !ok {
		return
	}
	var f apiclient.YOWBridgeRevokeForm
	_ = json.Unmarshal(raw, &f) // an empty id is not found
	if err := s.api.AdminYOWBridgeRevoke(r.Context(), f); err != nil {
		bridgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

func (s *Frontend) adminBridgeStatus(w http.ResponseWriter, r *http.Request, _ models.User) {
	st, err := s.api.AdminYOWBridgeStatus(r.Context())
	if err != nil {
		bridgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}
