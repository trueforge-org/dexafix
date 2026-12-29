package matlive

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
)

func TestLiveKeyMatchesTheKnownAnswer(t *testing.T) {
	// Expected value made outside this package: the first 16 bytes of
	// SHA-256("ot-live:aa:bb:cc:dd:ee:01:test-secret-1234"), from sha256sum.
	const want = "6d4715d8fc6866f6440e94cc2cc646e7"
	key, err := LiveKey("aa:bb:cc:dd:ee:01", "test-secret-1234")
	if err != nil {
		t.Fatal(err)
	}
	if got := key.Hex(); got != want {
		t.Fatalf("LiveKey = %s, want %s", got, want)
	}
	// The formula stated in the doc, computed directly in the test with crypto/sha256.
	sum := sha256.Sum256([]byte("ot-live:aa:bb:cc:dd:ee:01:test-secret-1234"))
	if hex.EncodeToString(key[:]) != hex.EncodeToString(sum[:KeySize]) {
		t.Fatalf("LiveKey differs from the documented hash formula")
	}
}

func TestLiveKeyNormalizesTheMACAndTrimsTheSecret(t *testing.T) {
	base, err := LiveKey("aa:bb:cc:dd:ee:01", "test-secret-1234")
	if err != nil {
		t.Fatal(err)
	}
	for _, mac := range []string{
		"AA:BB:CC:DD:EE:01",
		" aabbccddee01 ",
		"AA-BB-CC-DD-EE-01",
		"\tAa Bb Cc Dd Ee 01\n",
	} {
		got, err := LiveKey(mac, "  test-secret-1234\n")
		if err != nil {
			t.Fatalf("LiveKey(%q): %v", mac, err)
		}
		if got != base {
			t.Errorf("LiveKey(%q) = %s, want %s", mac, got.Hex(), base.Hex())
		}
	}
	// Text that is not twelve hex digits is trimmed and lower-cased as it stands.
	odd, err := LiveKey("  Foo-Bar  ", "s")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("ot-live:foo-bar:s"))
	if odd.Hex() != hex.EncodeToString(sum[:KeySize]) {
		t.Errorf("LiveKey(non-MAC text) = %s", odd.Hex())
	}
}

func TestLiveKeyRefusesAnEmptyMACOrSecret(t *testing.T) {
	if _, err := LiveKey("", "secret"); !errors.Is(err, ErrNoDeviceMAC) {
		t.Errorf("empty MAC: %v", err)
	}
	if _, err := LiveKey("   ", "secret"); !errors.Is(err, ErrNoDeviceMAC) {
		t.Errorf("blank MAC: %v", err)
	}
	if _, err := LiveKey("aa:bb:cc:dd:ee:01", ""); !errors.Is(err, ErrEmptySecret) {
		t.Errorf("empty secret: %v", err)
	}
	if _, err := LiveKey("aa:bb:cc:dd:ee:01", " \n\t"); !errors.Is(err, ErrEmptySecret) {
		t.Errorf("blank secret: %v", err)
	}
	// An empty MAC is reported first when both are empty.
	if _, err := LiveKey("", ""); !errors.Is(err, ErrNoDeviceMAC) {
		t.Errorf("both empty: %v", err)
	}
}

func TestKeyHexAndIsZero(t *testing.T) {
	var zero Key
	if !zero.IsZero() {
		t.Error("a zero Key must report IsZero")
	}
	if got := zero.Hex(); got != "00000000000000000000000000000000" {
		t.Errorf("zero.Hex() = %s", got)
	}
	key := Key{0xab}
	if key.IsZero() {
		t.Error("a non-zero Key must not report IsZero")
	}
	if got := key.Hex(); got != "ab000000000000000000000000000000" {
		t.Errorf("key.Hex() = %s", got)
	}
}
