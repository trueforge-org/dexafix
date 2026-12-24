// Package tcpscale is a scale.Backend over TCP, for testing the bridge against a simulated scale.
// Each message is one type byte, the length as a big-endian uint32 and the payload. To scan, the
// client sends 'S' and the server answers one 'H' and closes. To connect, the client sends 'C' and
// the server answers 'H', after which the connection is the BLE link: 'W' from the client is one ATT
// write and 'N' from the server one notification. Closing the connection disconnects. The 'H' payload
// is the JSON of Hello.
package tcpscale

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// MaxMessage is the biggest payload accepted or sent.
const MaxMessage = 64 << 10

// Hello describes the simulated scale.
type Hello struct {
	DeviceID       string `json:"deviceId"`
	Name           string `json:"name"`
	RSSI           *int   `json:"rssi"`
	ModelCandidate string `json:"modelCandidate"`
	WPPProfile     string `json:"wppProfile"`
	IdentityOnly   bool   `json:"identityOnly"`
	MaxWrite       int    `json:"maxWrite"`
}

// Backend connects to the simulator at one address.
type Backend struct {
	address string
	mu      sync.Mutex
	seen    string // the device of the last scan
}

var _ scale.Backend = (*Backend)(nil)

// New returns a backend for the simulator listening on address (host:port).
func New(address string) *Backend { return &Backend{address: address} }

func writeMessage(w io.Writer, kind byte, payload []byte) error {
	if len(payload) > MaxMessage {
		return errors.New("tcpscale: message too large")
	}
	b := binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(payload)))
	_, err := w.Write(append(b, payload...))
	return err
}

func readMessage(r io.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > MaxMessage {
		return 0, nil, errors.New("tcpscale: message too large")
	}
	payload := make([]byte, n)
	_, err := io.ReadFull(r, payload)
	return head[0], payload, err
}

// open dials, asks and reads the hello. The connection is returned open.
func (b *Backend) open(ctx context.Context, request byte) (net.Conn, Hello, error) {
	var hello Hello
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", b.address)
	if err != nil {
		return nil, hello, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	err = func() error {
		if err := writeMessage(conn, request, nil); err != nil {
			return err
		}
		kind, payload, err := readMessage(conn)
		if err != nil {
			return err
		}
		if kind != 'H' {
			return fmt.Errorf("tcpscale: unexpected message %q", kind)
		}
		return json.Unmarshal(payload, &hello)
	}()
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		return nil, hello, err
	}
	return conn, hello, nil
}

// Scan reports the one simulated scale and returns.
func (b *Backend) Scan(ctx context.Context, found func(scale.Candidate)) error {
	conn, h, err := b.open(ctx, 'S')
	if ctx.Err() != nil {
		if err == nil {
			_ = conn.Close()
		}
		return nil
	}
	if err != nil {
		return err
	}
	_ = conn.Close()
	b.mu.Lock()
	b.seen = h.DeviceID
	b.mu.Unlock()
	found(scale.Candidate{DeviceID: h.DeviceID, Name: h.Name, RSSI: h.RSSI, ModelCandidate: h.ModelCandidate, Presence: "seen"})
	return nil
}

var errScanAgain = &scale.Error{Kind: scale.ValueError, Message: "Scan again before connecting to this scale"}

// Connect opens the link to the scale of the last scan.
func (b *Backend) Connect(ctx context.Context, deviceID string, receive func([]byte), disconnected func()) (scale.Transport, error) {
	b.mu.Lock()
	seen := b.seen
	b.mu.Unlock()
	if seen == "" || deviceID != seen {
		return nil, errScanAgain
	}
	conn, h, err := b.open(ctx, 'C')
	if err != nil {
		return nil, err
	}
	if h.DeviceID != deviceID {
		_ = conn.Close()
		return nil, errScanAgain
	}
	l := &link{conn: conn, hello: h}
	go func() {
		defer disconnected()
		defer conn.Close()
		for {
			kind, payload, err := readMessage(conn)
			if err != nil || kind != 'N' {
				return
			}
			receive(payload)
		}
	}()
	return l, nil
}

type link struct {
	conn  net.Conn
	hello Hello
	mu    sync.Mutex // one write at a time
}

// Write sends one ATT write.
func (l *link) Write(ctx context.Context, data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline, _ := ctx.Deadline() // zero: none
	_ = l.conn.SetWriteDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = l.conn.SetWriteDeadline(time.Unix(1, 0)) })
	defer stop()
	return writeMessage(l.conn, 'W', data)
}

// Close disconnects; the disconnected callback follows.
func (l *link) Close() error {
	if err := l.conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

// MaxWrite is what the hello said.
func (l *link) MaxWrite() int { return l.hello.MaxWrite }

// Info is what the hello said.
func (l *link) Info() scale.TransportInfo {
	return scale.TransportInfo{WPPProfile: l.hello.WPPProfile, IdentityOnly: l.hello.IdentityOnly}
}
