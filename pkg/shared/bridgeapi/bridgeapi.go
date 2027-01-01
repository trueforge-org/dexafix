// Package bridgeapi holds what the server and the DexaFix bridge program agree on: where the
// bridge's door is on the main server and how an invitation for it is told apart from one of YOW's.
// The messages behind the door are those of YOW's bridge contract (pkg/yow/bridge/proto).
package bridgeapi

// The routes of the DexaFix bridge on the public listener of the main server.
const (
	// PathExchange takes an invitation and answers with the bridge's credential.
	PathExchange = "/api/v1/bridge/exchange"
	// PathSocket is the bridge's WebSocket.
	PathSocket = "/api/v1/bridge/socket"
	// PathSleepAccountKey is the read-only diagnostic route that answers the stored account key
	// of an already-registered Sleep mat to the bridge pairing's own credential. It changes nothing.
	PathSleepAccountKey = "/api/v1/bridge/sleep/account-key"
)

// SleepAccountKey is the stored account key of one registered Sleep mat. Secret is a secret: the
// route that answers it is authenticated by the bridge pairing and never logs it.
type SleepAccountKey struct {
	MAC    string `json:"mac"`
	Secret string `json:"secret"`
}

// InvitationType is the "type" member of an invitation for the DexaFix bridge. An invitation
// without it is one for YOW's bridge.
const InvitationType = "dexafix"
