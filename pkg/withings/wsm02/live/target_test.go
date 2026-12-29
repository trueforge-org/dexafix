package matlive

import (
	"errors"
	"net/netip"
	"testing"
)

func TestLiveTargetEncodesDottedIPv4AndPort(t *testing.T) {
	if DefaultUDPPort != 8446 {
		t.Fatalf("DefaultUDPPort = %d, want 8446", DefaultUDPPort)
	}
	for _, c := range []struct {
		ip   string
		port uint16
		want string
	}{
		{"192.0.2.10", 8446, "192.0.2.10:8446"},
		{"10.0.0.1", 1, "10.0.0.1:1"},
		{"255.255.255.254", 65535, "255.255.255.254:65535"},
		// An IPv4-mapped IPv6 address is unmapped before encoding.
		{"::ffff:192.0.2.10", 9000, "192.0.2.10:9000"},
	} {
		got, err := LiveTarget(netip.MustParseAddr(c.ip), c.port)
		if err != nil {
			t.Errorf("LiveTarget(%s, %d): %v", c.ip, c.port, err)
			continue
		}
		if got != c.want {
			t.Errorf("LiveTarget(%s, %d) = %q, want %q", c.ip, c.port, got, c.want)
		}
	}
}

func TestLiveTargetRefusesBadAddressesAndPorts(t *testing.T) {
	if _, err := LiveTarget(netip.MustParseAddr("2001:db8::1"), 8446); !errors.Is(err, ErrNotIPv4) {
		t.Errorf("IPv6: %v", err)
	}
	if _, err := LiveTarget(netip.Addr{}, 8446); !errors.Is(err, ErrNotIPv4) {
		t.Errorf("zero Addr: %v", err)
	}
	if _, err := LiveTarget(netip.MustParseAddr("0.0.0.0"), 8446); !errors.Is(err, ErrZeroIP) {
		t.Errorf("0.0.0.0: %v", err)
	}
	if _, err := LiveTarget(netip.MustParseAddr("192.0.2.10"), 0); !errors.Is(err, ErrZeroPort) {
		t.Errorf("port 0: %v", err)
	}
}
