package sleep

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// The lookup target the mat tests during the Wi-Fi join (0x0103 status TLV 0x0106).
const (
	LookupOwner   = "owner"
	LookupFactory = "factory"
)

// Server is the stored owner target. Only Supported is set for firmware that cannot read it
// (ReadServer returns ErrServerUnsupported for stock firmware instead).
type Server struct {
	Supported bool    `json:"supported"`
	Unset     *bool   `json:"unset,omitempty"`
	Host      *string `json:"host,omitempty"`
	Transport string  `json:"transport,omitempty"`
}

// ServerWrite is the result of SetServer.
type ServerWrite struct {
	Host            string `json:"host"`
	Transport       string `json:"transport"`
	ReadbackMatches bool   `json:"readbackMatches"`
	ObservedAt      string `json:"observedAt"`
}

// Completion is the result of CompleteSetup. The setup link still has to close.
type Completion struct {
	Acknowledged       bool `json:"acknowledged"`
	ExpectedDisconnect bool `json:"expectedDisconnect"`
}

// WifiNetwork is one 2.4 GHz network reported by WifiScan.
type WifiNetwork struct {
	SSID             string `json:"ssid"`
	RSSI             int    `json:"rssi"`
	AuthFlags        uint16 `json:"authFlags"`
	Security         string `json:"security"`
	RequiresPassword bool   `json:"requiresPassword"`
}

// WifiScan is the saved network name and the visible networks, strongest first.
type WifiScan struct {
	CurrentSSID string        `json:"currentSsid"`
	Networks    []WifiNetwork `json:"networks"`
	ObservedAt  string        `json:"observedAt"`
}

// WifiJoin is the decoded 0x0106 join status and optional BSSID. It never holds the password.
type WifiJoin struct {
	SSID            string  `json:"ssid"`
	Saved           bool    `json:"saved"`
	LookupTarget    string  `json:"lookupTarget"`
	WifiCode        int     `json:"wifiCode"`
	DHCPCode        int     `json:"dhcpCode"`
	DNSCode         int     `json:"dnsCode"`
	ProbeCode       int     `json:"probeCode"`
	AssociationCode int     `json:"associationCode"`
	TargetIP        string  `json:"targetIp,omitempty"`
	BSSID           string  `json:"bssid,omitempty"`
	TrialStamp      *uint32 `json:"trialStamp,omitempty"`
	Stamp           uint32  `json:"stamp"`
	ObservedAt      string  `json:"observedAt"`
}

// RebootResult records the restart attempt and whether the link closed, not whether the mat rebooted.
type RebootResult struct {
	RequestSent  bool `json:"requestSent"`
	Acknowledged bool `json:"acknowledged"`
	Disconnected bool `json:"disconnected"`
}

func isASCII(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// normalizeServerHost checks a host with an optional port. The host follows the rules of a scale's.
func normalizeServerHost(value string) (string, error) {
	invalid := valueError("SERVER_HOST", "Use your own hostname or IPv4 address, with an optional port, of at most 48 ASCII bytes")
	if len(value) > MaxServerHostBytes {
		return "", invalid
	}
	host, port, hasPort := strings.Cut(value, ":")
	host, err := scale.Hostname(host, MaxServerHostBytes)
	if err != nil {
		return "", invalid
	}
	if !hasPort {
		return host, nil
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
		return "", invalid
	}
	return host + ":" + port, nil
}

// owner sends one 0x0170 operation and waits for a reply that echoes both version and operation,
// dropping a late reply to an earlier operation.
func (s *Session) owner(ctx context.Context, value []byte) ([]byte, error) {
	var reply []byte
	_, err := s.requestMatching(ctx, 0x170, scale.EncodeTLV(0x170, value), s.timings.Response, func(f scale.Frame) (bool, error) {
		if f.Command != 0x170 {
			return false, nil
		}
		rep, err := f.Value(0x170)
		if err != nil {
			return false, err
		}
		if len(rep) < 2 {
			return false, protocolError("Invalid owner target response")
		}
		if rep[0] != value[0] || rep[1] != value[1] {
			return false, nil
		}
		reply = rep
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return reply, nil
}

func asciiText(b []byte) (string, error) {
	if !isASCII(string(b)) {
		return "", protocolError("Invalid owner target host")
	}
	return string(b), nil
}

// Translated from _read_owner_target of OpenThings, custom_components/openthings/ble_ota.py at commit
// 8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114 (MIT).
func (s *Session) readOwnerTarget(ctx context.Context) (Server, error) {
	var host []byte
	var mode, length byte
	for {
		data, err := s.owner(ctx, []byte{1, 5, byte(len(host))})
		if err != nil {
			return Server{}, err
		}
		if len(data) < 5 || data[0] != 1 || data[1] != 5 {
			return Server{}, protocolError("Invalid owner target chunk")
		}
		if data[2] == 2 && len(host) == 0 {
			unset := true
			return Server{Supported: true, Unset: &unset}, nil
		}
		if data[2] != 0 || data[3] > 1 || data[4] < 1 || data[4] > MaxServerHostBytes ||
			len(data) < 6 || len(data) > 11 {
			return Server{}, protocolError("Invalid owner target chunk")
		}
		if len(host) == 0 {
			mode, length = data[3], data[4]
		} else if data[3] != mode || data[4] != length {
			return Server{}, protocolError("Owner target changed while reading")
		}
		host = append(host, data[5:]...)
		if len(host) > int(length) {
			return Server{}, protocolError("Owner target response exceeds declared length")
		}
		if len(host) == int(length) {
			value, err := asciiText(host)
			if err != nil {
				return Server{}, err
			}
			transport := "http"
			if mode == 1 {
				transport = "https"
			}
			unset := false
			return Server{Supported: true, Unset: &unset, Host: &value, Transport: transport}, nil
		}
	}
}

// ReadServer reads the owner target stored in patched firmware.
func (s *Session) ReadServer(ctx context.Context) (Server, error) {
	id, err := s.current()
	if err != nil {
		return Server{}, err
	}
	if !id.spec.Patched {
		return Server{}, ErrServerUnsupported
	}
	return s.readOwnerTarget(ctx)
}

// SetServer stores the owner target (host with optional port, http or https) in chunks and reads
// it back to compare. It needs patched firmware (0x0170 is unknown on stock 6201).
//
// Translated from _write_owner_target of OpenThings, custom_components/openthings/ble_ota.py at commit
// 8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114 (MIT).
func (s *Session) SetServer(ctx context.Context, host, transport string) (ServerWrite, error) {
	id, err := s.current()
	if err != nil {
		return ServerWrite{}, err
	}
	if !id.spec.Patched {
		return ServerWrite{}, ErrServerUnsupported
	}
	host, err = normalizeServerHost(host)
	if err != nil {
		return ServerWrite{}, err
	}
	if transport != "http" && transport != "https" {
		return ServerWrite{}, valueError("SERVER_TRANSPORT", "Transport must be http or https")
	}
	mode := byte(0)
	if transport == "https" {
		mode = 1
	}
	ident := s.targetID()
	raw := []byte(host)
	commands := [][]byte{{1, 2, ident, mode, byte(len(raw))}}
	for off := 0; off < len(raw); off += 6 {
		end := min(off+6, len(raw))
		chunk := raw[off:end]
		commands = append(commands, append([]byte{1, 3, ident, byte(off), byte(len(chunk))}, chunk...))
	}
	commands = append(commands, []byte{1, 4, ident})
	for _, cmd := range commands {
		reply, err := s.owner(ctx, cmd)
		if err != nil {
			return ServerWrite{}, err
		}
		if len(reply) != 5 || reply[0] != 1 || reply[1] != cmd[1] || reply[2] != 0 || reply[3] != mode || reply[4] != 0 {
			return ServerWrite{}, protocolError("Owner target write rejected")
		}
	}
	back, err := s.readOwnerTarget(ctx)
	if err != nil {
		return ServerWrite{}, err
	}
	if back.Host == nil || *back.Host != host || back.Transport != transport {
		return ServerWrite{}, protocolError("Stored owner target does not match")
	}
	return ServerWrite{host, transport, true, timestamp(s.now())}, nil
}

// Translated from decode_wifi_security of OpenThings, custom_components/openthings/ble_ota.py at commit
// 8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114 (MIT).
func decodeWifiSecurity(flags uint16) (string, bool) {
	switch {
	case flags == 0 || flags == 0x01:
		return "Open", false
	case flags&0xF0 != 0:
		return "WPA2-Enterprise", true
	case flags == 0x0C:
		return "WPA/WPA2", true
	case flags&0x08 != 0:
		return "WPA2", true
	case flags&0x04 != 0:
		return "WPA", true
	case flags&0x02 != 0:
		return "WEP", true
	default:
		return fmt.Sprintf("Secured (0x%02x)", flags), true
	}
}

// Translated from decode_wifi_scan_tlv of OpenThings, custom_components/openthings/ble_ota.py at commit
// 8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114 (MIT).
func decodeWifiScanEntry(raw []byte) (WifiNetwork, error) {
	if len(raw) < 4 {
		return WifiNetwork{}, protocolError("Invalid Wi-Fi scan entry")
	}
	n := int(raw[0])
	if 1+n+3 > len(raw) {
		return WifiNetwork{}, protocolError("Invalid Wi-Fi scan entry")
	}
	ssidBytes := raw[1 : 1+n]
	if !utf8.Valid(ssidBytes) {
		return WifiNetwork{}, protocolError("Invalid Wi-Fi scan entry")
	}
	rssi := int(int8(raw[1+n]))
	flags := binary.BigEndian.Uint16(raw[2+n : 4+n])
	security, requiresPassword := decodeWifiSecurity(flags)
	return WifiNetwork{
		SSID: string(ssidBytes), RSSI: rssi, AuthFlags: flags,
		Security: security, RequiresPassword: requiresPassword,
	}, nil
}

// Translated from decode_saved_wifi_tlv of OpenThings, custom_components/openthings/ble_ota.py at commit
// 8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114 (MIT).
func parseSavedSSID(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	n := int(raw[0])
	if 1+n > len(raw) {
		return "", protocolError("Truncated saved Wi-Fi response")
	}
	if !utf8.Valid(raw[1 : 1+n]) {
		return "", protocolError("Invalid UTF-8 in saved Wi-Fi name")
	}
	return string(raw[1 : 1+n]), nil
}

// maxNetworks bounds what is kept of a scan: the names come from anyone nearby.
const maxNetworks = 128

// WifiScan reads the saved network name and scans for 2.4 GHz networks (0x0104, 0x0102).
func (s *Session) WifiScan(ctx context.Context) (WifiScan, error) {
	if _, err := s.current(); err != nil {
		return WifiScan{}, err
	}
	scanCtx, cancel := context.WithTimeout(ctx, s.timings.WifiScan)
	defer cancel()
	current := ""
	savedTimeout := min(5*time.Second, s.timings.WifiScan/3)
	if frame, err := s.request(scanCtx, 0x104, nil, savedTimeout); err == nil {
		if value, err := frame.Value(0x104); err == nil {
			if ssid, err := parseSavedSSID(value); err == nil {
				current = ssid
			}
		}
	}
	packet, _ := scale.Encode(0x102, scale.EncodeTLV(0x102, []byte{0}))
	s.purge()
	if err := s.send(scanCtx, packet); err != nil {
		return WifiScan{}, err
	}
	best := map[string]WifiNetwork{}
	for {
		f, err := s.next(ctx, scanCtx)
		if err != nil {
			if IsTimeout(err) && len(best) > 0 {
				break
			}
			return WifiScan{}, err
		}
		if f.Command == 0x100 {
			if of, err := rejected(f); of == 0x102 || of == 0 {
				return WifiScan{}, err
			}
		}
		if f.Command != 0x102 {
			continue
		}
		done := len(f.Payload) == 0
		tlvs, err := f.TLVs()
		if err != nil {
			return WifiScan{}, err
		}
		for _, tlv := range tlvs {
			switch tlv.Kind {
			case 0x100:
				done = true
			case 0x103:
				network, err := decodeWifiScanEntry(tlv.Value)
				if err != nil {
					return WifiScan{}, err
				}
				if network.SSID == "" {
					continue
				}
				previous, ok := best[network.SSID]
				if !ok && len(best) < maxNetworks || ok && network.RSSI > previous.RSSI {
					best[network.SSID] = network
				}
			}
		}
		if done {
			break
		}
	}
	networks := make([]WifiNetwork, 0, len(best))
	for _, network := range best {
		networks = append(networks, network)
	}
	slices.SortFunc(networks, func(a, b WifiNetwork) int {
		return cmp.Or(cmp.Compare(b.RSSI, a.RSSI), strings.Compare(a.SSID, b.SSID))
	})
	return WifiScan{CurrentSSID: current, Networks: networks, ObservedAt: timestamp(s.now())}, nil
}

// sanitizeCredentialError keeps only our own error values: what a transport says may quote the
// frame it was writing, which holds the password or the key.
func sanitizeCredentialError(err error, code, message string) error {
	var own *Error
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case IsTimeout(err):
		return ErrTimeout
	case errors.As(err, &own):
		return own
	}
	return &Error{Kind: ConnectionError, Code: code, Message: message}
}

// SetWifi joins a 2.4 GHz network (0x0103). Every field of the 0x0106 status is decoded into
// WifiJoin; a device-reported join failure returns that result together with a typed WifiError.
// The password never appears in an error or log.
func (s *Session) SetWifi(ctx context.Context, ssid, password string) (WifiJoin, error) {
	id, err := s.current()
	if err != nil {
		return WifiJoin{}, err
	}
	if !utf8.ValidString(ssid) || len(ssid) < 1 || len(ssid) > 32 {
		return WifiJoin{}, valueError("WIFI_INPUT", "Use a 1–32 byte UTF-8 SSID")
	}
	if !utf8.ValidString(password) || len(password) > 64 {
		return WifiJoin{}, valueError("WIFI_INPUT", "Wi-Fi password must be at most 64 UTF-8 bytes")
	}
	value := append([]byte{byte(len(ssid))}, ssid...)
	value = append(value, byte(len(password)))
	value = append(value, password...)
	frame, err := s.request(ctx, 0x103, scale.EncodeTLV(0x104, value), s.timings.WifiJoin)
	if err != nil {
		err = sanitizeCredentialError(err, "WIFI_NO_RESULT", "Bluetooth did not return a Wi-Fi join result")
		s.logf("Wi-Fi join for SSID %q failed: %v", ssid, err)
		return WifiJoin{}, err
	}
	join, err := s.decodeWifiJoin(frame, ssid, id.spec)
	s.logf("Wi-Fi join for SSID %q: saved=%v err=%v", ssid, join.Saved, err)
	return join, err
}

func lookupTarget(spec firmwareSpec) string {
	if spec.JoinTestsOwner {
		return LookupOwner
	}
	return LookupFactory
}

// Adapted from decode_wifi_connect_reply of OpenThings, custom_components/openthings/ble_ota.py at commit
// 8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114 (MIT).
func (s *Session) decodeWifiJoin(frame scale.Frame, ssid string, spec firmwareSpec) (WifiJoin, error) {
	value, err := frame.Value(0x106)
	if err != nil {
		return WifiJoin{}, err
	}
	if len(value) < 10 {
		return WifiJoin{}, protocolError("Malformed Wi-Fi join status")
	}
	ipLen := int(value[3])
	if ipLen != 0 && ipLen != 4 || 10+ipLen != len(value) {
		return WifiJoin{}, protocolError("Malformed Wi-Fi join status")
	}
	join := WifiJoin{
		SSID: ssid, LookupTarget: lookupTarget(spec),
		WifiCode: int(value[0]), DHCPCode: int(value[1]), DNSCode: int(value[2]),
		ProbeCode: int(value[4+ipLen]), AssociationCode: int(value[5+ipLen]),
		Stamp: binary.BigEndian.Uint32(value[6+ipLen:]), ObservedAt: timestamp(s.now()),
	}
	if ipLen == 4 {
		join.TargetIP = fmt.Sprintf("%d.%d.%d.%d", value[4], value[5], value[6], value[7])
	}
	if join.Stamp >= 0x80000000 && join.Stamp < 0xFFFFFFFF {
		stamp := join.Stamp
		join.TrialStamp = &stamp
	}
	tlvs, _ := frame.TLVs()
	for _, tlv := range tlvs {
		if tlv.Kind != 0x10a || len(tlv.Value) == 0 {
			continue
		}
		n := min(int(tlv.Value[0]), len(tlv.Value)-1)
		if n == 0 {
			continue
		}
		parts := make([]string, n)
		for i := 0; i < n; i++ {
			parts[i] = fmt.Sprintf("%02x", tlv.Value[1+i])
		}
		join.BSSID = strings.Join(parts, ":")
	}
	if err := joinFailure(join, spec); err != nil {
		return join, err
	}
	join.Saved = true
	return join, nil
}

func joinFailure(join WifiJoin, spec firmwareSpec) error {
	if join.WifiCode != 0 {
		switch join.WifiCode {
		case 2:
			return wifiFailure(ErrWifiBadKey, fmt.Sprintf("join %d", join.WifiCode))
		case 3:
			return wifiFailure(ErrWifiNetworkNotFound, fmt.Sprintf("join %d", join.WifiCode))
		case 4:
			return wifiFailure(ErrWifiJoinFailed, "association refused (join 4)")
		case 5:
			return wifiFailure(ErrWifiJoinFailed, "association failed (join 5)")
		case 6:
			return wifiFailure(ErrWifiJoinFailed, "handshake timed out (join 6)")
		default:
			return wifiFailure(ErrWifiJoinFailed, fmt.Sprintf("join %d", join.WifiCode))
		}
	}
	if join.DHCPCode != 0 {
		return wifiFailure(ErrWifiNoAddress, fmt.Sprintf("DHCP %d", join.DHCPCode))
	}
	if join.DNSCode != 0 {
		if spec.JoinTestsOwner {
			return wifiFailure(ErrWifiServerLookup, fmt.Sprintf("lookup %d", join.DNSCode))
		}
		return wifiFailure(ErrWifiFactoryLookup, fmt.Sprintf("lookup %d", join.DNSCode))
	}
	if join.ProbeCode != 0 || join.TargetIP == "" {
		return wifiFailure(ErrWifiServerUnreachable, fmt.Sprintf("probe %d", join.ProbeCode))
	}
	if join.AssociationCode != 0 {
		if join.AssociationCode == 3 {
			return wifiFailure(ErrWifiSaveNotVerified, "setup 3")
		}
		return wifiFailure(ErrWifiAssociationFailed, fmt.Sprintf("setup %d", join.AssociationCode))
	}
	return nil
}

func checkAccount(userID uint32, secret string) error {
	if userID == 0 {
		return valueError("ACCOUNT_SECRET_INPUT", "User number must be at least 1")
	}
	if len(secret) != AccountSecretLen || !isASCII(secret) {
		return valueError("ACCOUNT_SECRET_INPUT", "Account secret must be 32 ASCII characters")
	}
	return nil
}

// SetAccountSecret stores the local account number and 32-character key (0x0134, TLVs 0x0135 and
// 0x0136). The key never appears in an error or log.
//
// The payload is translated from encode_account_secret_set of OpenThings, custom_components/openthings/ble_ota.py at commit
// 8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114 (MIT).
func (s *Session) SetAccountSecret(ctx context.Context, userID uint32, secret string) error {
	if _, err := s.current(); err != nil {
		return err
	}
	if err := checkAccount(userID, secret); err != nil {
		return err
	}
	body := binary.BigEndian.AppendUint32(nil, userID)
	body = append(body, byte(len(secret)))
	body = append(body, secret...)
	payload := scale.EncodeTLV(0x135, body)
	payload = append(payload, scale.EncodeTLV(0x136, append([]byte{byte(len(secret))}, secret...))...)
	_, err := s.request(ctx, 0x134, payload, s.timings.Response)
	if err != nil {
		return sanitizeCredentialError(err, "ACCOUNT_SECRET_NO_RESULT", "Bluetooth did not confirm the account secret")
	}
	return nil
}

// CompleteSetup tells the mat that factory set-up is complete (0x0113).
func (s *Session) CompleteSetup(ctx context.Context) (Completion, error) {
	if _, err := s.current(); err != nil {
		return Completion{}, err
	}
	if _, err := s.request(ctx, 0x113, nil, s.timings.Response); err != nil {
		return Completion{}, err
	}
	return Completion{Acknowledged: true}, nil
}

// Reboot sends 0x0151 and waits briefly for the mat to drop the link. A link that
// stays up, or a request that could not be written, is reported in the result.
func (s *Session) Reboot(ctx context.Context) (RebootResult, error) {
	if _, err := s.current(); err != nil {
		return RebootResult{}, err
	}
	return s.reboot(ctx)
}

func (s *Session) reboot(ctx context.Context) (RebootResult, error) {
	var result RebootResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	payload := scale.EncodeTLV(0x98a, []byte{0, 0, 0, 0})
	packet, _ := scale.Encode(0x151, payload)
	s.purge()
	if err := s.send(ctx, packet); err != nil {
		result.Disconnected = s.linkIsDown()
		if errors.Is(err, context.Canceled) {
			return result, err
		}
		return result, ctx.Err()
	}
	result.RequestSent = true
	_, err := s.wait(ctx, 0x151, s.timings.RebootReply, func(f scale.Frame) (bool, error) {
		return f.Command == 0x151, nil
	})
	result.Acknowledged = err == nil
	switch {
	case ctx.Err() != nil:
		return result, ctx.Err()
	case errors.Is(err, ErrDisconnected):
		result.Disconnected = true
		return result, nil
	case err != nil && !IsTimeout(err):
		return result, err
	}
	// The reply may be lost if the mat reboots at once. The mat can also stay connected.
	result.Disconnected, err = s.waitDisconnected(ctx, s.timings.RebootDisconnect)
	return result, cmp.Or(err, ctx.Err())
}

// Disconnect asks the mat to disconnect cleanly (0x0110). A link that drops before the
// acknowledgment is treated as success.
func (s *Session) Disconnect(ctx context.Context) error {
	if _, err := s.current(); err != nil {
		return err
	}
	_, err := s.request(ctx, 0x110, nil, s.timings.Response)
	if err != nil && !errors.Is(err, ErrDisconnected) {
		return err
	}
	return nil
}
