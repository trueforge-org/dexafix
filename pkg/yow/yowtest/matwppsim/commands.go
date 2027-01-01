package matwppsim

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net"
	"strings"
	"time"
)

func (l *link) handleLocked(command uint16, payload []byte) {
	if command == l.m.faults.DropCommand {
		l.suppress = true
		defer func() { l.suppress = false }()
	}
	if command == l.m.faults.ErrorCommand {
		l.refuseLocked(command, errRejected)
		return
	}
	// A mat that was linked when the link opened answers nothing but the identity request.
	if l.locked && command != cmdProbe && command != cmdChallenge {
		l.refuseLocked(command, errRejected)
		return
	}
	switch command {
	case cmdProbe:
		l.probeLocked()
	case cmdChallenge:
		l.signInLocked(payload)
	case cmdMTU:
		l.replyLocked(cmdMTU, tlv(tlvMaxPacket, u16(l.m.maxWrite())))
	case cmdWifiSaved:
		l.wifiSavedLocked()
	case cmdWifiScan:
		l.wifiScanLocked(payload)
	case cmdWifiJoin:
		l.wifiJoinLocked(payload)
	case cmdAccountSecret:
		l.accountSecretLocked(payload)
	case cmdComplete:
		l.completeSetupLocked()
	case cmdReboot:
		l.rebootLocked(payload)
	case cmdDisconnect:
		l.disconnectLocked(payload)
	case cmdOwner:
		l.ownerLocked(payload)
	case cmdOTAStart:
		l.otaStartLocked(payload)
	default:
		l.refuseLocked(command, errUnknownCommand)
	}
}

func (l *link) probeLocked() {
	st := l.m.State()
	if st.Linked {
		l.m.event("probe", "linked", true)
		l.replyLocked(cmdChallenge, tlv(tlvChallenge, append(text(strings.ToLower(st.MAC)), text(string(challenge()))...)))
		return
	}
	l.m.event("probe", "linked", false)
	l.identityLocked(st)
}

func challenge() []byte {
	out := make([]byte, 16)
	for i := range out {
		out[i] = byte(i + 1)
	}
	return out
}

func proof(challenge []byte, mac, secret string) []byte {
	sum := sha1.Sum([]byte(string(challenge) + mac + secret))
	return sum[:]
}

// signInLocked takes the host's answer and challenge. A right answer unlocks the link: the mat
// proves itself and then sends its identity in a frame of its own.
func (l *link) signInLocked(payload []byte) {
	st := l.m.State()
	mac := strings.ToLower(st.MAC)
	answer, ok1 := value(payload, tlvProof)
	back, ok2 := value(payload, tlvChallenge)
	gotMAC, rest, ok3 := lengthPrefixed(back)
	theirs, rest, ok4 := lengthPrefixed(rest)
	if !ok1 || !ok2 || !ok3 || !ok4 || len(rest) != 0 || gotMAC != mac || st.AccountSecret == "" ||
		!bytes.Equal(answer, text(string(proof(challenge(), mac, st.AccountSecret)))) {
		l.refuseLocked(cmdChallenge, errSignIn)
		return
	}
	own := proof([]byte(theirs), mac, st.AccountSecret)
	if l.m.faults.BadProof {
		own[0] ^= 1
	}
	l.locked = false
	l.m.event("sign_in")
	l.replyLocked(cmdChallenge, tlv(tlvProof, text(string(own))))
	l.identityLocked(st)
}

func (l *link) identityLocked(st State) {
	number := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	data := []byte{0, 1, 0, 0x3f}
	data = append(data, text("Sleep")...)
	data = append(data, text(strings.ToLower(st.MAC))...)
	data = append(data, text(st.Secret)...)
	data = append(data, number(0xffffff)...)
	data = append(data, text("matwppsim")...)
	data = append(data, number(uint32(st.Bootloader))...)
	data = append(data, number(uint32(st.Firmware))...)
	data = append(data, number(0)...)
	factory := byte(1)
	if st.SetupComplete {
		factory = 0
	}
	reply := append(tlv(tlvProbeReply, data), tlv(tlvFactoryState, []byte{factory})...)
	l.replyLocked(cmdProbe, reply)
}

func (l *link) wifiSavedLocked() {
	st := l.m.State()
	if st.SSID == "" {
		l.replyLocked(cmdWifiSaved, nil)
		return
	}
	l.m.event("wifi_saved", "ssid", st.SSID)
	l.replyLocked(cmdWifiSaved, tlv(tlvWifi, append(text(st.SSID), text(st.Password)...)))
}

func (l *link) wifiScanLocked(payload []byte) {
	if _, ok := value(payload, tlvScanRequest); !ok {
		l.refuseLocked(cmdWifiScan, errRejected)
		return
	}
	l.m.event("wifi_scan")
	for _, network := range l.m.networks {
		entry := append(text(network.SSID), byte(int8(network.RSSI)))
		entry = append(entry, byte(network.AuthFlags>>8), byte(network.AuthFlags))
		l.replyLocked(cmdWifiScan, tlv(tlvWifiScanEntry, entry))
	}
	l.replyLocked(cmdWifiScan, nil)
}

func wifiStatus(wifi, dhcp, dns byte, ip []byte, probe, association byte, stamp uint32) []byte {
	out := []byte{wifi, dhcp, dns, byte(len(ip))}
	out = append(out, ip...)
	out = append(out, probe, association)
	return binary.BigEndian.AppendUint32(out, stamp)
}

func (l *link) ownerTargetIP(host string, ownerLookup bool) []byte {
	if !ownerLookup {
		return []byte{192, 0, 2, 99}
	}
	hostPart, _, _ := strings.Cut(host, ":")
	if ip := net.ParseIP(hostPart).To4(); ip != nil {
		return ip
	}
	return []byte{192, 0, 2, 10}
}

func (l *link) wifiJoinLocked(payload []byte) {
	raw, ok := value(payload, tlvWifi)
	if !ok {
		l.refuseLocked(cmdWifiJoin, errRejected)
		return
	}
	ssid, rest, ok1 := lengthPrefixed(raw)
	password, rest, ok2 := lengthPrefixed(rest)
	if !ok1 || !ok2 || len(rest) != 0 || ssid == "" {
		l.refuseLocked(cmdWifiJoin, errRejected)
		return
	}
	replyStatus := func(wifi, dhcp, dns byte, ip []byte, probe, association byte, stamp uint32, saved bool) {
		payload := tlv(tlvWifiResult, wifiStatus(wifi, dhcp, dns, ip, probe, association, stamp))
		if saved {
			bssid := []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66}
			payload = append(payload, tlv(tlvBSSID, append([]byte{6}, bssid...))...)
		}
		l.replyLocked(cmdWifiJoin, payload)
		l.m.event("wifi", "ssid", ssid, "saved", saved, "wifi", int(wifi), "dhcp", int(dhcp),
			"dns", int(dns), "probe", int(probe), "association", int(association))
	}
	var network *WifiNetwork
	for i := range l.m.networks {
		if l.m.networks[i].SSID == ssid {
			network = &l.m.networks[i]
			break
		}
	}
	if network == nil {
		replyStatus(3, 1, 255, nil, 255, 255, 0xffffffff, false)
		return
	}
	if password != network.Password {
		replyStatus(2, 1, 255, nil, 255, 255, 0xffffffff, false)
		return
	}
	st := l.m.State()
	if l.m.dhcpFails {
		replyStatus(0, 1, 255, nil, 255, 255, 0xffffffff, false)
		return
	}
	ownerLookup := l.m.ownerLookup()
	if l.m.dnsFails || ownerLookup && st.ServerHost == "" {
		replyStatus(0, 0, 1, nil, 255, 255, 0xffffffff, false)
		return
	}
	ip := l.ownerTargetIP(st.ServerHost, ownerLookup)
	probeCode := byte(0)
	if l.m.serverRefuses {
		probeCode = 2
	} else if l.m.serverUnreach {
		probeCode = 1
	}
	if probeCode != 0 {
		replyStatus(0, 0, 0, ip, probeCode, 255, 0xffffffff, false)
		return
	}
	if l.m.wifiSaveCode != 0 {
		replyStatus(0, 0, 0, ip, 0, byte(l.m.wifiSaveCode), 0xffffffff, false)
		return
	}
	stamp := l.m.trialStamp
	if stamp == 0 {
		stamp = 0xffffffff
	}
	replyStatus(0, 0, 0, ip, 0, 0, stamp, true)
	l.m.update(func(s *State) { s.SSID, s.Password = ssid, password })
}

type ownerWrite struct {
	id, mode, length byte
	host             []byte
}

const maxHost = 48

func (l *link) ownerLocked(payload []byte) {
	if !l.m.patched() {
		l.refuseLocked(cmdOwner, errUnknownCommand)
		return
	}
	v, ok := value(payload, tlvOwner)
	if !ok || len(v) < 3 || v[0] != 1 {
		l.refuseLocked(cmdOwner, errRejected)
		return
	}
	answer := func(data ...byte) { l.replyLocked(cmdOwner, tlv(tlvOwner, data)) }
	op, w := v[1], l.owner
	switch {
	case op == 5:
		st := l.m.State()
		if st.ServerHost == "" {
			answer(1, 5, 2, 0, 0)
			return
		}
		offset := min(int(v[2]), len(st.ServerHost))
		mode := byte(0)
		if st.ServerScheme == "https" {
			mode = 1
		}
		piece := st.ServerHost[offset:min(offset+6, len(st.ServerHost))]
		answer(append([]byte{1, 5, 0, mode, byte(len(st.ServerHost))}, piece...)...)
	case op == 2 && len(v) == 5 && v[4] >= 1 && v[4] <= maxHost && (v[3] == 0 || v[3] == 1):
		l.owner = &ownerWrite{id: v[2], mode: v[3], length: v[4]}
		answer(1, 2, 0, v[3], 0)
	case op == 3 && w != nil && v[2] == w.id && len(v) >= 6 && int(v[3]) == len(w.host) &&
		int(v[4]) == len(v)-5 && len(w.host)+int(v[4]) <= int(w.length):
		w.host = append(w.host, v[5:]...)
		answer(1, 3, 0, w.mode, 0)
	case op == 4 && w != nil && v[2] == w.id && len(w.host) == int(w.length):
		host, scheme := string(w.host), "http"
		if w.mode == 1 {
			scheme = "https"
		}
		l.m.update(func(s *State) { s.ServerHost, s.ServerScheme = host, scheme })
		l.m.event("server", "host", host, "transport", scheme)
		l.owner = nil
		answer(1, 4, 0, w.mode, 0)
	default:
		l.refuseLocked(cmdOwner, errRejected)
	}
}

func (l *link) accountSecretLocked(payload []byte) {
	user, ok1 := value(payload, tlvAccountUser)
	key, ok2 := value(payload, tlvAccountKey)
	if !ok1 || !ok2 || len(user) < 5 || len(key) < 1 {
		l.refuseLocked(cmdAccountSecret, errRejected)
		return
	}
	userID := binary.BigEndian.Uint32(user[:4])
	n := int(user[4])
	if userID == 0 || n < 1 || n > 32 || len(user) != 5+n {
		l.refuseLocked(cmdAccountSecret, errRejected)
		return
	}
	secret := user[5:]
	if int(key[0]) != n || len(key) != 1+n || !bytes.Equal(key[1:], secret) {
		l.refuseLocked(cmdAccountSecret, errRejected)
		return
	}
	l.m.update(func(s *State) {
		s.UserID, s.AccountSecret, s.Linked = userID, string(secret), true
		if l.m.faults.OtherKey {
			s.AccountSecret = strings.Repeat("x", len(secret))
		}
	})
	l.m.event("account_secret", "userId", userID)
	l.replyLocked(cmdAccountSecret, nil)
}

func (l *link) completeSetupLocked() {
	l.setupOK = true
	l.replyLocked(cmdComplete, nil)
}

func (l *link) finishSetupLocked() {
	if l.setupOK {
		l.setupOK = false
		l.m.update(func(s *State) {
			s.SetupComplete = true
			if l.m.faults.ForgetSettings {
				s.Linked, s.UserID, s.AccountSecret = false, 0, ""
				s.ServerHost, s.ServerScheme, s.SSID, s.Password = "", "", "", ""
			}
		})
		l.m.event("setup_complete")
	}
}

func (l *link) rebootLocked(payload []byte) {
	delay, ok := value(payload, tlvRebootDelay)
	if !ok || len(delay) != 4 {
		l.refuseLocked(cmdReboot, errRejected)
		return
	}
	delayMS := binary.BigEndian.Uint32(delay)
	if l.setupOK {
		// In the final setup state the mat acknowledges reboot but waits for link down.
		l.m.event("reboot_ignored", "delayMs", delayMS)
		l.replyLocked(cmdReboot, nil)
		return
	}
	l.m.update(func(s *State) { s.Reboots++ })
	l.m.event("reboot", "delayMs", delayMS)
	l.replyLocked(cmdReboot, nil)
	l.closed = true
}

func (l *link) disconnectLocked(payload []byte) {
	if len(payload) != 0 {
		l.refuseLocked(cmdDisconnect, errRejected)
		return
	}
	l.m.event("disconnect_cmd")
	l.finishSetupLocked()
	l.replyLocked(cmdDisconnect, nil)
	l.closed = true
}

type transfer struct {
	size, chunks, acks int
	image              []byte
}

type transferResult struct {
	target, size int
	digest       string
}

func (l *link) otaStartLocked(payload []byte) {
	v, ok := value(payload, tlvOTAStart)
	if !ok || len(v) != 5 || v[0] != 0 {
		l.refuseLocked(cmdOTAStart, errRejected)
		return
	}
	size := int(binary.BigEndian.Uint32(v[1:]))
	if size < 1 || size > maxImage {
		l.refuseLocked(cmdOTAStart, errRejected)
		return
	}
	l.m.event("ota_start", "size", size)
	l.ota = &transfer{size: size}
	l.pending = nil
	offered := l.m.maxWrite()
	l.replyLocked(cmdOTAStart, append(append([]byte{0}, u16(offered)...), byte(l.m.window)))
}

func (l *link) chunkLocked(data []byte) {
	t := l.ota
	t.image = append(t.image, data...)
	t.chunks++
	if f := l.m.faults; f.DisconnectAfter > 0 && len(t.image) >= f.DisconnectAfter {
		l.ota = nil
		l.closed = true
		l.m.event("ota_cancelled", "reason", "link lost")
		return
	}
	if len(t.image) > t.size {
		l.ota = nil
		l.closed = true
		l.m.event("ota_cancelled", "reason", "too many bytes")
		return
	}
	if t.chunks%l.m.window == 0 {
		t.acks++
		if t.acks != l.m.faults.DropAck {
			l.replyLocked(cmdOTAAck, nil)
		}
	}
	if len(t.image) < t.size {
		return
	}
	sum := sha256.Sum256(t.image)
	digest := hex.EncodeToString(sum[:])
	l.ota = nil
	l.pending = &transferResult{target: l.m.target, size: t.size, digest: digest}
	l.replyLocked(cmdOTADone, nil)
	if l.closed {
		l.pending = nil
		l.m.event("ota_cancelled", "reason", "host disconnected")
		return
	}
	if l.m.faults.NoSelfDisconnect {
		return
	}
	l.timer = time.AfterFunc(l.m.postFlashDelay, l.selfDisconnect)
}
