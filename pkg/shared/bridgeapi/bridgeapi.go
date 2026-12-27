// Package bridgeapi holds what the server and the DexaFix bridge program agree on: where the
// bridge's door is on the main server and how an invitation for it is told apart from one of YOW's.
// The messages behind the door are those of YOW's bridge contract (pkg/yow/bridge/proto).
package bridgeapi

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
)

// The routes of the DexaFix bridge on the public listener of the main server.
const (
	// PathExchange takes an invitation and answers with the bridge's credential.
	PathExchange = "/api/v1/bridge/exchange"
	// PathSocket is the bridge's WebSocket.
	PathSocket = "/api/v1/bridge/socket"
)

// InvitationType is the "type" member of an invitation for the DexaFix bridge. An invitation
// without it is one for YOW's bridge.
const InvitationType = "dexafix"

// An invitation for the DexaFix bridge can carry a challenge, so that only the program that made the
// verifier can use it: the DexaFix phone app, whose invitation travels in a link another app could
// claim. The challenge is the unpadded base64url SHA-256 of the verifier (PKCE's S256).
var challengeRE = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// ValidChallenge reports whether s has the shape of a challenge.
func ValidChallenge(s string) bool { return challengeRE.MatchString(s) }

// Challenge is the challenge of a verifier.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
