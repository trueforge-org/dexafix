package matwppsim

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"time"
)

// The message types of the TCP protocol.
const (
	msgScan    = 'S'
	msgConnect = 'C'
	msgHello   = 'H'
	msgWrite   = 'W'
	msgNotify  = 'N'

	// maxMessage is above the largest ATT write.
	maxMessage = 4096
)

func readMessage(r io.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > maxMessage {
		return 0, nil, fmt.Errorf("a message of %d bytes is too large", n)
	}
	data := make([]byte, n)
	_, err := io.ReadFull(r, data)
	return head[0], data, err
}

func writeMessage(w io.Writer, kind byte, data []byte) error {
	out := binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(data)))
	_, err := w.Write(append(out, data...))
	return err
}

// Serve answers clients on ln until it is closed, then closes their links and returns.
func (m *Mat) Serve(ln net.Listener) error {
	var (
		mu    sync.Mutex
		conns = map[net.Conn]bool{}
		wg    sync.WaitGroup
	)
	defer func() {
		mu.Lock()
		for c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
		wg.Wait()
	}()
	for {
		c, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		} else if err != nil {
			return err
		}
		mu.Lock()
		conns[c] = true
		mu.Unlock()
		wg.Go(func() {
			defer func() {
				_ = c.Close()
				mu.Lock()
				delete(conns, c)
				mu.Unlock()
			}()
			m.serveConn(c)
		})
	}
}

func (m *Mat) serveConn(c net.Conn) {
	kind, _, err := readMessage(c)
	if err != nil || (kind != msgScan && kind != msgConnect) {
		return
	}
	hello, _ := json.Marshal(m.Hello())
	if kind == msgScan {
		m.event("scan")
		_ = writeMessage(c, msgHello, hello)
		return
	}
	m.event("connect")
	defer m.event("disconnect")
	if writeMessage(c, msgHello, hello) != nil {
		return
	}
	l := &link{m: m, c: c, locked: m.State().Linked}
	defer l.HostDisconnected()
	for !l.isClosed() {
		kind, data, err := readMessage(c)
		if err != nil || kind != msgWrite {
			return
		}
		l.receive(data)
	}
}

// link is one Bluetooth connection: what is half received dies with it.
type link struct {
	m *Mat
	c net.Conn

	mu       sync.Mutex
	closed   bool
	buffer   []byte
	ota      *transfer
	pending  *transferResult
	timer    *time.Timer
	owner    *ownerWrite
	suppress bool
	locked   bool // the mat was linked when the link opened
	setupOK  bool // the mat is waiting for the setup link to end
}

func (l *link) isClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

// receive takes one ATT write. It is one raw image chunk during an update, otherwise pieces of
// WPP frames.
func (l *link) receive(data []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	if l.ota != nil {
		l.chunkLocked(data)
		return
	}
	l.buffer = append(l.buffer, data...)
	for !l.closed && len(l.buffer) >= 5 {
		command, n := binary.BigEndian.Uint16(l.buffer[1:]), int(binary.BigEndian.Uint16(l.buffer[3:]))
		if l.buffer[0] != 1 || n > maxPayload {
			l.closed = true
			return
		}
		if len(l.buffer) < 5+n {
			return
		}
		payload := slices.Clone(l.buffer[5 : 5+n])
		l.buffer = l.buffer[5+n:]
		l.handleLocked(command, payload)
	}
}

func (l *link) notifyLocked(data []byte) {
	size := l.m.maxWrite()
	if f := l.m.faults.Fragment; f > 0 {
		size = f
	}
	for len(data) > 0 {
		n := min(size, len(data))
		if writeMessage(l.c, msgNotify, data[:n]) != nil {
			l.closed = true
			return
		}
		data = data[n:]
	}
}

func (l *link) replyLocked(command uint16, payload []byte) {
	if l.suppress {
		return
	}
	if command == l.m.faults.WrongReplyCommand {
		command |= 0x8000
	}
	l.notifyLocked(frame(command, payload))
}

func (l *link) refuseLocked(command uint16, code int32) {
	l.m.event("refused", "command", command, "code", code)
	v := binary.BigEndian.AppendUint16(nil, command)
	v = binary.BigEndian.AppendUint32(v, uint32(code))
	l.replyLocked(cmdError, tlv(tlvError, v))
}

// HostDisconnected is the host letting go of the link. Before the mat has rebooted itself after
// 0x0403 (or during a transfer) that cancels the update.
func (l *link) HostDisconnected() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.finishSetupLocked()
	if l.closed {
		return
	}
	l.closed = true
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	if l.ota != nil || l.pending != nil {
		l.ota, l.pending = nil, nil
		l.m.event("ota_cancelled", "reason", "host disconnected")
	}
}

// selfDisconnect is the mat dropping the link by itself after its post-flash delay: only now is the
// new image applied.
func (l *link) selfDisconnect() {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.closed = true
	pending := l.pending
	l.pending = nil
	l.timer = nil
	l.mu.Unlock()
	if pending != nil {
		l.m.update(func(s *State) {
			s.Firmware, s.ImageSize, s.ImageSHA256 = pending.target, pending.size, pending.digest
		})
		l.m.event("ota", "size", pending.size, "sha256", pending.digest, "firmware", pending.target)
	}
	_ = l.c.Close()
}
