package wppsim

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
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

// Serve answers bridges on l until l is closed, then closes their links and returns.
func (s *Scale) Serve(l net.Listener) error {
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
		c, err := l.Accept()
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
			s.serveConn(c)
		})
	}
}

func (s *Scale) serveConn(c net.Conn) {
	kind, _, err := readMessage(c)
	if err != nil || (kind != msgScan && kind != msgConnect) {
		return
	}
	hello, _ := json.Marshal(s.Hello())
	if kind == msgScan {
		s.event("scan")
		_ = writeMessage(c, msgHello, hello)
		return
	}
	s.event("connect")
	defer s.event("disconnect")
	if writeMessage(c, msgHello, hello) != nil {
		return
	}
	l := &link{s: s, c: c}
	for !l.closed {
		kind, data, err := readMessage(c)
		if err != nil || kind != msgWrite {
			return
		}
		keys := []any{"hex", hex.EncodeToString(data), "ota", l.ota != nil}
		if s.classic {
			keys = append(keys, "serial", true)
		}
		s.event("write", keys...)
		l.receive(data)
	}
}

// link is one Bluetooth connection: what is half received dies with it.
type link struct {
	s      *Scale
	c      net.Conn
	closed bool
	buffer []byte
	ota    *transfer
	owner  *ownerWrite
	serial []byte // of a Classic stream, what is not yet a whole packet
	probed bool   // an identity probe was left unanswered
}

func (l *link) receive(data []byte) {
	if l.s.classic {
		l.stream(data)
		return
	}
	l.take(data)
}

// stream reads the packets of the serial stream: a reset is echoed and forgets a half received frame,
// and the bytes of a data packet are a piece of the WPP stream, or of the image.
func (l *link) stream(data []byte) {
	l.serial = append(l.serial, data...)
	for !l.closed && len(l.serial) >= 2 {
		if l.serial[0] != 1 || l.serial[1] > 1 {
			l.closed = true
			return
		}
		if l.serial[1] == 0 {
			l.serial, l.buffer = l.serial[2:], nil
			if !l.s.faults.NoResetEcho {
				l.send([]byte{1, 0})
			}
			continue
		}
		if len(l.serial) < 4 {
			return
		}
		n := int(binary.BigEndian.Uint16(l.serial[2:]))
		if n < 1 || n > maxPayload {
			l.closed = true
			return
		}
		if len(l.serial) < 4+n {
			return
		}
		piece := slices.Clone(l.serial[4 : 4+n])
		l.serial = l.serial[4+n:]
		l.take(piece)
	}
}

// take handles a piece of the WPP stream, or of the image during an update.
func (l *link) take(data []byte) {
	if l.ota != nil {
		l.chunk(data)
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
		l.handle(command, payload)
	}
}

// notify sends one frame: over Classic in data packets of the serial stream, several when the replies
// are fragmented on purpose.
func (l *link) notify(data []byte) {
	if l.s.classic {
		size := maxPayload
		if f := l.s.faults.Fragment; f > 0 {
			size = f
		}
		var stream []byte
		for piece := range slices.Chunk(data, size) {
			stream = binary.BigEndian.AppendUint16(append(stream, 1, 1), uint16(len(piece)))
			stream = append(stream, piece...)
		}
		data = stream
	}
	l.send(data)
}

// send writes bytes to the bridge, in pieces when the notification is too small for them (or on
// purpose).
func (l *link) send(data []byte) {
	size := l.s.maxWrite()
	if f := l.s.faults.Fragment; f > 0 {
		size = f
	}
	for piece := range slices.Chunk(data, size) {
		if writeMessage(l.c, msgNotify, piece) != nil {
			l.closed = true
			return
		}
	}
}

func (l *link) reply(command uint16, payload []byte) {
	if command == l.s.faults.WrongReplyCommand {
		command |= 0x8000
	}
	l.notify(frame(command, payload))
}

func (l *link) refuse(command uint16, code int32) {
	l.s.event("refused", "command", command, "code", code)
	v := binary.BigEndian.AppendUint16(nil, command)
	v = binary.BigEndian.AppendUint32(v, uint32(code))
	l.notify(frame(cmdError, tlv(tlvError, v)))
}
