package matlive

import (
	"errors"
	"net/netip"
	"testing"
)

func TestParseLiveTargetReadsIPv4WithOptionalPort(t *testing.T) {
	for _, c := range []struct {
		in   string
		ip   string
		port uint16
	}{
		{"192.0.2.10:8447", "192.0.2.10", 8447},
		{" 192.0.2.10 ", "192.0.2.10", DefaultUDPPort},
		{"[::ffff:192.0.2.10]:9000", "192.0.2.10", 9000},
	} {
		ip, port, err := ParseLiveTarget(c.in)
		if err != nil || ip != netip.MustParseAddr(c.ip) || port != c.port {
			t.Errorf("ParseLiveTarget(%q) = %v, %d, %v", c.in, ip, port, err)
		}
	}
}

func TestParseLiveTargetRefusesBadValues(t *testing.T) {
	for _, c := range []struct {
		in   string
		want error
	}{
		{"", ErrBadTarget},
		{"mat.example", ErrBadTarget},
		{"192.0.2.10:notaport", ErrBadTarget},
		{"2001:db8::1", ErrBadTarget},
		{"[2001:db8::1]:8446", ErrNotIPv4},
		{"192.0.2.10:0", ErrZeroPort},
		{"0.0.0.0:8446", ErrZeroIP},
		{"0.0.0.0", ErrZeroIP},
	} {
		if _, _, err := ParseLiveTarget(c.in); !errors.Is(err, c.want) {
			t.Errorf("ParseLiveTarget(%q) = %v, want %v", c.in, err, c.want)
		}
	}
}
