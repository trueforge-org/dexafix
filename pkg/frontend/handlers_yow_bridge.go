package frontend

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
)

// The setup bridge of the YOW scales, as the setup wizard uses it: JSON calls, and one WebSocket
// that is proxied to the backend. The backend checks and decides everything.

// ownerBridgeSocketPath is the path of the panel's socket, for owners of a household (and
// administrators).
const ownerBridgeSocketPath = "/bridge/ui-socket"

// maxBridgeBody is the biggest command: a socket message and some room around it.
const maxBridgeBody = 72 << 10

// SetSocketHandler makes the sockets of the pages go to h, the internal API of a backend in this
// process: the in-process transport cannot carry an upgraded connection.
func (s *Frontend) SetSocketHandler(h http.Handler) { s.socketHandler = h }

func (s *Frontend) yowBridgeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /bridge/invitations", s.signedIn(s.bridgeInvite))
	mux.HandleFunc("POST /bridge/commands", s.signedIn(s.bridgeCommand))
	mux.HandleFunc("POST /bridge/revoke", s.signedIn(s.bridgeRevoke))
	mux.HandleFunc("GET /bridge/status", s.signedIn(s.bridgeStatus))
}

// signedIn sends a visitor who is not signed in to the start page. Who may do what is the backend's.
func (s *Frontend) signedIn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r) == nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		h(w, r)
	}
}

// ownerBridgeSocket is the chain of the panel socket of a household owner. The backend decides who
// may open it.
func (s *Frontend) ownerBridgeSocket() http.Handler {
	return s.socketChain(s.signedIn(func(w http.ResponseWriter, r *http.Request) {
		household, ok := bridgeHousehold(w, r)
		if !ok {
			return
		}
		s.api.BridgeSocket(s.socketHandler, household).ServeHTTP(w, r)
	}))
}

// programBridgeSocket passes the socket of the DexaFix bridge, a program on somebody's computer, on to
// the backend's public API: the process's own, or the upstream. It has no visitor: the backend checks
// the bridge's credential. The rate per address holds here, and a cap on the upgrades that wait for the
// backend's answer; an open socket holds no slot.
func (s *Frontend) programBridgeSocket() http.Handler {
	rate := &edge.Limiter{Rate: frontendRate, Burst: frontendBurst}
	waiting := &edge.Limiter{MaxInFlight: frontendMaxInFlight, MaxQueue: frontendMaxQueue, MaxWait: 2 * time.Second}
	pass := func(w http.ResponseWriter, r *http.Request) {
		if s.apiHandler != nil {
			s.apiHandler.ServeHTTP(w, r)
			return
		}
		s.apiUpstream.ServeHTTP(socketproxy.Closing(w), r)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !s.unlimited && !rate.Allow(edge.IPKey(r)):
			w.Header().Set("Retry-After", "2")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
		case s.unlimited:
			pass(w, r)
		default:
			release, ok := waiting.Acquire(r.Context())
			if !ok {
				w.Header().Set("Retry-After", "2")
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			done := sync.OnceFunc(release)
			defer done()
			pass(&upgrading{w, done}, r)
		}
	})
}

// upgrading calls upgraded when the connection is taken over for a socket.
type upgrading struct {
	http.ResponseWriter
	upgraded func()
}

// Unwrap lets http.ResponseController reach the rest of the writer.
func (u *upgrading) Unwrap() http.ResponseWriter { return u.ResponseWriter }

func (u *upgrading) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	u.upgraded()
	return http.NewResponseController(u.ResponseWriter).Hijack()
}

// socketChain is what comes before the panel socket. It skips the request limits, the compression and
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

// bridgeHousehold reads which household's bridge a call is about. The backend checks who may.
func bridgeHousehold(w http.ResponseWriter, r *http.Request) (int64, bool) {
	household, ok := apiclient.BridgeHousehold(r.URL.Query())
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request", "code": apiclient.CodeInvalid})
	}
	return household, ok
}

func bridgeBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBridgeBody))
	if err != nil || !json.Valid(raw) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request", "code": apiclient.CodeInvalid})
		return nil, false
	}
	return raw, true
}

func (s *Frontend) bridgeInvite(w http.ResponseWriter, r *http.Request) {
	raw, ok := bridgeBody(w, r)
	if !ok {
		return
	}
	var f apiclient.BridgeInviteForm
	_ = json.Unmarshal(raw, &f) // anything else names no household, which the backend refuses an owner
	inv, err := s.api.BridgeInvite(r.Context(), f)
	if err != nil {
		bridgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *Frontend) bridgeCommand(w http.ResponseWriter, r *http.Request) {
	household, ok := bridgeHousehold(w, r)
	if !ok {
		return
	}
	raw, ok := bridgeBody(w, r)
	if !ok {
		return
	}
	change, ok := bridgeChangeID(w, r)
	if !ok {
		return
	}
	res, err := s.api.BridgeCommand(r.Context(), household, raw, change)
	if err != nil {
		bridgeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, res)
}

// bridgeRevoke ends one's own pairing: the request names the household only.
func (s *Frontend) bridgeRevoke(w http.ResponseWriter, r *http.Request) {
	household, ok := bridgeHousehold(w, r)
	if !ok {
		return
	}
	if err := s.api.BridgeRevoke(r.Context(), household); err != nil {
		bridgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

func (s *Frontend) bridgeStatus(w http.ResponseWriter, r *http.Request) {
	household, ok := bridgeHousehold(w, r)
	if !ok {
		return
	}
	change, ok := bridgeChangeID(w, r)
	if !ok {
		return
	}
	st, err := s.api.BridgeStatus(r.Context(), household, change)
	if err != nil {
		bridgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func bridgeChangeID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := apiclient.BridgeChangeID(r.URL.Query())
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid device", "code": apiclient.CodeInvalid})
	}
	return id, ok
}
