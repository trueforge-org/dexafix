package matlive

import (
	"crypto/sha256"
	"strings"
)

// Tag is the SipHash-2-4 tag the patched firmware puts on everything it signs: the live frames, the
// control packets, the admin proofs and the outcome reports.
func Tag(key Key, msg []byte) uint64 {
	return siphash24(key, msg)
}

// AdminKey derives the key of the admin proofs and reports of build 115 and newer, which the mat
// derives itself: the first 16 bytes of SHA-256("ot-adm1:<mac>:<secret>"), with the MAC and the
// secret normalised as for LiveKey.
func AdminKey(mac, secret string) (Key, error) {
	norm := normalizeMAC(mac)
	if norm == "" {
		return Key{}, ErrNoDeviceMAC
	}
	sec := strings.TrimSpace(secret)
	if sec == "" {
		return Key{}, ErrEmptySecret
	}
	sum := sha256.Sum256([]byte("ot-adm1:" + norm + ":" + sec))
	var key Key
	copy(key[:], sum[:KeySize])
	return key, nil
}
