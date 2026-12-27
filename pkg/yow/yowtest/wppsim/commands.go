package wppsim

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
)

func (l *link) handle(command uint16, payload []byte) {
	if command == l.s.faults.ErrorCommand {
		l.refuse(command, errRejected)
		return
	}
	switch command {
	case cmdProbe:
		if l.s.faults.DropProbe && l.s.classic && !l.probed {
			l.probed = true
			return
		}
		l.probe()
	case cmdMTU:
		if l.s.classic { // no Classic firmware is asked for it
			l.refuse(command, errUnknownCommand)
			return
		}
		l.mtu()
	case cmdOwner:
		if !l.s.owner() {
			l.refuse(command, errUnknownCommand)
			return
		}
		if l.s.ws() {
			l.classicServer(payload)
			return
		}
		l.server(payload)
	case cmdReadWiFi:
		l.readWiFi()
	case cmdJoinWiFi:
		l.joinWiFi(payload)
	case cmdTime:
		l.time(payload)
	case cmdComplete:
		l.s.update(func(s *State) { s.SetupComplete = true })
		l.s.event("setup_complete")
		l.reply(command, nil)
		l.closed = true // the scale leaves set-up mode
	case cmdOTAStart:
		l.start(payload)
	default:
		l.refuse(command, errUnknownCommand)
	}
}

func (l *link) probe() {
	s, st := l.s, l.s.State()
	bootloader := s.profile.bootloader
	if s.faults.Unsupported {
		bootloader = 99
	}
	number := func(out []byte, v int) []byte { return binary.BigEndian.AppendUint32(out, uint32(v)) }
	data := []byte{0, 0, 0, 0}
	data = append(data, text(s.profile.name)...)
	data = append(data, text(strings.ToLower(st.MAC))...)
	data = append(data, text(s.secret)...)
	hardware := 0xFFFFFF
	if s.ws() {
		hardware = 0 // not checked of a WS-30 or WS-50
	}
	data = number(data, hardware)
	data = append(data, text("wppsim-"+st.Model)...)
	data = number(data, bootloader)
	data = number(data, st.Firmware)
	data = number(data, 1) // rescue version
	l.reply(cmdProbe, tlv(tlvProbeReply, data))
}

// mtu tells the largest packet. Body Smart also tells the payload of the link.
func (l *link) mtu() {
	if l.s.State().Model != "WBS13" {
		l.reply(cmdMTU, tlv(tlvMaxPacket, u16(l.s.maxWrite())))
		return
	}
	l.reply(cmdMTU, append(tlv(tlvMaxPacket, u16(512)), tlv(tlvPayload, u16(l.s.maxWrite()))...))
}

// ownerWrite is a server being written in pieces.
type ownerWrite struct {
	id, mode, length byte
	host             []byte
}

// server is the owner command of YOW's firmware: 5 reads the stored server from an offset, 2 begins
// a write, 3 adds a piece and 4 stores it.
func (l *link) server(payload []byte) {
	v, ok := value(payload, cmdOwner)
	if !ok || len(v) < 3 || v[0] != 1 {
		l.refuse(cmdOwner, errRejected)
		return
	}
	answer := func(data ...byte) { l.reply(cmdOwner, tlv(cmdOwner, data)) }
	op, w := v[1], l.owner
	switch {
	case op == 5:
		st := l.s.State()
		if st.ServerHost == "" {
			answer(1, 5, 2, 0, 0)
			return
		}
		offset, mode := min(int(v[2]), len(st.ServerHost)), byte(0)
		if st.ServerScheme == "https" {
			mode = 1
		}
		piece := st.ServerHost[offset:min(offset+6, len(st.ServerHost))]
		answer(append([]byte{1, 5, 0, mode, byte(len(st.ServerHost))}, piece...)...)
	case op == 2 && len(v) == 5 && v[4] >= 1 && v[4] <= hostLimit && (v[3] == 0 || v[3] == 1 && l.s.State().Firmware >= l.s.profile.httpsFrom):
		l.owner = &ownerWrite{id: v[2], mode: v[3], length: v[4]}
		answer(1, 2, 0, v[3], 0)
	case op == 3 && w != nil && v[2] == w.id && len(v) >= 6 && int(v[3]) == len(w.host) && int(v[4]) == len(v)-5 && len(w.host)+int(v[4]) <= int(w.length):
		w.host = append(w.host, v[5:]...)
		answer(1, 3, 0, w.mode, 0)
	case op == 4 && w != nil && v[2] == w.id && len(w.host) == int(w.length):
		host, scheme := string(w.host), "http"
		if w.mode == 1 {
			scheme = "https"
		}
		l.s.update(func(s *State) { s.ServerHost, s.ServerScheme = host, scheme })
		l.s.event("server", "host", host, "transport", scheme)
		l.owner = nil
		answer(1, 4, 0, w.mode, 0)
	default:
		l.refuse(cmdOwner, errRejected)
	}
}

// classicServer is the owner command of the WS-30 and WS-50: one command reads the stored server (0)
// and one writes it (1). They take plain HTTP only.
func (l *link) classicServer(payload []byte) {
	v, ok := value(payload, cmdOwner)
	if !ok || len(v) < 3 || v[0] != 1 {
		l.refuse(cmdOwner, errRejected)
		return
	}
	answer := func(data ...byte) { l.reply(cmdOwner, tlv(cmdOwner, data)) }
	switch op, n := v[1], int(v[2]); {
	case op == 0 && len(v) == 3:
		host := l.s.State().ServerHost
		if host == "" {
			answer(1, 0, 2, 0)
			return
		}
		answer(append([]byte{1, 0, 0, byte(len(host))}, host...)...)
	case op == 1 && n >= 1 && n <= classicHostLimit && len(v) == 3+n:
		host := string(v[3:])
		l.s.update(func(s *State) { s.ServerHost, s.ServerScheme = host, "http" })
		l.s.event("server", "host", host, "transport", "http")
		answer(append([]byte{1, 1, 0, byte(n)}, host...)...)
	default:
		l.refuse(cmdOwner, errRejected)
	}
}

// readWiFi tells the stored network, without its password but on a WS-30 or WS-50, whose reply holds
// it. With none stored the reply is empty.
func (l *link) readWiFi() {
	st := l.s.State()
	ssid := st.SSID
	if ssid == "" {
		l.reply(cmdReadWiFi, nil)
		return
	}
	password := ""
	if l.s.ws() {
		password = st.Password
	}
	l.reply(cmdReadWiFi, tlv(tlvWiFi, append(text(ssid), text(password)...)))
}

func (l *link) joinWiFi(payload []byte) {
	v, _ := value(payload, tlvWiFi)
	ssid, rest, ok := lengthPrefixed(v)
	password, rest, ok2 := lengthPrefixed(rest)
	if !ok || !ok2 || len(rest) != 0 || ssid == "" {
		l.refuse(cmdJoinWiFi, errRejected)
		return
	}
	l.s.update(func(s *State) { s.SSID, s.Password = ssid, password })
	l.s.event("wifi", "ssid", ssid, "password", password)
	l.reply(cmdJoinWiFi, tlv(tlvWiFiResult, []byte{0, 0}))
}

func (l *link) time(payload []byte) {
	v, _ := value(payload, cmdTime)
	if len(v) != 16 {
		l.refuse(cmdTime, errRejected)
		return
	}
	n := func(i int) uint32 { return binary.BigEndian.Uint32(v[4*i:]) }
	l.s.update(func(s *State) { s.UTC = n(0) })
	l.s.event("time", "utc", n(0), "goff", int32(n(1)), "dst", n(2), "ngoff", int32(n(3)))
	l.reply(cmdTime, nil)
}

// transfer is a firmware update in progress.
type transfer struct {
	size, chunks, acks int
	image              []byte
}

// maxImage is above the largest firmware image.
const maxImage = 2 << 20

func (l *link) start(payload []byte) {
	v, _ := value(payload, cmdOTAStart)
	if len(v) != 5 || v[0] != 0 {
		l.refuse(cmdOTAStart, errRejected)
		return
	}
	size := int(binary.BigEndian.Uint32(v[1:]))
	if size < 1 || size > maxImage {
		l.refuse(cmdOTAStart, errRejected)
		return
	}
	l.s.event("ota_start", "size", size)
	l.ota = &transfer{size: size}
	// Not a TLV: a status byte, the chunk size and the window. A Classic scale names its own chunk
	// size whatever the link takes.
	packet := l.s.profile.packet
	if packet == 0 {
		packet = l.s.maxWrite()
	}
	l.reply(cmdOTAStart, append(append([]byte{0}, u16(packet)...), byte(l.s.profile.window)))
}

// chunk takes one raw piece of the image. After the last one the scale runs the new version and
// restarts, which drops the link.
func (l *link) chunk(data []byte) {
	t, f := l.ota, l.s.faults
	t.image = append(t.image, data...)
	t.chunks++
	if len(t.image) > t.size || f.DisconnectAfter > 0 && len(t.image) >= f.DisconnectAfter {
		l.closed = true
		return
	}
	if t.chunks%l.s.profile.window == 0 {
		t.acks++
		if t.acks != f.DropAck {
			l.reply(cmdOTAAck, nil)
		}
	}
	if len(t.image) < t.size {
		return
	}
	sum := sha256.Sum256(t.image)
	digest := hex.EncodeToString(sum[:])
	l.s.update(func(s *State) { s.Firmware, s.ImageSize, s.ImageSHA256 = l.s.target, t.size, digest })
	l.s.event("ota", "size", t.size, "sha256", digest, "firmware", l.s.target)
	l.reply(cmdOTADone, nil)
	l.closed = true
}
