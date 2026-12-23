package mainbackend

import (
	"crypto/sha256"
	"net/http"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
)

// The gateway's door, /internal/v1/yow. The YOW gateway (serve yow) is the process that faces the
// scales and the bridge; it has no database. Its secret, yow_secret, opens this door only, and the
// service and worker secrets do not open it (401), as the yow secret opens nothing else. It has its
// own load budget, so a flood of scale requests cannot starve the pages, the workers or the API.

const (
	yowMaxInFlight = 64
	yowMaxQueue    = 128
	yowRate        = 200
	yowBurst       = 400
)

// SetYowSecrets sets the secrets the gateway's door accepts; the first is the one the gateway sends
// and the others are accepted so that a secret can be rotated without downtime. Without any, the
// door refuses every call.
func (s *Backend) SetYowSecrets(secrets ...string) {
	var hashes [][32]byte
	for _, sec := range secrets {
		if sec = strings.TrimSpace(sec); sec != "" {
			hashes = append(hashes, sha256.Sum256([]byte(sec)))
		}
	}
	s.yowSecrets = hashes
}

func (s *Backend) yowAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !matchSecret(s.yowSecrets, r.Header.Get(yowapi.HeaderYow)) || !roleAllowed(r, mtls.RoleYow) {
			internalFail(w, http.StatusUnauthorized, apiclient.CodeUnauthorized, "gateway authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// yowHandler serves the gateway's endpoints.
func (s *Backend) yowHandler() http.Handler {
	p := yowapi.Prefix
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+p+"/ping", func(w http.ResponseWriter, r *http.Request) {
		internalJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	if s.yow != nil {
		s.yowMountRoutes(mux, p)
	}
	mux.HandleFunc(p+"/", func(w http.ResponseWriter, r *http.Request) {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
	})
	var h http.Handler = mux
	if s.yowBudget != nil {
		h = s.yowBudget.Middleware(h)
	}
	return s.yowAuth(h)
}

func newYowBudget() *edge.Limiter {
	// The bridge's socket stays open: it has a cap of its own and holds no slot of the budget.
	return &edge.Limiter{MaxInFlight: yowMaxInFlight, MaxQueue: yowMaxQueue, MaxWait: budgetMaxWait, Rate: yowRate, Burst: yowBurst,
		Skip: func(r *http.Request) bool { return r.URL.Path == yowapi.Prefix+"/bridge/socket" }}
}
