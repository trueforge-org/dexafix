package gateway

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// upgradeRig is a gateway whose route /ws takes an upgrade, answered by handler.
func upgradeRig(t *testing.T, o Options, handler func(path, addr string) http.Handler, s Settings) (*Gateway, string) {
	t.Helper()
	o.Match = func(_, path string) bool { return path == "/ws" }
	o.Handle = func(*Request) Reply {
		return Reply{Raw: []byte("HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")}
	}
	o.PlainFrame = func(_ time.Time, status int, _ bool) []byte {
		return []byte("HTTP/1.1 " + http.StatusText(status) + "\r\n\r\n")
	}
	o.Upgrade = handler
	g := New(o)
	g.Apply(s)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go g.Serve(ln, false)
	t.Cleanup(g.Close)
	return g, ln.Addr().String()
}

// ask sends an upgrade request and returns the first line of the answer and the connection.
func ask(t *testing.T, addr, path string) (string, net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, err = io.WriteString(c, "GET "+path+" HTTP/1.1\r\nHost: yow.example\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(line), c, br
}

// echo takes the connection over, with or without writing the status first, and echoes a line.
func takeover(statusFirst bool) func(string, string) http.Handler {
	return func(_, addr string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Client", addr)
			if statusFirst {
				w.WriteHeader(http.StatusSwitchingProtocols)
				w.WriteHeader(http.StatusOK) // the first one counts
			}
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			if !statusFirst {
				_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\n\r\n")
			}
			line, err := rw.ReadString('\n')
			if err == nil {
				_, _ = io.WriteString(conn, line)
			}
		})
	}
}

func TestAnUpgradeHandsTheConnectionOverAndLeavesTheRequestLimits(t *testing.T) {
	for _, first := range []bool{true, false} {
		g, addr := upgradeRig(t, Options{}, takeover(first), Settings{Enabled: true})
		status, c, br := ask(t, addr, "/ws")
		if !strings.Contains(status, "101") {
			t.Fatal(status)
		}
		for line := "x"; strings.TrimSpace(line) != ""; {
			line, _ = br.ReadString('\n')
		}
		g.mu.Lock()
		total, sockets := g.total, g.sockets
		g.mu.Unlock()
		if total != 0 || sockets != 1 {
			t.Fatal(total, sockets)
		}
		_, _ = io.WriteString(c, "hello\n")
		if got, err := br.ReadString('\n'); err != nil || got != "hello\n" {
			t.Fatal(got, err)
		}
		if _, err := br.ReadByte(); err == nil {
			t.Fatal("open after the handler returned")
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			g.mu.Lock()
			n := g.sockets + len(g.sockAddr) + len(g.conns) + len(g.perAddr)
			g.mu.Unlock()
			if n == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("not released")
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func TestSocketsHaveTheirOwnCapAndRefusalsAreAnswered(t *testing.T) {
	g, addr := upgradeRig(t, Options{MaxSockPerAddr: 1}, takeover(true), Settings{Enabled: true})
	if status, _, _ := ask(t, addr, "/ws"); !strings.Contains(status, "101") {
		t.Fatal(status)
	}
	if status, _, _ := ask(t, addr, "/ws"); !strings.Contains(status, "Unavailable") {
		t.Fatal(status)
	}
	// A route that takes no upgrade is answered as a request.
	if status, _, _ := ask(t, addr, "/other"); !strings.Contains(status, "Not Found") {
		t.Fatal(status)
	}
	g.Apply(Settings{Enabled: true, Host: "other.example"})
	if status, _, _ := ask(t, addr, "/ws"); !strings.Contains(status, "Forbidden") {
		t.Fatal(status)
	}
	// No handler for the path: an ordinary request.
	_, addr = upgradeRig(t, Options{}, func(string, string) http.Handler { return nil }, Settings{Enabled: true})
	if status, _, _ := ask(t, addr, "/ws"); !strings.Contains(status, "200") {
		t.Fatal(status)
	}
	_, addr = upgradeRig(t, Options{}, takeover(true), Settings{})
	if status, _, _ := ask(t, addr, "/ws"); !strings.Contains(status, "Not Found") {
		t.Fatal(status)
	}
}

func TestATrustedProxyIsNotHeldToTheSocketCapPerAddress(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	_, addr := upgradeRig(t, Options{MaxSockPerAddr: 1}, takeover(true), Settings{Enabled: true, TrustedProxies: trusted})
	for range 2 {
		if status, _, _ := ask(t, addr, "/ws"); !strings.Contains(status, "101") {
			t.Fatal(status)
		}
	}
}

func TestAHandlerThatDoesNotUpgradeAnswersPlainly(t *testing.T) {
	_, addr := upgradeRig(t, Options{}, func(string, string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusConflict) })
	}, Settings{Enabled: true})
	status, _, br := ask(t, addr, "/ws")
	rest, _ := io.ReadAll(br)
	if !strings.Contains(status, "409") || !strings.Contains(string(rest), "no") || !strings.Contains(string(rest), "Content-Length: 3") {
		t.Fatal(status, string(rest))
	}
	// One that says nothing at all is a bad gateway.
	_, addr = upgradeRig(t, Options{}, func(string, string) http.Handler {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	}, Settings{Enabled: true})
	if status, _, _ := ask(t, addr, "/ws"); !strings.Contains(status, "502") {
		t.Fatal(status)
	}
}

func TestTheUpgradeWriterReportsAConnectionThatIsGone(t *testing.T) {
	a, b := net.Pipe()
	b.Close()
	a.Close()
	u := &upgradeWriter{conn: a, br: bufio.NewReader(a), header: http.Header{}, status: 101}
	if _, _, err := u.Hijack(); err == nil {
		t.Fatal("hijacked a closed connection")
	}
	// A head that does not fit the buffer fails at once.
	if err := u.head(failing{}); err == nil {
		t.Fatal("wrote")
	}
}

type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestTurningTheGatewayOffClosesItsSockets(t *testing.T) {
	g, addr := upgradeRig(t, Options{}, takeover(true), Settings{Enabled: true})
	status, _, br := ask(t, addr, "/ws")
	if !strings.Contains(status, "101") {
		t.Fatal(status)
	}
	for line := "x"; strings.TrimSpace(line) != ""; {
		line, _ = br.ReadString('\n')
	}
	g.Apply(Settings{Enabled: true}) // still on: nothing happens
	g.mu.Lock()
	n := len(g.upgraded)
	g.mu.Unlock()
	if n != 1 {
		t.Fatal(n)
	}
	g.Apply(Settings{})
	if _, err := br.ReadByte(); err != io.EOF {
		t.Fatal("not closed:", err)
	}
	// An upgrade that was checked just before gets no place.
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if g.admitSocket("k", a) {
		t.Fatal("admitted while off")
	}
}
