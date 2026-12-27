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
)

// InvitationType is the "type" member of an invitation for the DexaFix bridge. An invitation
// without it is one for YOW's bridge.
const InvitationType = "dexafix"
