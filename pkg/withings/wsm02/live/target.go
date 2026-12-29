package matlive

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
)

// DefaultUDPPort is the port the mat's UDP listener binds and the port its live-target parser
// assumes when the header contains no colon (YOW_LIVE_UDP_PORT in yow_state.h).
const DefaultUDPPort uint16 = 8446

var (
	// ErrNotIPv4 is returned for a target address that is not IPv4.
	ErrNotIPv4 = errors.New("matlive: live target is not IPv4")
	// ErrZeroIP is returned for the unspecified address 0.0.0.0, which the mat rejects.
	ErrZeroIP = errors.New("matlive: live target is 0.0.0.0")
	// ErrZeroPort is returned for port 0, which the mat rejects.
	ErrZeroPort = errors.New("matlive: live target port is 0")
	// ErrBadTarget is returned for a target that is neither an IPv4 address with an optional port
	// nor valid host:port text.
	ErrBadTarget = errors.New("matlive: malformed live target")
)

// LiveTarget encodes the value of X-Yow-Live-Target: the dotted IPv4 address and UDP port the mat
// sends its live frames to, "a.b.c.d:port". The mat's parser (tls_http_read.c) accepts four
// decimal octets, at most 255, a non-zero address, and an optional ":port" from 1 to 65535
// (default 8446). An IPv4-mapped IPv6 address is unmapped first.
func LiveTarget(ip netip.Addr, port uint16) (string, error) {
	ip = ip.Unmap()
	if !ip.Is4() {
		return "", ErrNotIPv4
	}
	if ip.IsUnspecified() {
		return "", ErrZeroIP
	}
	if port == 0 {
		return "", ErrZeroPort
	}
	return ip.String() + ":" + strconv.Itoa(int(port)), nil
}

// ParseLiveTarget reads a value of X-Yow-Live-Target or the admin setting wsm02_live_target: a
// dotted IPv4 address with an optional port (DefaultUDPPort when absent). It returns the address
// and port in the form LiveTarget writes.
func ParseLiveTarget(value string) (netip.Addr, uint16, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return netip.Addr{}, 0, ErrBadTarget
	}
	ipText := value
	port := DefaultUDPPort
	if strings.Contains(value, ":") {
		ap, err := netip.ParseAddrPort(value)
		if err != nil {
			return netip.Addr{}, 0, ErrBadTarget
		}
		if ap.Port() == 0 {
			return netip.Addr{}, 0, ErrZeroPort
		}
		ipText, port = ap.Addr().String(), ap.Port()
	}
	ip, err := netip.ParseAddr(ipText)
	if err != nil {
		return netip.Addr{}, 0, ErrBadTarget
	}
	ip = ip.Unmap()
	if !ip.Is4() {
		return netip.Addr{}, 0, ErrNotIPv4
	}
	if ip.IsUnspecified() {
		return netip.Addr{}, 0, ErrZeroIP
	}
	return ip, port, nil
}
