package mainbackend

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The internal API, /internal/v1, is what the frontend calls. It is private to the deployment: only
// a caller that knows the service secret gets in, and it is not a supported interface for anything
// else (the public one is /api/v1).
//
// A request arrives with the visitor's cookies, address, host and scheme in X-Dexafix-* headers.
// After the service secret checked out, they are put back where the rest of the code looks for
// them, so session lookup, sealed state cookies, audit addresses and absolute URLs work exactly as
// they do for a browser talking to the server directly. Answers carry Set-Cookie headers like any
// handler, and the frontend relays them.
//
// The internal API ignores the Authorization header: personal access tokens and Basic credentials
// only work on /api/, as always.

// SetServiceSecrets sets the secrets the internal API accepts. The first is the one the frontend
// sends; the others are accepted so that a secret can be rotated without downtime.
func (s *Backend) SetServiceSecrets(secrets ...string) {
	var hashes [][32]byte
	for _, sec := range secrets {
		if sec = strings.TrimSpace(sec); sec != "" {
			hashes = append(hashes, sha256.Sum256([]byte(sec)))
		}
	}
	s.serviceSecrets = hashes
	if len(secrets) > 0 { // the first is the one the web process sends: both sign flash messages with it
		apiclient.SetFlashKey(strings.TrimSpace(secrets[0]))
	}
}

// InternalHandler returns the handler of the internal API.
func (s *Backend) InternalHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+apiclient.Prefix+"/healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET "+apiclient.Prefix+"/session", s.internalSession)
	mux.HandleFunc("GET "+apiclient.Prefix+"/frontend-config", s.internalFrontendConfig)
	mux.HandleFunc("POST "+apiclient.Prefix+"/service/diagnostics", s.internalServiceDiagnostics)
	s.internalRoutes(mux)
	mux.HandleFunc(apiclient.Prefix+"/", func(w http.ResponseWriter, r *http.Request) {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
	})
	var h http.Handler = s.withAuth(mux)
	if s.internalBudget != nil { // a separate backend: shed floods before any work is done
		h = s.internalBudget.Middleware(h)
	}
	pages := s.serviceAuth(s.visitorContext(h))
	workers := s.workerHandler()
	yow := s.yowHandler()
	// Three doors with three secrets: the workers' endpoints take the worker secret only, the
	// gateway's the yow secret only, everything else the frontend's service secret only.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, yowapi.Prefix+"/") {
			yow.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, workerapi.Prefix+"/") {
			workers.ServeHTTP(w, r)
			return
		}
		pages.ServeHTTP(w, r)
	})
}

// serviceAuth lets in only callers that present a service secret.
func (s *Backend) serviceAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A certificate made for another role does not open the web process's door.
		if !s.validServiceSecret(r.Header.Get(apiclient.HeaderService)) || !roleAllowed(r, mtls.RoleWeb) {
			internalFail(w, http.StatusUnauthorized, apiclient.CodeUnauthorized, "service authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// roleAllowed reports whether the client certificate of r may open the door of role: it names that
// role, or none (a set made without roles, or no TLS at all). Every door matches exactly, so a role
// added later cannot slip through the doors that only know the older ones.
func roleAllowed(r *http.Request, role string) bool {
	got := mtls.ClientRole(r)
	return got == "" || got == role
}

func (s *Backend) validServiceSecret(presented string) bool {
	return matchSecret(s.serviceSecrets, presented)
}

// visitorContext puts the visitor's request back into r: cookies, address, host and scheme.
func (s *Backend) visitorContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r2 := r.Clone(r.Context())
		r2.Header.Del("Cookie")
		if c := r.Header.Get(apiclient.HeaderCookie); c != "" {
			r2.Header.Set("Cookie", c)
		}
		r2.Header.Del(apiclient.HeaderCookie)
		if ip, err := netip.ParseAddr(r.Header.Get(apiclient.HeaderClientIP)); err == nil {
			r2.RemoteAddr = net.JoinHostPort(ip.Unmap().String(), "0")
		}
		if h := r.Header.Get(apiclient.HeaderHost); edge.ValidHost(h) {
			r2.Host = h
		}
		ctx := edge.WithSecure(r2.Context(), r.Header.Get(apiclient.HeaderSecure) == "1")
		if base := s.cfg().baseURL; base != nil {
			ctx = edge.WithBaseURL(ctx, base)
		}
		next.ServeHTTP(w, r2.WithContext(ctx))
	})
}

// ---- answering ----

// internalJSON answers with v as JSON. The value is encoded first: one that cannot be (a NaN, say)
// is a 500, not a 200 with an empty body that the caller cannot tell from success.
func internalJSON(w http.ResponseWriter, status int, v any) {
	var body []byte
	if v != nil {
		var err error
		if body, err = json.Marshal(v); err != nil {
			log.Error().Err(err).Msg("could not encode an answer")
			status = http.StatusInternalServerError
			body = []byte(`{"status":500,"code":"` + apiclient.CodeInternal + `","message":"the answer could not be encoded"}`)
		}
		body = append(body, '\n')
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(body)
}

// internalFail answers with an error the frontend shows as it is: message is fit for the person.
func internalFail(w http.ResponseWriter, status int, code, message string) {
	internalJSON(w, status, apiclient.Error{Status: status, Code: code, Message: message})
}

// internalRefuse answers a value that failed validation, naming its limits when it has them.
func internalRefuse(w http.ResponseWriter, err error) {
	e := apiclient.Error{Status: http.StatusBadRequest, Code: apiclient.CodeInvalid, Message: err.Error()}
	var out *rangeError
	if errors.As(err, &out) {
		e.MessageID = apiclient.MessageValueRange
		e.Args = []string{out.name, strconv.FormatFloat(out.lo, 'g', -1, 64), strconv.FormatFloat(out.hi, 'g', -1, 64)}
	}
	internalJSON(w, e.Status, e)
}

// usernameRule and usernameTaken are the messages for a username that is refused.
const (
	usernameRule  = "Please choose a username of 2-32 letters, digits, '.', '_' or '-'."
	usernameTaken = "That username is taken."
)

// internalError maps an error from the store or an importer to an answer.
func internalError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
	case errors.Is(err, store.ErrNotOwner): // the role was lost since the request began
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, householdNotOwnerMsg)
	case errors.Is(err, store.ErrExists):
		internalFail(w, http.StatusConflict, apiclient.CodeExists, err.Error())
	case errors.Is(err, store.ErrInvalid):
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, err.Error())
	case errors.Is(err, bodyapi.ErrUnavailable):
		log.Warn().Err(err).Msg("the body service is unavailable")
		internalFail(w, http.StatusServiceUnavailable, apiclient.CodeUnavailable, "the readings and scans are unavailable, try again shortly")
	case errors.Is(err, errBusy):
		internalFail(w, http.StatusServiceUnavailable, apiclient.CodeUnavailable, busyMessage)
	default:
		log.Error().Err(err).Msg("internal request failed")
		internalFail(w, http.StatusInternalServerError, apiclient.CodeInternal, "internal error")
	}
}

func internalDecode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(v); err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid request: "+err.Error())
		return false
	}
	return true
}

// internalUser allows a request to act only on the signed-in user's own data, like apiUser.
func (s *Backend) internalUser(h func(http.ResponseWriter, *http.Request, models.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			internalFail(w, http.StatusUnauthorized, apiclient.CodeUnauthorized, "sign in first")
			return
		}
		if id := r.PathValue("id"); id != "" && id != strconv.FormatInt(u.ID, 10) {
			internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
			return
		}
		h(w, r, *u)
	}
}

func (s *Backend) internalSession(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u == nil {
		internalFail(w, http.StatusUnauthorized, apiclient.CodeUnauthorized, "not signed in")
		return
	}
	internalJSON(w, http.StatusOK, apiclient.NewSessionUser(*u))
}

// internalRoutes registers the endpoints of the pages, one group per file.
func (s *Backend) internalRoutes(mux *http.ServeMux) {
	s.internalMeasureRoutes(mux)
	s.internalSeriesRoutes(mux)
	s.internalSignInRoutes(mux)
	s.internalSettingsRoutes(mux)
	s.internalSecurityRoutes(mux)
	s.internalTwoFactorRoutes(mux)
	s.internalPasskeyRoutes(mux)
	s.internalAdminRoutes(mux)
	s.internalEmailVerifyRoutes(mux)
	s.internalIntegrationRoutes(mux)
	s.internalAdminWorkerRoutes(mux)
	s.internalAdminWithingsModelRoutes(mux)
	s.internalStatusRoutes(mux)
	s.internalDeviceRoutes(mux)
	s.internalHouseholdRoutes(mux)
	s.internalSleepRoutes(mux)
	s.internalSleepLiveRoutes(mux)
	s.internalShareRoutes(mux)
	mux.HandleFunc("GET "+apiclient.Prefix+"/users/{id}/attention", s.internalUser(s.internalAttention))
}

// ---- the frontend side ----
