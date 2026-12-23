// Package bridgeproto holds the pure parts of YOW's bridge contract (contracts/bridge/v1) as
// DexaFix speaks it: the envelopes and their limits, the command list and parameter validation, the
// events of the bridge and the allow-list of what of them a browser may see, the pairing messages
// and the enrolment record taken from the bridge's replies. It imports the standard library and the
// pure packages of pkg/yow only, and it opens no socket.
package bridgeproto

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"time"
)

// Protocol and Version are in every envelope.
const (
	Protocol = "yow.bridge"
	Version  = 1
)

// The kinds of an envelope. A command goes to the bridge, ping and pong keep the socket alive and
// the others are events of the bridge.
const (
	KindCommand   = "command"
	KindHello     = "hello"
	KindSnapshot  = "snapshot"
	KindAccepted  = "accepted"
	KindCandidate = "candidate"
	KindProgress  = "progress"
	KindResult    = "result"
	KindError     = "error"
	KindPing      = "ping"
	KindPong      = "pong"
)

// Limits and timings of the broker.
const (
	// MaxMessageBytes is the biggest socket message, in either direction.
	MaxMessageBytes = 65536
	// MaxDepth is the deepest nesting of objects and arrays a message may have.
	MaxDepth = 12
	// PingInterval is how often the bridge sends a ping, and Lease how long a bridge that says
	// nothing counts as connected.
	PingInterval = 10 * time.Second
	Lease        = 45 * time.Second
	// MaxPendingCommands is how many commands may wait for their result at once.
	MaxPendingCommands = 128
)

// The WebSocket close codes the broker uses. A bridge gives up on 1002 and 1003 (the releases do not
// match) and retries after the others.
const (
	CloseProtocol = 1002 // unsupported protocol or version
	CloseNotJSON  = 1003 // a message that is not JSON
	CloseRevoked  = 1008 // the pairing was revoked
	CloseReplaced = 4000 // heartbeat expired, or replaced by a reconnect of the same run
)

// The reasons a message is refused. ErrNotJSON and ErrProtocol close the socket (CloseNotJSON,
// CloseProtocol); the others drop the message.
var (
	ErrTooLarge    = errors.New("bridge message is larger than 64 KiB")
	ErrTooDeep     = errors.New("bridge message is nested too deeply")
	ErrNotJSON     = errors.New("bridge message is not a JSON object")
	ErrProtocol    = errors.New("unsupported bridge protocol or version")
	ErrUnknownKind = errors.New("unknown bridge message kind")
	ErrInvalid     = errors.New("invalid bridge message")
)

var idRE = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

// ValidID reports whether s is a command, operation, attempt or run identifier.
func ValidID(s string) bool { return idRE.MatchString(s) }

// decodeObject reads one JSON object within the size and depth limits.
func decodeObject(raw []byte) (map[string]json.RawMessage, error) {
	if len(raw) > MaxMessageBytes {
		return nil, ErrTooLarge
	}
	depth, quoted, escaped := 0, false, false
	for _, c := range raw {
		switch {
		case escaped:
			escaped = false
		case quoted:
			escaped, quoted = c == '\\', c != '"'
		case c == '"':
			quoted = true
		case c == '{' || c == '[':
			if depth++; depth > MaxDepth {
				return nil, ErrTooDeep
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, ErrNotJSON
	}
	return m, nil
}

// jsonString reads a JSON string; null and other types are refused.
func jsonString(raw json.RawMessage) (string, bool) {
	var s string
	if !bytes.HasPrefix(raw, []byte(`"`)) || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// jsonInt reads a JSON number without fraction or exponent.
func jsonInt(raw json.RawMessage) (int64, bool) {
	n, err := strconv.ParseInt(string(raw), 10, 64)
	return n, err == nil
}

// marshal encodes values that cannot fail to encode (strings, numbers, decoded JSON).
func marshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
