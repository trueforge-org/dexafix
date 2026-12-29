package matproto

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestLoginHashAndVerification(t *testing.T) {
	const auth, secret, once = "00:24:e4:aa:00:01", "s3cret", "0123456789abcdef"
	sum := sha256.Sum256([]byte(auth + ":" + secret + ":" + once))
	want := hex.EncodeToString(sum[:])
	if got := LoginHash(auth, secret, once); got != want || len(got) != 64 || strings.ToLower(got) != got {
		t.Fatalf("%s", got)
	}
	if LoginHash("0024e4aa0001", secret, once) == want {
		t.Fatal("the auth must be hashed as sent")
	}
	if !VerifyHash(auth, secret, once, want) || !VerifyHash(auth, secret, once, strings.ToUpper(want)) {
		t.Fatal("a matching hash was refused")
	}
	for _, bad := range []string{"", want[:63], want + "0", strings.Repeat("0", 64), strings.ToUpper(LoginHash(auth, secret+"x", once))} {
		if VerifyHash(auth, secret, once, bad) {
			t.Errorf("bad hash %q accepted", bad)
		}
	}
}

func TestNormalizeMAC(t *testing.T) {
	for in, want := range map[string]string{
		"00:24:e4:aa:00:01":   "0024E4AA0001",
		"00-24-E4-AA-00-01":   "0024E4AA0001",
		"0024e4aa0001":        "0024E4AA0001",
		" 00:24:E4:AA:00:01 ": "0024E4AA0001",
	} {
		if got, ok := NormalizeMAC(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{
		"", "0024e4aa000", "0024e4aa00011", "00:24:e4:aa:00:01:02",
		"00:24:e4:aa:00", "00:24:e4:aa:00:0g", "00:24:e4:aa:00:01:",
		"00-24:e4-aa-00-01", "00:24:e4:aa:00-01", "00x24:e4:aa:00:01", "0:24:e4:aa:00:01",
		"00:24:e4:aa:00:01x", "0024e4aa000g",
	} {
		if got, ok := NormalizeMAC(bad); ok || got != "" {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}
