package scaleproto

import (
	"crypto/md5" // #nosec G501 -- the WS-30 and WS-50 protocol hashes with MD5; never used for storage
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"

	yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"
)

// CodeBytes is the size of a one-time code or a session id in bytes (24 hex digits).
const CodeBytes = 12

// NewCode makes a one-time code or a session id: 24 hex digits from r (crypto/rand.Reader in
// production; a fixed reader in tests).
//
// yow:mirror server/ts/scale_api.ts#randomHex
func NewCode(r io.Reader) (string, error) {
	b := make([]byte, CodeBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// MD5Hex is the MD5 of the text as 32 lower-case hex digits: the hash of the WS-30 and WS-50 login.
// YOW has its own RFC 1321 code for it; the standard library gives the same digest.
//
// yow:mirror server/ts/ws30_md5.ts#ws30MD5
func MD5Hex(s string) string {
	sum := md5.Sum([]byte(s)) // #nosec G401
	return hex.EncodeToString(sum[:])
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// LoginHash is the hash a scale sends to log in: H("<auth as sent>:<secret>:<once>"), with the hash
// function of the model stored for the scale. auth is the text the scale sent, not the normalised
// MAC. The result is lower-case hex.
//
// yow:mirror server/ts/scale_api.ts#newSession
func LoginHash(m yowcommon.Model, auth, secret, once string) string {
	material := auth + ":" + secret + ":" + once
	if m.Hash == yowcommon.MD5 {
		return MD5Hex(material)
	}
	return sha256Hex(material)
}

func isHexOfLength(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		if _, ok := unhex(s[i]); !ok {
			return false
		}
	}
	return true
}

// LoginShapeOK checks the form of a login against the model stored for the scale: "hash" is hex of
// the right length, and "hashmethod=sha256" is present on SHA-256 models and absent on the others.
// The model comes from the stored scale, never from the request.
//
// yow:mirror server/ts/scale_api.ts#newSession
func LoginShapeOK(m yowcommon.Model, f Form) bool {
	if !isHexOfLength(f.Get("hash"), m.HashLength) {
		return false
	}
	if m.SendsHashMethod {
		return f.Get("hashmethod") == "sha256"
	}
	return !f.Has("hashmethod")
}

// VerifyLogin checks the form's "hash" against the live one-time codes, newest first, and stops at
// the first match, which it returns. Every comparison takes the same time. A form of the wrong shape
// matches nothing. For an unknown scale, call it with a dummy secret, so that timing does not tell.
//
// yow:mirror server/ts/scale_api.ts#newSession
func VerifyLogin(m yowcommon.Model, f Form, secret string, codesNewestFirst []string) (string, bool) {
	if !LoginShapeOK(m, f) {
		return "", false
	}
	submitted := strings.ToLower(f.Get("hash"))
	auth := f.Get("auth")
	for _, once := range codesNewestFirst {
		if yowcommon.SameHex(LoginHash(m, auth, secret, once), submitted) {
			return once, true
		}
	}
	return "", false
}
