package scalesim

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strconv"
)

// RecordedExchange is a request recorded as raw bytes (from YOW's capture tools or tests) and,
// when known, the reply expected for it.
type RecordedExchange struct {
	Name     string
	Request  []byte
	Response []byte
}

// Replay writes the request bytes to conn as they are and returns the raw bytes of the reply: the
// status line, the headers and the body (Content-Length bytes, or up to the end of the stream when
// there is no length). It does not parse or fix the request, so it can send what Go's own client
// would refuse: chunk framing, duplicate headers, trailers.
func (e RecordedExchange) Replay(ctx context.Context, conn net.Conn) ([]byte, error) {
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write(e.Request); err != nil {
		return nil, fmt.Errorf("scalesim: replay %s: %w", e.Name, err)
	}
	var raw bytes.Buffer
	br := bufio.NewReader(io.TeeReader(conn, &raw))
	tp := textproto.NewReader(br)
	if _, err := tp.ReadLine(); err != nil {
		return nil, fmt.Errorf("scalesim: replay %s: %w", e.Name, err)
	}
	h, err := tp.ReadMIMEHeader()
	if err != nil {
		return nil, fmt.Errorf("scalesim: replay %s: %w", e.Name, err)
	}
	if n, err := strconv.Atoi(h.Get("Content-Length")); err == nil && n >= 0 {
		_, err = io.CopyN(io.Discard, br, int64(n))
		if err != nil {
			return nil, fmt.Errorf("scalesim: replay %s: %w", e.Name, err)
		}
	} else {
		_, _ = io.Copy(io.Discard, br)
	}
	// The tee read ahead into br's buffer only what the connection gave; raw holds exactly that.
	return raw.Bytes(), nil
}
