package scalesim

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestReplaySendsRawBytesAndReturnsRawBytes(t *testing.T) {
	req := "POST /measure HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n2\r\nab\r\n0\r\nX-A: 1\r\nX-A: 2\r\n\r\n"
	reqs := make(chan string, 4)
	addr := rawServer(t, func(c net.Conn) {
		got := make([]byte, len(req))
		_, _ = io.ReadFull(c, got)
		reqs <- string(got)
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}"))
	})
	ex := RecordedExchange{Name: "chunked", Request: []byte(req)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := ex.Replay(ctx, dial(t, addr))
	if err != nil || string(raw) != "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}" {
		t.Fatalf("%q %v", raw, err)
	}
	if got := <-reqs; got != req {
		t.Fatalf("the server saw %q", got)
	}
}

func TestReplayReadsToTheEndWithoutALength(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) {
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nConnection: close\r\n\r\nrest"))
	})
	raw, err := RecordedExchange{Name: "x", Request: []byte("x")}.Replay(context.Background(), dial(t, addr))
	if err != nil || !strings.HasSuffix(string(raw), "\r\n\r\nrest") {
		t.Fatalf("%q %v", raw, err)
	}
}

func TestReplayErrors(t *testing.T) {
	ex := RecordedExchange{Name: "x", Request: []byte("x")}
	ctx := context.Background()
	closed := dial(t, rawServer(t, func(net.Conn) {}))
	_ = closed.Close()
	if _, err := ex.Replay(ctx, closed); err == nil {
		t.Fatal("write to a closed connection")
	}
	for name, reply := range map[string]string{
		"no reply":     "",
		"bad header":   "HTTP/1.1 200 OK\r\nbroken\r\n\r\n",
		"short body":   "HTTP/1.1 200 OK\r\nContent-Length: 9\r\n\r\nab",
		"no status":    "",
		"half headers": "HTTP/1.1 200 OK\r\nA: b\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			addr := rawServer(t, func(c net.Conn) { _, _ = c.Write([]byte(reply)) })
			if _, err := ex.Replay(ctx, dial(t, addr)); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
