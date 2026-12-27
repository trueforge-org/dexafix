package scalesim

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strconv"
	"strings"
)

// DefaultCipherSuite is the one TLS 1.2 suite the simulated firmware offers: ECDHE with ECDSA and
// AES-128-GCM, for the ECDSA P-256 certificate of the YOW listener (design section 22, "TLS").
const DefaultCipherSuite = tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256

// DefaultHandshakeLimit is the biggest TLS record the firmware accepts during the handshake.
const DefaultHandshakeLimit = 4096

const maxResponse = 1 << 20

// ClientOptions says how the simulated firmware talks HTTP. Use Scale.NewClient to fill the
// parts that depend on the model.
type ClientOptions struct {
	Scheme string // "http" (default) or "https"
	Addr   string // host:port to dial
	Host   string // the Host header; default Addr
	// Dial opens the connection; default net.Dialer.DialContext.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)

	Chunked          bool // send request bodies with Transfer-Encoding: chunked
	ChunkSize        int  // bytes per chunk, default 16
	DuplicateHeaders bool // repeat a header (and the trailer, when Trailers is set)
	Trailers         bool // send a trailer after the last chunk (needs Chunked)
	WriteSize        int  // write the request in pieces of this many bytes (0: one write)
	CloseEach        bool // send Connection: close and use one connection per request
	Retries          int  // tries again, on a new connection, after a transport failure

	CipherSuite    uint16 // TLS 1.2 suite, default DefaultCipherSuite
	HandshakeLimit int    // biggest TLS record accepted in the handshake, default 4096
}

// Response is one reply.
type Response struct {
	Status int
	Header textproto.MIMEHeader
	Body   []byte
}

// Client is the firmware's HTTP client: HTTP/1.1 only, a body with Content-Length or chunked, no
// HTTP/2, TLS 1.2 with one suite and no certificate check. It keeps a connection between requests
// unless CloseEach is set or the server says Connection: close. It is not safe for concurrent use.
type Client struct {
	opts ClientOptions
	conn net.Conn
	br   *bufio.Reader
	// Dials counts the connections opened and Attempts the requests sent, retries included.
	Dials, Attempts int
}

// NewClient returns a client with the defaults filled in.
func NewClient(o ClientOptions) *Client {
	if o.Scheme == "" {
		o.Scheme = "http"
	}
	if o.Host == "" {
		o.Host = o.Addr
	}
	if o.Dial == nil {
		d := &net.Dialer{}
		o.Dial = d.DialContext
	}
	if o.ChunkSize <= 0 {
		o.ChunkSize = 16
	}
	if o.CipherSuite == 0 {
		o.CipherSuite = DefaultCipherSuite
	}
	if o.HandshakeLimit <= 0 {
		o.HandshakeLimit = DefaultHandshakeLimit
	}
	return &Client{opts: o}
}

// Close drops the connection, if any. The next request opens a new one.
func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn, c.br = nil, nil
	return err
}

// Do sends one POST and returns the reply. After a transport failure it tries again on a new
// connection, up to Retries times; an HTTP error status is a reply, not a failure.
func (c *Client) Do(ctx context.Context, path, query, form string) (*Response, error) {
	var err error
	for try := 0; try <= c.opts.Retries; try++ {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		c.Attempts++
		var resp *Response
		if resp, err = c.once(ctx, path, query, form); err == nil {
			return resp, nil
		}
		_ = c.Close()
	}
	return nil, err
}

func (c *Client) once(ctx context.Context, path, query, form string) (*Response, error) {
	if c.conn == nil {
		if err := c.connect(ctx); err != nil {
			return nil, err
		}
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(dl)
	}
	if err := c.send(c.request(path, query, form)); err != nil {
		return nil, err
	}
	resp, err := c.read()
	if err != nil {
		return nil, err
	}
	if c.opts.CloseEach || strings.EqualFold(resp.Header.Get("Connection"), "close") {
		_ = c.Close()
	}
	return resp, nil
}

func (c *Client) connect(ctx context.Context) error {
	conn, err := c.opts.Dial(ctx, "tcp", c.opts.Addr)
	if err != nil {
		return err
	}
	c.Dials++
	if c.opts.Scheme == "https" {
		guard := &recordGuard{Conn: conn, limit: c.opts.HandshakeLimit}
		tc := tls.Client(guard, &tls.Config{
			MinVersion:             tls.VersionTLS12,
			MaxVersion:             tls.VersionTLS12,
			CipherSuites:           []uint16{c.opts.CipherSuite},
			CurvePreferences:       []tls.CurveID{tls.CurveP256},
			NextProtos:             []string{"http/1.1"},
			SessionTicketsDisabled: true,
			InsecureSkipVerify:     true, // the patched TLS does not check the certificate
		})
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			if guard.err != nil {
				return guard.err
			}
			return err
		}
		guard.done = true
		conn = tc
	}
	c.conn, c.br = conn, bufio.NewReader(conn)
	return nil
}

// request builds the bytes of one request.
func (c *Client) request(path, query, form string) []byte {
	target := path
	if query != "" {
		target += "?" + query
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "POST %s HTTP/1.1\r\nHost: %s\r\n", target, c.opts.Host)
	b.WriteString("Content-Type: application/x-www-form-urlencoded\r\nAccept: */*\r\n")
	if c.opts.DuplicateHeaders {
		b.WriteString("Accept: */*\r\n")
	}
	if c.opts.CloseEach {
		b.WriteString("Connection: close\r\n")
	} else {
		b.WriteString("Connection: keep-alive\r\n")
	}
	if !c.opts.Chunked {
		fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n%s", len(form), form)
		return b.Bytes()
	}
	b.WriteString("Transfer-Encoding: chunked\r\n")
	if c.opts.Trailers {
		b.WriteString("Trailer: X-Scale-Trace\r\n")
	}
	b.WriteString("\r\n")
	for rest := form; rest != ""; {
		n := min(c.opts.ChunkSize, len(rest))
		fmt.Fprintf(&b, "%x\r\n%s\r\n", n, rest[:n])
		rest = rest[n:]
	}
	b.WriteString("0\r\n")
	if c.opts.Trailers {
		b.WriteString("X-Scale-Trace: 1\r\n")
		if c.opts.DuplicateHeaders {
			b.WriteString("X-Scale-Trace: 2\r\n")
		}
	}
	b.WriteString("\r\n")
	return b.Bytes()
}

func (c *Client) send(b []byte) error {
	step := c.opts.WriteSize
	if step <= 0 {
		step = len(b)
	}
	for len(b) > 0 {
		n := min(step, len(b))
		if _, err := c.conn.Write(b[:n]); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

// read parses one reply. The firmware cannot read a chunked reply or an HTTP/1.0 one, and every
// reply must carry Content-Length (design section 22.1), so those are errors.
func (c *Client) read() (*Response, error) {
	tp := textproto.NewReader(c.br)
	line, err := tp.ReadLine()
	if err != nil {
		return nil, err
	}
	proto, rest, _ := strings.Cut(line, " ")
	code, _, _ := strings.Cut(rest, " ")
	status, err := strconv.Atoi(code)
	if proto != "HTTP/1.1" || err != nil {
		return nil, fmt.Errorf("scalesim: bad status line %q", line)
	}
	h, err := tp.ReadMIMEHeader()
	if err != nil {
		return nil, err
	}
	if h.Get("Transfer-Encoding") != "" {
		return nil, errors.New("scalesim: chunked reply: the firmware cannot read it")
	}
	n, err := strconv.Atoi(h.Get("Content-Length"))
	if err != nil || n < 0 || n > maxResponse {
		return nil, fmt.Errorf("scalesim: reply without a usable Content-Length (%q)", h.Get("Content-Length"))
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(c.br, body); err != nil {
		return nil, err
	}
	return &Response{Status: status, Header: h, Body: body}, nil
}

// recordGuard reads the TLS records of the handshake and fails when one is longer than limit, as
// the firmware's TLS does (records of 4096 bytes at most).
type recordGuard struct {
	net.Conn
	limit int
	done  bool
	hdr   [5]byte
	hn    int
	left  int
	err   error
}

func (g *recordGuard) Read(p []byte) (int, error) {
	n, err := g.Conn.Read(p)
	if !g.done {
		g.scan(p[:n])
		if g.err != nil {
			return 0, g.err
		}
	}
	return n, err
}

func (g *recordGuard) scan(b []byte) {
	for len(b) > 0 && g.err == nil {
		if g.left > 0 {
			k := min(g.left, len(b))
			g.left -= k
			b = b[k:]
			continue
		}
		k := copy(g.hdr[g.hn:], b)
		g.hn += k
		b = b[k:]
		if g.hn == len(g.hdr) {
			g.hn = 0
			g.left = int(g.hdr[3])<<8 | int(g.hdr[4])
			if g.left > g.limit {
				g.err = fmt.Errorf("scalesim: TLS record of %d bytes in the handshake: the firmware accepts %d", g.left, g.limit)
			}
		}
	}
}
