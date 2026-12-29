package matsim

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strconv"
	"strings"
)

const maxResponse = 1 << 20

// ClientOptions says how the simulated mat talks HTTP. Use Mat.NewClient to fill in the Host.
type ClientOptions struct {
	Addr string // host:port to dial
	Host string // Host header; default wsm02.test
	// Dial opens the connection; default net.Dialer.DialContext.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// ChunkSize is the chunk size of chunked request bodies; default 256.
	ChunkSize int
	// Chunked sends every request body chunked.
	Chunked bool
}

// Response is one reply, with the framing problems the firmware would notice.
type Response struct {
	Status   int
	Header   textproto.MIMEHeader
	Body     []byte
	Problems []string
	close    bool
}

// Client is the firmware's HTTP client: HTTP/1.1 only, a body with Content-Length or chunked, and
// one kept-alive connection across requests. It is not safe for concurrent use.
type Client struct {
	opts     ClientOptions
	conn     net.Conn
	br       *bufio.Reader
	Dials    int
	Attempts int
}

// NewClient returns a client with the defaults filled in.
func NewClient(o ClientOptions) *Client {
	if o.Host == "" {
		o.Host = DefaultHost
	}
	if o.Dial == nil {
		d := &net.Dialer{}
		o.Dial = d.DialContext
	}
	if o.ChunkSize <= 0 {
		o.ChunkSize = 256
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

func (c *Client) connect(ctx context.Context) error {
	conn, err := c.opts.Dial(ctx, "tcp", c.opts.Addr)
	if err != nil {
		return err
	}
	c.Dials++
	c.conn, c.br = conn, bufio.NewReader(conn)
	return nil
}

// do sends one POST and returns the reply. Framing errors are errors; the firmware would fail
// the request too.
func (c *Client) do(ctx context.Context, path, query, form string, chunked bool) (*Response, error) {
	if c.conn == nil {
		if err := c.connect(ctx); err != nil {
			return nil, err
		}
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(dl)
	}
	c.Attempts++
	req := c.request(path, query, form, chunked || c.opts.Chunked)
	if err := writeAll(c.conn, req); err != nil {
		_ = c.Close()
		return nil, err
	}
	resp, err := c.read()
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	if resp.close {
		_ = c.Close()
	}
	return resp, nil
}

// request builds the bytes of one request.
func (c *Client) request(path, query, form string, chunked bool) []byte {
	target := path
	if query != "" {
		target += "?" + query
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "POST %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: Mozilla/4.0\r\n", target, c.opts.Host)
	b.WriteString("Content-Type: application/x-www-form-urlencoded; charset=utf-8\r\n")
	b.WriteString("Connection: keep-alive\r\n")
	if !chunked {
		fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n%s", len(form), form)
		return b.Bytes()
	}
	b.WriteString("Transfer-Encoding: chunked\r\n\r\n")
	for rest := form; rest != ""; {
		n := min(c.opts.ChunkSize, len(rest))
		fmt.Fprintf(&b, "%x\r\n%s\r\n", n, rest[:n])
		rest = rest[n:]
	}
	b.WriteString("0\r\n\r\n")
	return b.Bytes()
}

// writeAll writes b, retrying short writes.
func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}

// read parses one reply. Every reply must carry Content-Length and an HTTP/1.1 status line:
// the firmware cannot read a chunked reply or an HTTP/1.0 one.
func (c *Client) read() (*Response, error) {
	tp := textproto.NewReader(c.br)
	line, err := tp.ReadLine()
	if err != nil {
		return nil, fmt.Errorf("matsim: reply: %w", err)
	}
	proto, rest, _ := strings.Cut(line, " ")
	code, _, _ := strings.Cut(rest, " ")
	status, err := strconv.Atoi(code)
	if proto != "HTTP/1.1" || err != nil {
		return nil, fmt.Errorf("matsim: bad status line %q", line)
	}
	h, err := tp.ReadMIMEHeader()
	if err != nil {
		return nil, fmt.Errorf("matsim: reply headers: %w", err)
	}
	rp := &Response{Status: status, Header: h}
	if h.Get("Transfer-Encoding") != "" {
		rp.Problems = append(rp.Problems, "the reply is chunked: the firmware cannot read it")
	}
	if strings.Contains(strings.ToLower(h.Get("Connection")), "close") {
		rp.Problems = append(rp.Problems, "the reply says Connection: close")
		rp.close = true
	}
	n, err := strconv.Atoi(h.Get("Content-Length"))
	if err != nil || n < 0 || n > maxResponse {
		return nil, fmt.Errorf("matsim: reply without a usable Content-Length (%q)", h.Get("Content-Length"))
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(c.br, body); err != nil {
		return nil, fmt.Errorf("matsim: reply body: %w", err)
	}
	rp.Body = body
	return rp, nil
}
