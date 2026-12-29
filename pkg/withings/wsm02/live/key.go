// Package matlive is the pure protocol code for the patched Withings Sleep mat (WSM02): the
// authenticated UDP live frames and calibration stream (build 104 and newer) and the X-Yow-*
// headers that arm and steer it. It does no I/O and imports only the standard library.
//
// The wire contract is in docs/developer/38-wsm02-extras-protocol.md. It comes from OpenThings
// (MIT), read from its code and not tried on a mat by DexaFix.
package matlive

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// KeySize is the length of a mat's live key.
const KeySize = 16

// Key is the 16-byte key of one mat's UDP live stream: the first 16 bytes of
// SHA-256("ot-live:<mac>:<secret>"), with the MAC in lower-case colon form and the secret trimmed.
type Key [KeySize]byte

var (
	// ErrNoDeviceMAC is returned when the MAC is empty after trimming.
	ErrNoDeviceMAC = errors.New("matlive: empty device MAC")
	// ErrEmptySecret is returned when the device secret is empty after trimming.
	ErrEmptySecret = errors.New("matlive: empty device secret")
)

// LiveKey derives the live key from a mat's MAC and secret (derive_live_key in calibration.py).
// The MAC may be written in any case and with any separators: twelve hex digits become
// aa:bb:cc:dd:ee:ff, and any other text is lower-cased and trimmed as it stands, like the
// reference.
func LiveKey(mac, secret string) (Key, error) {
	norm := normalizeMAC(mac)
	if norm == "" {
		return Key{}, ErrNoDeviceMAC
	}
	sec := strings.TrimSpace(secret)
	if sec == "" {
		return Key{}, ErrEmptySecret
	}
	sum := sha256.Sum256([]byte("ot-live:" + norm + ":" + sec))
	var key Key
	copy(key[:], sum[:KeySize])
	return key, nil
}

// Hex returns the key as 32 lower-case hex digits, the value of X-Yow-Live-Key.
func (k Key) Hex() string {
	return hex.EncodeToString(k[:])
}

// IsZero reports whether the key is all zero bytes.
func (k Key) IsZero() bool {
	var zero Key
	return k == zero
}

func normalizeMAC(mac string) string {
	trimmed := strings.ToLower(strings.TrimSpace(mac))
	digits := make([]byte, 0, 12)
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') {
			digits = append(digits, c)
		}
	}
	if len(digits) != 12 {
		return trimmed
	}
	out := make([]byte, 0, 17)
	for i := 0; i < 12; i += 2 {
		if i > 0 {
			out = append(out, ':')
		}
		out = append(out, digits[i], digits[i+1])
	}
	return string(out)
}
