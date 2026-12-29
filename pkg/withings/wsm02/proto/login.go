package matproto

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

// LoginHash is what a mat sends to log in: the lower-case hex SHA-256 of
// "<auth as sent>:<secret>:<once>".
func LoginHash(auth, secret, once string) string {
	sum := sha256.Sum256([]byte(auth + ":" + secret + ":" + once))
	return hex.EncodeToString(sum[:])
}

// VerifyHash compares a submitted hash (any case) in constant time. MD5, which OpenThings also
// takes, is not accepted. For an unknown mat call it with a dummy secret, so timing does not tell.
func VerifyHash(auth, secret, once, submitted string) bool {
	return subtle.ConstantTimeCompare([]byte(LoginHash(auth, secret, once)), []byte(strings.ToLower(submitted))) == 1
}

// NormalizeMAC writes a MAC as 12 upper-case hex digits. It takes 12 hex digits, or six hex pairs
// separated by ":" or by "-", with surrounding white space allowed.
func NormalizeMAC(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) == 12 {
		if !isHex(s) {
			return "", false
		}
		return strings.ToUpper(s), true
	}
	if len(s) != 17 {
		return "", false
	}
	sep := s[2]
	if sep != ':' && sep != '-' {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if i%3 == 2 {
			if s[i] != sep {
				return "", false
			}
			continue
		}
		if !isHexByte(s[i]) {
			return "", false
		}
		b.WriteByte(s[i])
	}
	return strings.ToUpper(b.String()), true
}

func isHexByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isHexByte(s[i]) {
			return false
		}
	}
	return true
}
