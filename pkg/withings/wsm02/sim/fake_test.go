package matsim

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"
)

type reqLog struct {
	Method  string
	Path    string
	Query   string
	Action  string
	Form    url.Values
	Body    []byte
	Header  http.Header
	Chunked bool
}

type fakeServer struct {
	t       *testing.T
	ln      net.Listener
	mu      sync.Mutex
	reqs    []reqLog
	conns   int
	active  map[net.Conn]bool
	handler func(reqLog, int) []byte
}

func newFake(t *testing.T, handler func(reqLog, int) []byte) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeServer{t: t, ln: ln, active: map[net.Conn]bool{}, handler: handler}
	go f.serve()
	t.Cleanup(func() {
		_ = ln.Close()
		f.mu.Lock()
		for c := range f.active {
			_ = c.Close()
		}
		f.mu.Unlock()
	})
	return f
}

func (f *fakeServer) addr() string { return f.ln.Addr().String() }

func (f *fakeServer) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		f.mu.Lock()
		f.conns++
		f.active[conn] = true
		f.mu.Unlock()
		go f.connLoop(conn)
	}
}

func (f *fakeServer) connLoop(conn net.Conn) {
	defer func() {
		_ = conn.Close()
		f.mu.Lock()
		delete(f.active, conn)
		f.mu.Unlock()
	}()
	br := bufio.NewReader(conn)
	for {
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		body, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return
		}
		form, _ := url.ParseQuery(string(body))
		action := form.Get("action")
		if action == "" {
			action = req.URL.Query().Get("action")
		}
		log := reqLog{Method: req.Method, Path: req.URL.Path, Query: req.URL.RawQuery, Action: action,
			Form: form, Body: body, Header: req.Header, Chunked: len(req.TransferEncoding) > 0}
		f.mu.Lock()
		f.reqs = append(f.reqs, log)
		n := len(f.reqs)
		h := f.handler
		f.mu.Unlock()
		var raw []byte
		if h != nil {
			raw = h(log, n)
		} else {
			raw = defaultReply(log)
		}
		if raw == nil {
			return
		}
		if _, err := conn.Write(raw); err != nil {
			return
		}
	}
}

func (f *fakeServer) snapshot() ([]reqLog, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]reqLog(nil), f.reqs...), f.conns
}

func rawFrame(code int, reason, payload string, extra ...string) []byte {
	head := "HTTP/1.1 " + strconv.Itoa(code) + " " + reason + "\r\n" +
		"Content-Type: application/json\r\n" +
		"Content-Length: " + strconv.Itoa(len(payload)) + "\r\n" +
		"Cache-Control: no-store\r\n" +
		"Connection: keep-alive\r\n"
	for _, h := range extra {
		head += h + "\r\n"
	}
	return []byte(head + "\r\n" + payload)
}

func okFrame(payload string) []byte { return rawFrame(200, "OK", payload) }

func defaultReply(req reqLog) []byte {
	switch req.Path {
	case "/once":
		if req.Action == "probe" {
			return okFrame(`{"status":0}`)
		}
		return okFrame(`{"status":0,"body":{"once":"0123456789abcdef"}}`)
	case "/session":
		if req.Action == "new" {
			return okFrame(`{"status":0,"body":{"sessionid":"0123456789abcdef01234567","syp":{"utc":1766000000},"sp":{"users":[{"id":42}]}}}`)
		}
		return okFrame(`{"status":0,"body":{}}`)
	case "/v2/activity":
		if req.Action == "store" {
			return okFrame(`{"status":0,"body":{"id":42}}`)
		}
		return okFrame(`{"status":0,"body":{}}`)
	default:
		return okFrame(`{"status":0,"body":{}}`)
	}
}

func statusFrame(code int) []byte { return okFrame(fmt.Sprintf(`{"status":%d}`, code)) }

// oneShot serves one connection with the given raw reply and closes it.
func oneShot(t *testing.T, reply []byte) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		req, err := http.ReadRequest(bufio.NewReader(conn))
		if err == nil {
			_, _ = io.Copy(io.Discard, req.Body)
			_ = req.Body.Close()
		}
		if len(reply) > 0 {
			_, _ = conn.Write(reply)
		}
	}()
	return ln.Addr().String()
}
