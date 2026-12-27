package mainbackend

// The server side of the phone app: its sign-in (an authorization code with PKCE, RFC 8252), the
// token it gets, what that token may open, and the few routes only the app needs.

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
	"github.com/trueforge-org/dexafix/pkg/store"
)

const (
	appTokenPath = "/api/v1/app/token"
	sealAppCode  = "app-code"
	// appCodeTTL is how long the app has to exchange the code it was sent back with.
	appCodeTTL = time.Minute
	// maxAppTokenBody is far more than a code and a verifier need.
	maxAppTokenBody = 4 << 10

	appScopeRefused = "this token cannot do that"
	appCodeRefused  = "this sign-in code is not valid: start signing in again"
)

// appRoutes are the only routes of the public API an app token opens, as they are registered. A
// route that is not listed here is refused, so a new route is closed until somebody lists it.
var appRoutes = map[string]bool{
	"GET /api/v1/info":                               true,
	"GET /api/v1/me":                                 true,
	"DELETE /api/v1/app/token":                       true,
	"GET /api/v1/users/{id}/dexa-scans":              true,
	"POST /api/v1/users/{id}/dexa-scans":             true,
	"GET /api/v1/users/{id}/scale-readings":          true,
	"POST /api/v1/users/{id}/scale-readings":         true,
	"DELETE /api/v1/users/{id}/scale-readings/{rid}": true,
	"GET /api/v1/users/{id}/measurements":            true,
	"GET /api/v1/users/{id}/settings":                true,
	"PUT /api/v1/users/{id}/settings":                true,
	"GET /api/v1/users/{id}/estimates":               true,
}

// appMayCall reports whether a limited token may make this request: the route the mux would serve it
// with is one of appRoutes. Without a mux it may not.
func appMayCall(routes *http.ServeMux, r *http.Request) bool {
	if routes == nil {
		return false
	}
	_, pattern := routes.Handler(r)
	return appRoutes[pattern]
}

// tokenKey is where withAuth keeps the access token of a request that used one.
type tokenKey struct{}

// accessTokenOf is the access token the request was authenticated with, or nil.
func accessTokenOf(r *http.Request) *models.AccessToken {
	t, _ := r.Context().Value(tokenKey{}).(*models.AccessToken)
	return t
}

// limitedToken reports whether the request uses a token that does not open everything.
func limitedToken(r *http.Request) bool {
	t := accessTokenOf(r)
	return t != nil && t.Scope != ""
}

func appScopeForbidden(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, apiErrorJSON{Error: appScopeRefused})
}

// The answers of the app's routes. ios/fixtures holds an example of each, which a test keeps true.

type apiErrorJSON struct {
	Error string `json:"error"`
}

type appInfoJSON struct {
	Product  string   `json:"product"`
	API      int      `json:"api"`
	Features []string `json:"features"`
}

type meJSON struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	FirstName  string `json:"first_name"`
	LastName   string `json:"last_name"`
	Timezone   string `json:"timezone"`
	WeightUnit string `json:"weight_unit"`
	HeightUnit string `json:"height_unit"`
	Scope      string `json:"scope"`
}

type appTokenRequest struct {
	Code     string `json:"code"`
	Verifier string `json:"verifier"`
}

type appTokenJSON struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      meJSON    `json:"user"`
}

func meOf(u models.User, scope string) meJSON {
	if scope == "" {
		scope = "full"
	}
	return meJSON{ID: u.ID, Username: u.Username, FirstName: u.FirstName, LastName: u.LastName, Timezone: u.Location().String(),
		WeightUnit: string(units.ParseWeight(u.WeightUnit)), HeightUnit: string(units.ParseHeight(u.HeightUnit)), Scope: scope}
}

func (s *Backend) appRoutes(mux routeMux) {
	mux.HandleFunc("GET /api/v1/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, appInfoJSON{Product: "dexafix", API: 1, Features: []string{"app-sign-in", "apple-health"}})
	})
	mux.HandleFunc("GET /api/v1/me", func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			apiUnauthorized(w)
			return
		}
		scope := ""
		if t := accessTokenOf(r); t != nil {
			scope = t.Scope
		}
		writeJSON(w, http.StatusOK, meOf(*u, scope))
	})
	mux.HandleFunc("DELETE "+appTokenPath, func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			apiUnauthorized(w)
			return
		}
		t := accessTokenOf(r)
		if t == nil || t.Scope != models.ScopeApp { // only the app signs itself out here
			appScopeForbidden(w)
			return
		}
		if err := s.store.DeleteAccessToken(r.Context(), u.ID, t.ID); err != nil {
			apiError(w, err)
			return
		}
		s.audit(r, u.ID, auditTokenRevoked, models.ScopeApp)
		w.WriteHeader(http.StatusNoContent)
	})
	// Only readings that came from Apple Health: the app withdraws the samples that were removed
	// there. The body service deletes with the source as a condition.
	mux.HandleFunc("DELETE /api/v1/users/{id}/scale-readings/{rid}", s.apiUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		id, err := strconv.ParseInt(r.PathValue("rid"), 10, 64)
		if err != nil {
			apiError(w, store.ErrNotFound)
			return
		}
		if err := s.body.DeleteReadingFromSource(r.Context(), u, id, models.SourceAppleHealth); err != nil {
			apiError(w, err)
			return
		}
		s.audit(r, u.ID, auditReadingDeleted, models.SourceAppleHealth)
		s.pushStrengthLevelAfterScale(r.Context(), u)
		w.WriteHeader(http.StatusNoContent)
	}))
}

// appTokenExchange serves the exchange of a sign-in code for a token and passes everything else to
// next. It needs no sign-in, so it is in front of the authentication; the request's own
// Authorization is not looked at.
func (s *Backend) appTokenExchange(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != appTokenPath || r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		s.exchangeAppCode(w, r)
	})
}

// appCode is what a sign-in code carries, sealed.
type appCode struct {
	UID       int64  `json:"u"`
	Challenge string `json:"c"`
	Device    string `json:"d"`
	// Session is the hash of the session that approved. When that session is gone (the password was
	// changed or reset, the person signed out, the account was deleted) the code is worth nothing.
	Session string `json:"s"`
}

var verifierPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// pkceMatches is the S256 method of RFC 7636.
func pkceMatches(challenge, verifier string) bool {
	sum := sha256.Sum256([]byte(verifier))
	return verifierPattern.MatchString(verifier) &&
		subtle.ConstantTimeCompare([]byte(challenge), []byte(base64.RawURLEncoding.EncodeToString(sum[:]))) == 1
}

// appSessionLives reports whether the session that approved the code still exists.
func (s *Backend) appSessionLives(r *http.Request, c appCode) (bool, error) {
	sess, err := s.sessions.GetSession(r.Context(), c.Session)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil && sess.UserID == c.UID, err
}

func (s *Backend) exchangeAppCode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// Every attempt is counted before it is looked at, and forgotten when it succeeds.
	key := "app-token:" + ipKey(r)
	if !s.limiter.Attempt(ctx, key, maxIPFail) {
		writeJSON(w, http.StatusTooManyRequests, apiErrorJSON{Error: "too many attempts, try again later"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAppTokenBody)
	var in appTokenRequest
	if !decode(w, r, &in) {
		return
	}
	refuse := func() { writeJSON(w, http.StatusBadRequest, apiErrorJSON{Error: appCodeRefused}) }
	var c appCode
	nonce, expires, ok := s.openValue(sealAppCode, in.Code, &c)
	// The first try that opens a code spends it, whether or not it has the right verifier.
	if !ok || !s.nonces.use(ctx, nonce, expires) || !pkceMatches(c.Challenge, in.Verifier) {
		refuse()
		return
	}
	u, err := s.store.GetUser(ctx, c.UID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && u.IsProfile()) {
		refuse()
		return
	}
	if err != nil {
		apiError(w, err)
		return
	}
	if live, err := s.appSessionLives(r, c); err != nil {
		apiError(w, err)
		return
	} else if !live {
		refuse()
		return
	}
	token := tokenPrefix + randomHex(32)
	exp := time.Now().UTC().Truncate(time.Second).AddDate(1, 0, 0)
	t := models.AccessToken{UserID: u.ID, Name: c.Device, Prefix: token[:tokenPrefixShown], Hash: hashToken(token), Scope: models.ScopeApp, ExpiresAt: &exp}
	if err := s.store.CreateAccessToken(ctx, &t); err != nil {
		apiError(w, err)
		return
	}
	// A password change ends the sessions first and revokes the tokens after. Looking again now that
	// the token exists means one of the two takes it away, however they interleave.
	if live, err := s.appSessionLives(r, c); err != nil || !live {
		if derr := s.store.DeleteAccessToken(ctx, u.ID, t.ID); derr != nil && !errors.Is(derr, store.ErrNotFound) {
			err = errors.Join(err, derr)
		}
		if err != nil {
			apiError(w, err)
			return
		}
		refuse()
		return
	}
	s.limiter.Reset(ctx, key)
	s.auditAs(r, u.ID, u.ID, auditTokenCreated, t.Prefix+" "+models.ScopeApp)
	writeJSON(w, http.StatusOK, appTokenJSON{Token: token, ExpiresAt: exp, User: meOf(u, models.ScopeApp)})
}
