package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/rs/zerolog/log"

	sharedbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/store"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

var diagMAC = regexp.MustCompile(`^[0-9A-F]{12}$`)

// dexafixBridgeDiagnostic serves the read-only diagnostic route of the local scale diagnostic on
// a public listener: the paired bridge's own credential asks for the stored account key of an
// already-registered Sleep mat. It changes no credential, enrolment or registration and passes
// every other request on.
func (s *Backend) dexafixBridgeDiagnostic(next http.Handler) http.Handler {
	if s.yow == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != sharedbridge.PathSleepAccountKey || r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		if !s.cfg().yow.enabled {
			bridgeRefuse(w, http.StatusNotFound, "not found")
			return
		}
		s.bridgeSleepAccountKey(w, r, clientIP(r))
	})
}

// bridgeSleepAccountKey answers one mat's stored account key to a valid bridge pairing whose
// owner or administrator may act for the pairing's household. The key is never written to logs.
func (s *Backend) bridgeSleepAccountKey(w http.ResponseWriter, r *http.Request, addr string) {
	ctx := r.Context()
	edge.NoStore(w.Header())
	credential, ok := bridgeproto.BearerCredential(r.Header.Get("Authorization"))
	if !ok {
		s.bridgeWrong(w, r, addr, "unauthorized")
		return
	}
	br, err := s.yow.bridge.Authorize(ctx, credential)
	switch {
	case errors.Is(err, yowstore.ErrNotFound):
		s.bridgeWrong(w, r, addr, "unauthorized")
		return
	case err != nil:
		log.Error().Err(err).Msg("bridge diagnostic authorization")
		bridgeRefuse(w, http.StatusServiceUnavailable, "service unavailable")
		return
	}
	mac, ok := normalizeBridgeMAC(r.URL.Query().Get("mac"))
	if !ok {
		bridgeRefuse(w, http.StatusBadRequest, "invalid mac")
		return
	}
	allowed, err := s.yowBridgeAllowed(ctx, br.UserID, br.HouseholdID)
	if err != nil {
		log.Error().Err(err).Msg("bridge diagnostic household check")
		bridgeRefuse(w, http.StatusServiceUnavailable, "service unavailable")
		return
	}
	if !allowed {
		bridgeRefuse(w, http.StatusForbidden, "forbidden")
		return
	}
	key, err := s.bridgeSleepKey(ctx, br.UserID, br.HouseholdID, mac, addr)
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, matstore.ErrNotFound):
		bridgeRefuse(w, http.StatusNotFound, "not found")
		return
	case err != nil:
		log.Error().Err(err).Msg("bridge diagnostic mat key")
		bridgeRefuse(w, http.StatusServiceUnavailable, "service unavailable")
		return
	}
	if !validBridgeAccountKey(key) {
		bridgeRefuse(w, http.StatusNotFound, "not found")
		return
	}
	internalJSON(w, http.StatusOK, sharedbridge.SleepAccountKey{MAC: mac, Secret: key})
}

// bridgeSleepKey uses the same authorized household, enrolled device, model and MAC checks as the
// change flow, but reads the last confirmed key of a pending or active mat and never activates,
// creates or rotates anything.
func (s *Backend) bridgeSleepKey(ctx context.Context, userID, householdID int64, mac, addr string) (string, error) {
	if s.yow == nil || s.yow.mats == nil {
		return "", store.ErrNotFound
	}
	mat, err := s.yow.mats.DeviceByMAC(ctx, mac)
	if err != nil {
		return "", err
	}
	return s.yowDiagnosticKey(ctx, bridgebackend.Actor{UserID: userID, Household: householdID, ChangeID: mat.DeviceID, IP: addr}, mac)
}

func normalizeBridgeMAC(value string) (string, bool) {
	mac := strings.ToUpper(strings.NewReplacer(":", "", "-", "").Replace(strings.TrimSpace(value)))
	return mac, diagMAC.MatchString(mac)
}

func validBridgeAccountKey(key string) bool {
	if len(key) != 32 {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < '!' || key[i] > '~' {
			return false
		}
	}
	return true
}
