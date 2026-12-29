package matlive

import (
	"errors"
	"testing"
)

func TestAdminKeyAndTag(t *testing.T) {
	// The known answer of OpenThings' test_wifi_remote.py, which its firmware test shares.
	key, err := AdminKey("AA-BB-CC-00-00-01", " 0123456789abcdef\n")
	if err != nil || key.Hex() != "a2e321e2aab898c121227b9e0f798a87" {
		t.Fatalf("admin key %s, %v", key.Hex(), err)
	}
	if _, err := AdminKey(" ", "s"); !errors.Is(err, ErrNoDeviceMAC) {
		t.Fatalf("no MAC: %v", err)
	}
	if _, err := AdminKey("aa:bb:cc:00:00:01", " "); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("no secret: %v", err)
	}
	// The SipHash-2-4 reference vector: key 00..0f, message 00..0e.
	var k Key
	msg := make([]byte, 15)
	for i := range k {
		k[i] = byte(i)
	}
	for i := range msg {
		msg[i] = byte(i)
	}
	if got := Tag(k, msg); got != 0xa129ca6149be45e5 {
		t.Fatalf("tag %x", got)
	}
}
