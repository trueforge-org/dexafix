package matsim

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestRequestBuildsExactBytes(t *testing.T) {
	c := NewClient(ClientOptions{Host: "h", ChunkSize: 2})
	got := string(c.request("/once", "appliver=105", "action=get", false))
	want := "POST /once?appliver=105 HTTP/1.1\r\nHost: h\r\nUser-Agent: Mozilla/4.0\r\n" +
		"Content-Type: application/x-www-form-urlencoded; charset=utf-8\r\nConnection: keep-alive\r\n" +
		"Content-Length: 10\r\n\r\naction=get"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	got = string(c.request("/p", "", "abcdefg", true))
	want = "POST /p HTTP/1.1\r\nHost: h\r\nUser-Agent: Mozilla/4.0\r\n" +
		"Content-Type: application/x-www-form-urlencoded; charset=utf-8\r\nConnection: keep-alive\r\n" +
		"Transfer-Encoding: chunked\r\n\r\n2\r\nab\r\n2\r\ncd\r\n2\r\nef\r\n1\r\ng\r\n0\r\n\r\n"
	if got != want {
		t.Fatalf("chunked\n got %q\nwant %q", got, want)
	}
	if got := string(c.request("/p", "", "", true)); !strings.HasSuffix(got, "\r\n\r\n0\r\n\r\n") {
		t.Fatalf("empty chunked %q", got)
	}
	if got := string(c.request("/p", "", "", false)); !strings.HasSuffix(got, "Content-Length: 0\r\n\r\n") {
		t.Fatalf("empty %q", got)
	}
	d := NewClient(ClientOptions{})
	if d.opts.Host != DefaultHost || d.opts.ChunkSize != 256 || d.opts.Dial == nil {
		t.Fatalf("defaults %+v", d.opts)
	}
	fixedDial := func(context.Context, string, string) (net.Conn, error) { return nil, nil }
	d = NewClient(ClientOptions{Dial: fixedDial, ChunkSize: 1, Host: "x"})
	if d.opts.Host != "x" || d.opts.ChunkSize != 1 || d.opts.Dial == nil {
		t.Fatalf("custom %+v", d.opts)
	}
}

type shortWriter struct{ calls int }

func (w *shortWriter) Write(p []byte) (int, error) {
	w.calls++
	if w.calls == 1 {
		return len(p) / 2, nil
	}
	return 0, nil
}

type failWriter struct{}

func (failWriter) Write(p []byte) (int, error) { return 0, errors.New("boom") }

type zeroWriter struct{}

func (zeroWriter) Write(p []byte) (int, error) { return 0, nil }

func TestWriteAll(t *testing.T) {
	w := &shortWriter{}
	if err := writeAll(w, []byte("abcdef")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("%v", err)
	}
	if err := writeAll(failWriter{}, []byte("x")); err == nil || err.Error() != "boom" {
		t.Fatalf("%v", err)
	}
	if err := writeAll(zeroWriter{}, []byte("x")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("%v", err)
	}
	if err := writeAll(io.Discard, []byte("x")); err != nil {
		t.Fatal(err)
	}
}

type stubConn struct {
	writeErr error
	closed   int
}

func (s *stubConn) Read([]byte) (int, error)         { return 0, io.EOF }
func (s *stubConn) Write(p []byte) (int, error)      { return 0, s.writeErr }
func (s *stubConn) Close() error                     { s.closed++; return nil }
func (s *stubConn) LocalAddr() net.Addr              { return dummyAddr{} }
func (s *stubConn) RemoteAddr() net.Addr             { return dummyAddr{} }
func (s *stubConn) SetDeadline(time.Time) error      { return nil }
func (s *stubConn) SetReadDeadline(time.Time) error  { return nil }
func (s *stubConn) SetWriteDeadline(time.Time) error { return nil }

type dummyAddr struct{}

func (dummyAddr) Network() string { return "tcp" }
func (dummyAddr) String() string  { return "dummy" }

func TestClientDialErrorsAndClose(t *testing.T) {
	c := NewClient(ClientOptions{Addr: "x", Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no route")
	}})
	if _, err := c.do(context.Background(), "/once", "", "action=get", false); err == nil || c.Dials != 0 {
		t.Fatal(err, c.Dials)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	sc := &stubConn{writeErr: errors.New("write failed")}
	c = NewClient(ClientOptions{Addr: "x", Dial: func(context.Context, string, string) (net.Conn, error) {
		return sc, nil
	}})
	if _, err := c.do(context.Background(), "/once", "", "action=get", false); err == nil || sc.closed != 1 {
		t.Fatalf("%v closed=%d", err, sc.closed)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestClientReadsRepliesAndReportsFramingProblems(t *testing.T) {
	c := NewClient(ClientOptions{Addr: oneShot(t, []byte("HTTP/1.0 200 OK\r\nContent-Length: 0\r\n\r\n"))})
	if _, err := c.do(context.Background(), "/once", "", "", false); err == nil || !strings.Contains(err.Error(), "bad status line") {
		t.Fatalf("%v", err)
	}
	c = NewClient(ClientOptions{Addr: oneShot(t, []byte("HTTP/1.1 200 OK\r\nBad Header\r\n\r\n"))})
	if _, err := c.do(context.Background(), "/once", "", "", false); err == nil || !strings.Contains(err.Error(), "headers") {
		t.Fatalf("%v", err)
	}
	for _, reply := range []string{
		"HTTP/1.1 200 OK\r\nConnection: keep-alive\r\n\r\n",
		"HTTP/1.1 200 OK\r\nContent-Length: -1\r\n\r\n",
		"HTTP/1.1 200 OK\r\nContent-Length: 1048577\r\n\r\n",
	} {
		c = NewClient(ClientOptions{Addr: oneShot(t, []byte(reply))})
		if _, err := c.do(context.Background(), "/once", "", "", false); err == nil || !strings.Contains(err.Error(), "usable Content-Length") {
			t.Errorf("%q: %v", reply, err)
		}
	}
	c = NewClient(ClientOptions{Addr: oneShot(t, []byte("HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nab"))})
	if _, err := c.do(context.Background(), "/once", "", "", false); err == nil || !strings.Contains(err.Error(), "reply body") {
		t.Fatalf("%v", err)
	}
	c = NewClient(ClientOptions{Addr: oneShot(t, nil)})
	if _, err := c.do(context.Background(), "/once", "", "", false); err == nil || !strings.Contains(err.Error(), "reply") {
		t.Fatalf("%v", err)
	}
	// chunked replies and Connection: close are problems the firmware notices
	reply := "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}"
	c = NewClient(ClientOptions{Addr: oneShot(t, []byte(reply))})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	rp, err := c.do(ctx, "/once", "", "", false)
	if err != nil || string(rp.Body) != "{}" || len(rp.Problems) != 2 || c.conn != nil {
		t.Fatalf("%+v %v conn=%v", rp, err, c.conn)
	}
	// Chunked option applies to every request, and a kept-alive connection is reused.
	f := newFake(t, nil)
	c = NewClient(ClientOptions{Addr: f.addr(), Chunked: true})
	for i := 0; i < 2; i++ {
		if _, err := c.do(context.Background(), "/once", "appliver=105", "action=get", false); err != nil {
			t.Fatal(err)
		}
	}
	if c.Dials != 1 || c.Attempts != 2 {
		t.Fatalf("dials %d attempts %d", c.Dials, c.Attempts)
	}
	reqs, conns := f.snapshot()
	if len(reqs) != 2 || conns != 1 || !reqs[0].Chunked || reqs[0].Query != "appliver=105" || reqs[0].Action != "get" {
		t.Fatalf("%+v conns %d", reqs, conns)
	}
}
