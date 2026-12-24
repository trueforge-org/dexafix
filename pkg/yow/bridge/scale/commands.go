package scale

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The results of the commands, with the members of the bridge contract.
type (
	// Completion is the result of CompleteSetup.
	Completion struct {
		Acknowledged       bool `json:"acknowledged"`
		ExpectedDisconnect bool `json:"expectedDisconnect"`
	}
	// Server is the stored server target. Only Supported is set for firmware that cannot read it.
	Server struct {
		Supported bool    `json:"supported"`
		Unset     *bool   `json:"unset,omitempty"`
		Host      *string `json:"host,omitempty"`
		Transport string  `json:"transport,omitempty"`
	}
	// ServerWrite is the result of SetServer.
	ServerWrite struct {
		Host            string `json:"host"`
		Transport       string `json:"transport"`
		ReadbackMatches bool   `json:"readbackMatches"`
		ObservedAt      string `json:"observedAt"`
	}
	// Wifi is the stored Wi-Fi network, never its password.
	Wifi struct {
		Supported  bool    `json:"supported"`
		SSID       *string `json:"ssid,omitempty"`
		Unset      *bool   `json:"unset,omitempty"`
		ObservedAt string  `json:"observedAt,omitempty"`
	}
	// WifiJoin is the result of ConnectWifi.
	WifiJoin struct {
		SSID              string `json:"ssid"`
		StoredSSIDMatches bool   `json:"storedSsidMatches"`
		JoinStatus        string `json:"joinStatus"`
		ObservedAt        string `json:"observedAt"`
	}
	// Ack is the result of SetTime.
	Ack struct {
		Acknowledged bool `json:"acknowledged"`
	}
)

// CompleteSetup tells the scale that set-up is finished; it then disconnects.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.complete_setup
func (s *Session) CompleteSetup(ctx context.Context) (Completion, error) {
	_, _, caps, err := s.supported()
	if err != nil {
		return Completion{}, err
	}
	if !caps.CompleteSetup {
		return Completion{}, protocolError("Setup completion is not enabled for this firmware")
	}
	if _, err := s.request(ctx, 0x113, nil, s.timings.Response); err != nil {
		return Completion{}, err
	}
	return Completion{true, true}, nil
}

// owner is the command of YOW's firmware that reads and writes the server target.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.owner
func (s *Session) owner(ctx context.Context, value []byte) ([]byte, error) {
	reply, err := s.request(ctx, 0x170, EncodeTLV(0x170, value), s.timings.Response)
	if err != nil {
		return nil, err
	}
	return reply.Value(0x170)
}

func ascii(b []byte) (string, error) {
	if slices.ContainsFunc(b, func(c byte) bool { return c >= utf8.RuneSelf }) {
		return "", decodeError("ascii", b)
	}
	return string(b), nil
}

func stored(host []byte, transport string) (Server, error) {
	h, err := ascii(host)
	if err != nil {
		return Server{}, err
	}
	return Server{Supported: true, Unset: flag(false), Host: &h, Transport: transport}, nil
}

// ReadServer reads the server target stored in the scale.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.read_server
func (s *Session) ReadServer(ctx context.Context) (Server, error) {
	_, spec, caps, err := s.current()
	if err != nil || !caps.ServerRead {
		return Server{}, err
	}
	unset := Server{Supported: true, Unset: flag(true)}
	if spec.classic {
		data, err := s.owner(ctx, []byte{1, 0, 0})
		if err != nil {
			return Server{}, err
		}
		if len(data) < 4 || data[0] != 1 || data[1] != 0 || len(data) != 4+int(data[3]) {
			return Server{}, protocolError("Invalid owner target response")
		}
		if data[2] == 2 {
			return unset, nil
		}
		if data[2] != 0 {
			return Server{}, protocolError(fmt.Sprintf("Owner target rejected: %d", data[2]))
		}
		return stored(data[4:], "http")
	}
	var host []byte
	var https, length byte
	for first := true; ; first = false {
		data, err := s.owner(ctx, []byte{1, 5, byte(len(host))})
		if err != nil {
			return Server{}, err
		}
		if len(data) < 5 || data[0] != 1 || data[1] != 5 {
			return Server{}, protocolError("Invalid owner target chunk")
		}
		if data[2] == 2 && len(host) == 0 {
			return unset, nil
		}
		if data[2] != 0 || data[3] > 1 || data[4] < 1 || data[4] > 63 || len(data) < 6 || len(data) > 11 {
			return Server{}, protocolError("Invalid owner target chunk")
		}
		if !first && (data[3] != https || data[4] != length) {
			return Server{}, protocolError("Owner target changed while reading")
		}
		https, length = data[3], data[4]
		host = append(host, data[5:]...)
		if len(host) > int(length) {
			return Server{}, protocolError("Owner target response exceeds declared length")
		}
		if len(host) == int(length) {
			transport := "http"
			if https == 1 {
				transport = "https"
			}
			return stored(host, transport)
		}
	}
}

var (
	dottedQuad = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){3}$`)
	hostLabel  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

// checkIPv4 refuses a dotted quad that is not an address, in Python's words.
func checkIPv4(value string) error {
	for _, octet := range strings.Split(value, ".") {
		var why string
		n, _ := strconv.Atoi(octet) // digits, at most three by the time it is used
		switch {
		case len(octet) > 3:
			why = fmt.Sprintf("At most 3 characters permitted in '%s'", octet)
		case len(octet) > 1 && octet[0] == '0':
			why = fmt.Sprintf("Leading zeros are not permitted in '%s'", octet)
		case n > 255:
			why = fmt.Sprintf("Octet %d (> 255) not permitted", n)
		default:
			continue
		}
		return valueError(fmt.Sprintf("%s in '%s'", why, value))
	}
	return nil
}

// Hostname checks and lower-cases a server name for a scale that takes at most limit bytes.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#hostname
func Hostname(value string, limit int) (string, error) {
	length := valueError(fmt.Sprintf("Hostname must be 1–%d ASCII bytes", limit))
	if value == "" {
		return "", length
	}
	if !isASCII(value) {
		return "", encodeError(value)
	}
	if len(value) > limit {
		return "", length
	}
	value = strings.ToLower(value)
	if dottedQuad.MatchString(value) {
		if err := checkIPv4(value); err != nil {
			return "", err
		}
	} else if slices.ContainsFunc(strings.Split(value, "."), func(part string) bool { return !hostLabel.MatchString(part) }) {
		return "", valueError("Use a hostname or IPv4 address without a scheme, port, or path")
	}
	for _, vendor := range []string{"withings.net", "withings.com"} {
		if value == vendor || strings.HasSuffix(value, "."+vendor) {
			return "", valueError("Use your own server hostname")
		}
	}
	return value, nil
}

// SetServer stores the server target in the scale and reads it back.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.set_server
func (s *Session) SetServer(ctx context.Context, host, transport string) (ServerWrite, error) {
	_, spec, caps, err := s.current()
	if err != nil {
		return ServerWrite{}, err
	}
	if !caps.ServerWrite {
		return ServerWrite{}, protocolError("Install owner firmware before changing the server")
	}
	if host, err = Hostname(host, caps.HostnameMaxBytes); err != nil {
		return ServerWrite{}, err
	}
	if !slices.Contains(caps.ServerTransports, transport) {
		return ServerWrite{}, valueError("This firmware does not support the requested transport")
	}
	rejected := protocolError("Owner target write rejected")
	raw := []byte(host)
	if spec.classic {
		reply, err := s.owner(ctx, append([]byte{1, 1, byte(len(raw))}, raw...))
		if err != nil {
			return ServerWrite{}, err
		}
		if !bytes.Equal(reply, append([]byte{1, 1, 0, byte(len(raw))}, raw...)) {
			return ServerWrite{}, rejected
		}
	} else {
		ident, mode := s.targetID(), byte(0)
		if transport == "https" {
			mode = 1
		}
		commands := [][]byte{{1, 2, ident, mode, byte(len(raw))}}
		offset := 0
		for chunk := range slices.Chunk(raw, 6) {
			commands = append(commands, append([]byte{1, 3, ident, byte(offset), byte(len(chunk))}, chunk...))
			offset += len(chunk)
		}
		commands = append(commands, []byte{1, 4, ident})
		for _, command := range commands {
			reply, err := s.owner(ctx, command)
			if err != nil {
				return ServerWrite{}, err
			}
			if !bytes.Equal(reply, []byte{1, command[1], 0, mode, 0}) {
				return ServerWrite{}, rejected
			}
		}
	}
	back, err := s.ReadServer(ctx)
	if err != nil {
		return ServerWrite{}, err
	}
	if back.Host == nil || *back.Host != host || back.Transport != transport {
		return ServerWrite{}, protocolError("Stored owner target does not match")
	}
	return ServerWrite{host, transport, true, timestamp(s.now())}, nil
}

// ReadWifi reads the name of the stored Wi-Fi network.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.read_wifi
func (s *Session) ReadWifi(ctx context.Context) (Wifi, error) {
	_, _, caps, err := s.supported()
	if err != nil || caps.WifiRead == "" {
		return Wifi{}, err
	}
	reply, err := s.request(ctx, 0x104, nil, s.timings.Response)
	if err != nil {
		return Wifi{}, err
	}
	// A scale without stored Wi-Fi answers without any payload.
	if len(reply.Payload) == 0 {
		ssid := ""
		return Wifi{Supported: true, SSID: &ssid, Unset: flag(true), ObservedAt: timestamp(s.now())}, nil
	}
	data, err := reply.Value(0x104)
	if err != nil {
		return Wifi{}, err
	}
	invalid := protocolError("Invalid stored Wi-Fi response")
	if len(data) == 0 || len(data) < int(data[0])+2 {
		return Wifi{}, invalid
	}
	end := int(data[0]) + 1
	if password := int(data[end]); len(data) != end+1+password || password > 64 {
		return Wifi{}, invalid
	}
	// A WS-30 may include the password; only the name leaves this function.
	if !utf8.Valid(data[1:end]) {
		return Wifi{}, decodeError("utf-8", data[1:end])
	}
	ssid := string(data[1:end])
	return Wifi{Supported: true, SSID: &ssid, ObservedAt: timestamp(s.now())}, nil
}

func isASCII(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf })
}

// ConnectWifi gives the scale a WPA2 network, waits for it to join and reads the name back.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.connect_wifi
func (s *Session) ConnectWifi(ctx context.Context, ssid, password string) (WifiJoin, error) {
	_, _, caps, err := s.supported()
	if err != nil {
		return WifiJoin{}, err
	}
	if !caps.WifiWrite {
		return WifiJoin{}, protocolError("Wi-Fi configuration is not enabled for this firmware")
	}
	if !isASCII(ssid) || !isASCII(password) || len(ssid) < 1 || len(ssid) > 32 || len(password) < 8 || len(password) > 63 {
		return WifiJoin{}, valueError("Use a 1–32 byte ASCII SSID and 8–63 byte ASCII WPA2 password")
	}
	value := append([]byte{byte(len(ssid))}, ssid...)
	value = append(append(value, byte(len(password))), password...)
	reply, err := s.request(ctx, 0x103, append(EncodeTLV(0x104, value), EncodeTLV(0x113, nil)...), s.timings.WifiJoin)
	if err != nil {
		return WifiJoin{}, err
	}
	result, err := reply.Value(0x106)
	if err != nil {
		return WifiJoin{}, err
	}
	if len(result) < 2 {
		return WifiJoin{}, protocolError("Missing Wi-Fi connection result")
	}
	status := "failed"
	if result[0] == 0 && result[1] == 0 {
		status = "success"
	}
	back, err := s.ReadWifi(ctx)
	if err != nil {
		return WifiJoin{}, err
	}
	// Every firmware that may write Wi-Fi may read it, so there is a name.
	return WifiJoin{*back.SSID, *back.SSID == ssid, status, timestamp(s.now())}, nil
}

// SetTime sets the clock: the UTC seconds, the offset from UTC, when daylight saving next changes
// and the offset from then on. The server works these out.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.set_time
func (s *Session) SetTime(ctx context.Context, utcSeconds, goff, dst, ngoff int64) (Ack, error) {
	_, _, caps, err := s.supported()
	if err != nil {
		return Ack{}, err
	}
	if caps.SetTime != nil && !*caps.SetTime {
		return Ack{}, protocolError("Time configuration is not enabled for this firmware")
	}
	const day, limit = 86400, 0xffffffff
	if utcSeconds < 0 || utcSeconds > limit || dst < 0 || dst > limit || goff < -day || goff > day || ngoff < -day || ngoff > day {
		return Ack{}, valueError("Invalid clock fields")
	}
	var value []byte
	for _, v := range []int64{utcSeconds, goff, dst, ngoff} {
		value = binary.BigEndian.AppendUint32(value, uint32(v))
	}
	if _, err := s.request(ctx, 0x501, EncodeTLV(0x501, value), s.timings.Response); err != nil {
		return Ack{}, err
	}
	return Ack{true}, nil
}
