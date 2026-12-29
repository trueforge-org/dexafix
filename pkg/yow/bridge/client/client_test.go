package bridgeclient

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	bridgeagent "github.com/trueforge-org/dexafix/pkg/yow/bridge/agent"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale/tcpscale"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/wppsim"
)

type message = map[string]any

// broker is the server side of the socket.
type broker struct {
	t       *testing.T
	server  *httptest.Server
	sockets chan *socket

	mu     sync.Mutex
	refuse []int // statuses for the next upgrades
	always int   // a status for every upgrade, or 0
}

type socket struct {
	t      *testing.T
	ws     *websocket.Conn
	header http.Header
	path   string
	done   chan struct{}
}

func newBroker(t *testing.T) *broker {
	t.Helper()
	b := &broker{t: t, sockets: make(chan *socket, 20)}
	stop := make(chan struct{})
	b.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		status := b.always
		if len(b.refuse) > 0 {
			status, b.refuse = b.refuse[0], b.refuse[1:]
		}
		b.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ws.SetReadLimit(1 << 20)
		s := &socket{t: t, ws: ws, header: r.Header, path: r.URL.Path, done: make(chan struct{})}
		b.sockets <- s
		select {
		case <-s.done:
		case <-stop:
		}
		_ = ws.CloseNow()
	}))
	t.Cleanup(func() { close(stop); b.server.Close() })
	return b
}

func (b *broker) set(change func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change()
}

func (b *broker) socket() *socket {
	b.t.Helper()
	select {
	case s := <-b.sockets:
		return s
	case <-time.After(20 * time.Second):
		b.t.Fatal("the bridge did not connect")
		return nil
	}
}

func (s *socket) read() (message, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, data, err := s.ws.Read(ctx)
	if err != nil {
		return nil, err
	}
	var m message
	return m, json.Unmarshal(data, &m)
}

// until reads up to the first message that fits.
func (s *socket) until(fits func(message) bool) message {
	s.t.Helper()
	for {
		m, err := s.read()
		if err != nil {
			s.t.Fatal(err)
		}
		if fits(m) {
			return m
		}
	}
}

func kind(k string) func(message) bool { return func(m message) bool { return m["kind"] == k } }

func (s *socket) send(kind websocket.MessageType, data string) {
	s.t.Helper()
	if err := s.ws.Write(context.Background(), kind, []byte(data)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *socket) command(id, name string, params message, m message) {
	s.t.Helper()
	if params == nil {
		params = message{}
	}
	c := message{"protocol": "yow.bridge", "version": 1, "kind": "command", "id": id, "operationId": id, "name": name, "parameters": params}
	for k, v := range m {
		c[k] = v
	}
	b, err := json.Marshal(c)
	if err != nil {
		s.t.Fatal(err)
	}
	s.send(websocket.MessageText, string(b))
}

// end reads to the result or error of a command.
func (s *socket) end(id string) message {
	s.t.Helper()
	return s.until(func(m message) bool { return m["id"] == id && (m["kind"] == "result" || m["kind"] == "error") })
}

// fast are timings for tests: nothing of the heartbeat happens unless a test shortens it.
func fast() *Timings {
	return &Timings{Open: 5 * time.Second, Heartbeat: time.Hour, Silence: time.Hour, Ping: time.Hour, PingWait: 5 * time.Second,
		Backoff: time.Millisecond, MaxBackoff: 4 * time.Millisecond, Healthy: time.Hour, Flush: 5 * time.Second}
}

type running struct {
	*Client
	cancel context.CancelFunc
	result chan error
	end    sync.Once
	err    error
}

// wait returns what Run returned.
func (r *running) wait(t *testing.T) error {
	t.Helper()
	r.end.Do(func() {
		select {
		case r.err = <-r.result:
		case <-time.After(20 * time.Second):
			t.Fatal("Run did not return")
		}
	})
	return r.err
}

func start(t *testing.T, b *broker, change ...func(*Options)) *running {
	t.Helper()
	o := Options{
		Agent:     bridgeagent.Config{StateDir: t.TempDir(), Backend: func(string) scale.Backend { return tcpscale.New("127.0.0.1:1") }},
		Pairing:   Pairing{Server: b.server.URL, Credential: "secret-credential", HelperID: "help", ExpiresAt: 7, Type: "dexafix"},
		UserAgent: "UA/1", Timings: fast(),
	}
	for _, c := range change {
		c(&o)
	}
	c, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{Client: c, cancel: cancel, result: make(chan error, 1)}
	go func() { r.result <- c.Run(ctx) }()
	t.Cleanup(func() { cancel(); r.wait(t) })
	return r
}

func eventually(t *testing.T, what func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !what(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it did not happen")
		}
	}
}

func (r *running) logged(part string) bool {
	return slices.ContainsFunc(r.State().Log, func(l string) bool { return strings.Contains(l, part) })
}

func TestTheSocketCarriesHelloCommandsAndEvents(t *testing.T) {
	b := newBroker(t)
	var changes, lines atomic.Int64
	r := start(t, b, func(o *Options) {
		o.Changed = func() { changes.Add(1) }
		o.Logf = func(string, ...any) { lines.Add(1) }
	})
	s := b.socket()
	if s.path != "/api/v1/bridge/socket" || s.header.Get("Authorization") != "Bearer secret-credential" || s.header.Get("User-Agent") != "UA/1" ||
		len(s.header.Get("X-YOW-Bridge-Run")) != 32 {
		t.Fatal(s.path, s.header)
	}
	hello := s.until(kind("hello"))
	if _, has := hello["sequence"]; has || hello["snapshot"].(message)["state"] != "disconnected" || hello["protocol"] != "yow.bridge" {
		t.Fatal(hello)
	}
	s.send(websocket.MessageBinary, "ignored")
	s.send(websocket.MessageText, `{"kind":"pong"}`)
	s.command("a", "bridge.describe", nil, nil)
	if got := s.until(func(message) bool { return true }); got["kind"] != "result" || got["id"] != "a" || got["sequence"] != 1.0 {
		t.Fatal(got)
	}
	state := r.State()
	if !state.Connected || state.Flashing || state.Server != b.server.URL || state.HelperID != "help" || state.ExpiresAt != 7 || state.Bridge.State != "disconnected" {
		t.Fatal(state)
	}
	if !r.logged("Connected to "+b.server.URL) || r.logged("secret-credential") || changes.Load() == 0 || lines.Load() == 0 {
		t.Fatal(state.Log)
	}
	if !r.Stop() || !r.Stop() {
		t.Fatal("stop")
	}
	if _, err := s.read(); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Fatal(err)
	}
	if err := r.wait(t); err != nil || r.State().Connected {
		t.Fatal(err)
	}
}

func TestTheDexaFixPairingUsesOurDoor(t *testing.T) {
	b := newBroker(t)
	r := start(t, b, func(o *Options) { o.Pairing.Type = "dexafix"; o.Timings = nil })
	if s := b.socket(); s.path != "/api/v1/bridge/socket" {
		t.Fatal(s.path)
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}

func TestTheBridgeReconnectsUnlessThatCannotHelp(t *testing.T) {
	b := newBroker(t)
	b.set(func() { b.refuse = []int{409, 500} })
	r := start(t, b, func(o *Options) { o.Timings.Healthy = time.Nanosecond })
	first := b.socket()
	first.until(kind("hello"))
	run := first.header.Get("X-YOW-Bridge-Run")
	_ = first.ws.Close(websocket.StatusInternalError, "try again")
	second := b.socket()
	second.until(kind("hello"))
	if second.header.Get("X-YOW-Bridge-Run") != run {
		t.Fatal("another run id")
	}
	// A message that is not JSON ends the socket, not the bridge.
	second.send(websocket.MessageText, "[1]")
	third := b.socket()
	third.until(kind("hello"))
	// One that is too big too.
	third.send(websocket.MessageText, `{"x":"`+strings.Repeat("a", 70000)+`"}`)
	fourth := b.socket()
	fourth.until(kind("hello"))
	for _, want := range []string{"HTTP 409", "HTTP 500", "WebSocket 1011", "reconnecting"} {
		if !r.logged(want) {
			t.Error(want, r.State().Log)
		}
	}
	_ = fourth.ws.Close(websocket.StatusProtocolError, "old")
	if err := r.wait(t); err != ErrMismatch {
		t.Fatal(err)
	}
}

func TestTheBridgeGivesUp(t *testing.T) {
	t.Run("not JSON", func(t *testing.T) {
		b := newBroker(t)
		r := start(t, b)
		s := b.socket()
		s.until(kind("hello"))
		_ = s.ws.Close(websocket.StatusUnsupportedData, "")
		if err := r.wait(t); err != ErrMismatch {
			t.Fatal(err)
		}
	})
	for status, want := range map[int]error{401: ErrRevoked, 403: ErrForbidden} {
		b := newBroker(t)
		b.set(func() { b.always = status })
		r := start(t, b)
		if err := r.wait(t); err != want || !r.logged(want.Error()) {
			t.Fatal(status, err)
		}
	}
}

func TestStopWhileTheServerIsAway(t *testing.T) {
	b := newBroker(t)
	address := b.server.URL
	b.server.Close()
	r := start(t, b, func(o *Options) {
		o.Pairing.Server = address
		o.Timings.Backoff = time.Hour
		o.Timings.MaxBackoff = time.Hour
	})
	eventually(t, func() bool { return r.logged("Server connection failed; retrying") })
	r.Stop()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}

func TestStopWhileTheUpgradeHangs(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := l.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	r := start(t, newBroker(t), func(o *Options) { o.Pairing.Server = "http://" + l.Addr().String() })
	c := <-accepted
	defer c.Close()
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}

func TestTheHeartbeat(t *testing.T) {
	t.Run("pings and a silent broker", func(t *testing.T) {
		b := newBroker(t)
		start(t, b, func(o *Options) {
			o.Timings.Heartbeat = 10 * time.Millisecond
			o.Timings.Silence = 100 * time.Millisecond
		})
		s := b.socket()
		s.until(kind("ping"))
		// Nothing is answered: the bridge gives the socket up and connects again.
		for {
			if _, err := s.read(); err != nil {
				break
			}
		}
		b.socket()
	})
	t.Run("answered pings", func(t *testing.T) {
		b := newBroker(t)
		start(t, b, func(o *Options) { o.Timings.Ping = 5 * time.Millisecond; o.Timings.Heartbeat = 5 * time.Millisecond })
		s := b.socket()
		for range 10 {
			s.until(kind("ping")) // reading answers the WebSocket's pings too
			s.send(websocket.MessageText, `{"kind":"pong"}`)
		}
		if len(b.sockets) != 0 {
			t.Fatal("reconnected")
		}
	})
	t.Run("pings without a pong", func(t *testing.T) {
		b := newBroker(t)
		start(t, b, func(o *Options) { o.Timings.Ping = 10 * time.Millisecond; o.Timings.PingWait = 100 * time.Millisecond })
		b.socket() // and never read from
		b.socket()
	})
}

func TestNewRefusesWhatCannotWork(t *testing.T) {
	if _, err := New(Options{Pairing: Pairing{Server: "http://a.example"}}); err != errInsecure {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := New(Options{Pairing: Pairing{Server: "https://a.example"}, Agent: bridgeagent.Config{StateDir: filepath.Join(file, "x")}})
	if err == nil {
		t.Fatal("a state directory inside a file")
	}
}

// gated holds back the chunks of a firmware transfer.
type gated struct {
	scale.Backend
	gate, waiting chan struct{}
	writes        *atomic.Int64
}

func (g gated) Connect(ctx context.Context, id string, receive func([]byte), lost func()) (scale.Transport, error) {
	t, err := g.Backend.Connect(ctx, id, receive, lost)
	return gatedLink{t, g}, err
}

type gatedLink struct {
	scale.Transport
	g gated
}

func (l gatedLink) Write(ctx context.Context, data []byte) error {
	if data[0] != 1 || len(data) > 100 { // a chunk
		if l.g.writes.Add(1) == 1 {
			close(l.g.waiting)
			<-l.g.gate
		}
	}
	return l.Transport.Write(ctx, data)
}

// flashing starts a bridge and lets it get into the middle of a firmware transfer.
func flashing(t *testing.T) (*broker, *running, *socket, gated, *wppsim.Scale) {
	t.Helper()
	sim, err := wppsim.New(wppsim.Options{Model: "WBS06"})
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() { defer close(served); _ = sim.Serve(l) }()
	t.Cleanup(func() { _ = l.Close(); <-served })
	g := gated{gate: make(chan struct{}), waiting: make(chan struct{}), writes: new(atomic.Int64)}
	b := newBroker(t)
	r := start(t, b, func(o *Options) {
		o.Agent.Backend = func(string) scale.Backend { g := g; g.Backend = tcpscale.New(l.Addr().String()); return g }
		o.Agent.Inspect = func(data []byte, model string) (patch.Report, error) {
			sum := sha256.Sum256(data)
			return patch.Report{Model: model, Size: len(data), SHA256: hex.EncodeToString(sum[:]), Class: patch.Custom}, nil
		}
	})
	s := b.socket()
	s.until(kind("hello"))
	s.command("scan", "device.scan.start", message{"model": "WBS06", "durationSeconds": 60}, nil)
	device := s.until(kind("candidate"))["candidate"].(message)["deviceId"]
	s.command("connect", "device.connect", nil, message{"deviceId": device})
	link := s.end("connect")["result"].(message)
	// A command is over when its snapshot is out.
	s.until(kind("snapshot"))
	on := message{"deviceId": device, "connectionGeneration": link["connectionGeneration"]}
	image := make([]byte, 3000)
	sum := sha256.Sum256(image)
	sha := hex.EncodeToString(sum[:])
	run := func(id, name string, params message) message {
		s.command(id, name, params, on)
		m := s.end(id)
		if m["kind"] != "result" {
			t.Fatal(m)
		}
		s.until(kind("snapshot"))
		return m["result"].(message)
	}
	run("probe", "device.probe", nil)
	transfer := run("begin", "artifact.begin", message{"model": "WBS06", "size": len(image), "sha256": sha, "filename": "f"})["transferId"]
	run("chunk", "artifact.chunk", message{"transferId": transfer, "offset": 0, "dataBase64": base64.StdEncoding.EncodeToString(image)})
	id := run("finish", "artifact.finish", message{"transferId": transfer})["artifactId"]
	s.command("install", "firmware.install", message{"artifactId": id, "sha256": sha, "confirmation": "FLASH UNKNOWN"}, on)
	<-g.waiting
	return b, r, s, g, sim
}

func finished(t *testing.T, sim *wppsim.Scale) {
	t.Helper()
	if sim.State().ImageSize != 3000 {
		t.Fatal("the transfer did not finish: ", sim.State())
	}
}

func TestAFlashIsNeverStopped(t *testing.T) {
	t.Run("stop and the end of the context", func(t *testing.T) {
		_, r, s, g, sim := flashing(t)
		if r.Stop() || !r.State().Flashing || !r.logged("OTA is in progress") {
			t.Fatal("stopped")
		}
		r.cancel()
		// The socket is still served.
		s.command("still", "bridge.describe", nil, nil)
		s.end("still")
		close(g.gate)
		if m := s.end("install"); m["kind"] != "result" {
			t.Fatal(m)
		}
		if err := r.wait(t); err != nil {
			t.Fatal(err)
		}
		finished(t, sim)
	})
	t.Run("a revoked pairing", func(t *testing.T) {
		b, r, s, g, sim := flashing(t)
		b.set(func() { b.always = 401 })
		close(s.done)
		eventually(t, func() bool { return r.logged("Waiting for the active firmware transfer") })
		close(g.gate)
		if err := r.wait(t); !errors.Is(err, ErrRevoked) {
			t.Fatal(err)
		}
		finished(t, sim)
	})
	t.Run("stop after the transfer ended", func(t *testing.T) {
		_, r, s, g, sim := flashing(t)
		close(g.gate)
		eventually(t, func() bool { return !r.State().Flashing })
		if !r.Stop() {
			t.Fatal("stop")
		}
		if m := s.end("install"); m["kind"] != "result" {
			t.Fatal(m)
		}
		if err := r.wait(t); err != nil {
			t.Fatal(err)
		}
		finished(t, sim)
	})
}

func TestTheFlushIsBounded(t *testing.T) {
	c, err := New(Options{Pairing: Pairing{Server: "https://a.example"}, Agent: bridgeagent.Config{StateDir: t.TempDir()},
		Timings: &Timings{Flush: 5 * time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	c.agent.Accept(context.Background(), map[string]json.RawMessage{}) // an event nobody takes
	c.flush()
	if c.agent.Unsent() != 1 {
		t.Fatal(c.agent.Unsent())
	}
}

func TestTheLogIsBounded(t *testing.T) {
	c, err := New(Options{Pairing: Pairing{Server: "https://a.example"}, Agent: bridgeagent.Config{StateDir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range maxLog + 5 {
		c.logf("%s", fmt.Sprint(i))
	}
	if log := c.State().Log; len(log) != maxLog || log[0] != "5" {
		t.Fatal(len(log), log[0])
	}
}
