package bridgeproto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The routes of the bridge on the YOW listener and the header of its socket.
const (
	PathExchange = "/api/bridge/exchange"
	PathSocket   = "/api/bridge/socket"
	// HeaderRun carries a random identifier of one bridge process. It is not a credential: only a
	// socket with the same run may replace a live one, any other gets 409.
	HeaderRun = "X-YOW-Bridge-Run"
)

// How long an invitation and a pairing live, and the biggest exchange body.
const (
	InvitationTTL    = 10 * time.Minute
	CredentialTTL    = 7 * 24 * time.Hour
	MaxExchangeBytes = 4096
)

// The error texts of YOW's broker.
const (
	MsgBadInvitation   = "Invalid, expired, or already used invitation"
	MsgTooManyAttempts = "Too many attempts; try again later"
	MsgBridgeBusy      = "Disconnect the current bridge before replacing it"
	MsgBridgeConnected = "Bridge already connected"
)

// Invitation is what the administrator copies into the bridge. ExpiresAt is in Unix seconds.
type Invitation struct {
	Version   int    `json:"version"`
	Server    string `json:"server"`
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
}

// ExchangeRequest is the body of POST /api/bridge/exchange.
type ExchangeRequest struct {
	Token     string `json:"token"`
	AttemptID string `json:"attemptId"`
	// Verifier answers the challenge of an invitation that has one; only the DexaFix server makes
	// those. It is left out otherwise, as YOW's bridge does.
	Verifier string `json:"verifier,omitempty"`
}

// ExchangeResponse is its reply. ExpiresAt is in Unix seconds.
type ExchangeResponse struct {
	Credential string `json:"credential"`
	HelperID   string `json:"helperId"`
	ExpiresAt  int64  `json:"expiresAt"`
}

// ErrorResponse is the body of a refusal.
type ErrorResponse struct {
	Error string `json:"error"`
}

var tokenRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

// ValidToken reports whether s has the shape of an invitation token or a credential.
func ValidToken(s string) bool { return tokenRE.MatchString(s) }

// ParseExchangeRequest reads and checks the body of an exchange; other members are ignored.
func ParseExchangeRequest(raw []byte) (ExchangeRequest, error) {
	bad := fmt.Errorf("%w: exchange request", ErrInvalid)
	if len(raw) > MaxExchangeBytes {
		return ExchangeRequest{}, bad
	}
	m, err := decodeObject(raw)
	if err != nil {
		return ExchangeRequest{}, bad
	}
	var r ExchangeRequest
	r.Token, _ = jsonString(m["token"])
	r.AttemptID, _ = jsonString(m["attemptId"])
	r.Verifier, _ = jsonString(m["verifier"]) // one that is no text is none
	if !ValidToken(r.Token) || !ValidID(r.AttemptID) {
		return ExchangeRequest{}, bad
	}
	return r, nil
}

// NewToken returns a new invitation token.
func NewToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // cannot fail
	return hex.EncodeToString(b)
}

// Hash is the form in which a token or credential is stored.
func Hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// DeriveCredential is the credential of an invitation and attempt. It is deterministic, so that a
// bridge whose reply was lost can repeat the same attempt without the server keeping the credential.
//
// yow:mirror server/ts/bridge.ts#exchange
func DeriveCredential(token, attemptID string) string {
	return Hash("yow-bridge-v1:" + token + ":" + attemptID)
}

// DeriveBoundCredential is the credential when a verifier was shown: a repeated exchange gets the
// same one only with the same verifier. challenge is that of the verifier.
func DeriveBoundCredential(token, attemptID, challenge string) string {
	return Hash("dexafix-bridge-bound-v1:" + token + ":" + challenge + ":" + attemptID)
}

// BearerCredential takes the credential from the Authorization header.
func BearerCredential(header string) (string, bool) {
	s, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || !ValidToken(s) {
		return "", false
	}
	return s, true
}

// RunID checks the value of HeaderRun.
//
// yow:mirror server/ts/bridge.ts#bridgeRunId
func RunID(header string) (string, bool) {
	if !ValidID(header) {
		return "", false
	}
	return header, true
}
